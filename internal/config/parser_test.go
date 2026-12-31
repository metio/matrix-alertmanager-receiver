/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package config

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseConfiguration(t *testing.T) {
	testCases := map[string]struct {
		configuration string
		expected      *Configuration
		environ       map[string]string
	}{
		"minimal": {
			configuration: `
http:
  port: 12345
matrix:
  homeserver-url: https://matrix.example.com
  user-id: "@user:matrix.example.com"
  access-token: "${SECRET}"
templating:
  firing-template: "something broke ${UNKNOWN}"
`,
			environ: map[string]string{
				"SECRET": "something",
			},
			expected: &Configuration{
				HTTPServer: HTTPServer{
					Port:             12345,
					AlertsPathPrefix: "/alerts/",
					MetricsPath:      "/metrics",
					BasicUsername:    "alertmanager",
				},
				Matrix: Matrix{
					HomeServerURL: "https://matrix.example.com",
					UserID:        "@user:matrix.example.com",
					AccessToken:   "something",
				},
				Templating: Templating{
					Firing: "something broke ${UNKNOWN}",
				},
			},
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			for key, value := range testCase.environ {
				t.Setenv(key, value)
			}
			tempDir := t.TempDir()
			err := os.WriteFile(tempDir+name, []byte(testCase.configuration), 0o666)
			if err != nil {
				t.Fatal(err)
			}
			config := ParseConfiguration(t.Context(), tempDir+name)
			assert.Equal(t, testCase.expected, config)
		})
	}
}

// requiredFields completes an http section to a configuration that passes validation.
const requiredFields = `
matrix: {homeserver-url: h, user-id: u, access-token: t}
templating: {firing-template: x}
`

const mistypedPassword = `
http:
  port: 1234
  metrics-enabled: "yes"
  basic-password: [secret]
` + requiredFields

func parse(t *testing.T, body string) *Configuration {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return ParseConfiguration(t.Context(), path)
}

func TestParseConfigurationTakesSubstitutedValuesVerbatim(t *testing.T) {
	const passwordKey = "basic-password"
	t.Setenv("OTHER", "expanded twice")
	values := map[string]string{
		"anchor":         "&abc",
		"tag":            "!abc",
		"comment":        "abc #x",
		"escapes":        `a"b\c`,
		"alias":          "*abc",
		"mapping":        "a: b",
		"block-scalar":   "|x",
		"integer":        "12345",
		"leading-zero":   "0123",
		"null":           "null",
		"tilde":          "~",
		"lines":          "line one\nline two",
		"other-variable": "${OTHER}",
	}
	forms := map[string]string{
		"plain":  "${PW}",
		"quoted": `"${PW}"`,
	}
	for name, value := range values {
		for form, reference := range forms {
			t.Run(name+"/"+form, func(t *testing.T) {
				t.Setenv("PW", value)
				configuration := parse(t, "http:\n  port: 1234\n  "+passwordKey+": "+reference+"\n"+requiredFields)
				if assert.NotNil(t, configuration) {
					assert.Equal(t, value, configuration.HTTPServer.BasicPassword)
				}
			})
		}
	}
}

func TestParseConfigurationResolvesTypedFields(t *testing.T) {
	body := "http:\n  port: ${PORT}\n  metrics-enabled: ${MET}\n" + requiredFields
	t.Setenv("PORT", "8080")
	t.Setenv("MET", "true")
	configuration := parse(t, body)
	if assert.NotNil(t, configuration) {
		assert.Equal(t, 8080, configuration.HTTPServer.Port)
		assert.True(t, configuration.HTTPServer.MetricsEnabled)
	}

	t.Setenv("PORT", "abc")
	assert.Nil(t, parse(t, body))
}

func TestParseConfigurationKeepsUnsetVariables(t *testing.T) {
	t.Setenv("X", "embedded")
	configuration := parse(t, `
http:
  port: 1234
  basic-password: ${UNSET_VARIABLE}
matrix: {homeserver-url: h, user-id: u, access-token: t}
templating:
  firing-template: "something broke ${UNSET_VARIABLE}"
  resolved-template: "text ${X} more"
`)
	if assert.NotNil(t, configuration) {
		assert.Equal(t, "${UNSET_VARIABLE}", configuration.HTTPServer.BasicPassword)
		assert.Equal(t, "something broke ${UNSET_VARIABLE}", configuration.Templating.Firing)
		assert.Equal(t, "text embedded more", configuration.Templating.Resolved)
	}
}

func TestParseConfigurationExpandsKeys(t *testing.T) {
	t.Setenv("ROOM", "pager")
	configuration := parse(t, `
http: {port: 1234}
matrix:
  homeserver-url: h
  user-id: u
  access-token: t
  room-mapping:
    ${ROOM}: "!r:example.com"
templating: {firing-template: x}
`)
	if assert.NotNil(t, configuration) {
		assert.Equal(t, map[string]string{"pager": "!r:example.com"}, configuration.Matrix.RoomMapping)
	}
}

func TestParseConfigurationRejectsDecodeErrors(t *testing.T) {
	testCases := map[string]string{
		"mistyped-password": mistypedPassword,
		"quoted-port":       "http: {port: \"1234\"}\n" + requiredFields,
		"syntax-error":      "http: [",
		"keys-twice":        "http: {port: 1234, basic-password: a, Basic-Password: b}\n" + requiredFields,
		"recursive-merge":   "http: &http\n  port: 1234\n  <<: *http\n" + requiredFields,
		"recursive-list":    "list: &list [*list]\nhttp:\n  port: 1234\n  <<: *list\n" + requiredFields,
		"flow-variable":     "http: {port: 1234, basic-password: ${UNSET_VARIABLE}}\n" + requiredFields,
		"flow-entry":        "http: {port: 1234, ${UNSET_VARIABLE}}\n" + requiredFields,
	}
	for name, body := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Nil(t, parse(t, body))
		})
	}
}

type recordingHandler struct {
	mutex   sync.Mutex
	records []slog.Record
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, record slog.Record) error {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	h.records = append(h.records, record.Clone())
	return nil
}

func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *recordingHandler) WithGroup(string) slog.Handler { return h }

func TestParseConfigurationLogsDecodeErrors(t *testing.T) {
	testCases := map[string]struct {
		parse   func(t *testing.T) *Configuration
		message string
	}{
		"decode": {
			parse:   func(t *testing.T) *Configuration { return parse(t, mistypedPassword) },
			message: "Could not decode configuration file",
		},
		"read": {
			parse: func(t *testing.T) *Configuration {
				return ParseConfiguration(t.Context(), filepath.Join(t.TempDir(), "missing.yaml"))
			},
			message: "Could not read configuration file",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			handler := &recordingHandler{}
			previous := slog.Default()
			slog.SetDefault(slog.New(handler))
			t.Cleanup(func() { slog.SetDefault(previous) })

			assert.Nil(t, testCase.parse(t))

			if assert.Len(t, handler.records, 1) {
				record := handler.records[0]
				assert.Equal(t, slog.LevelError, record.Level)
				assert.Equal(t, testCase.message, record.Message)
				hasError := false
				record.Attrs(func(attr slog.Attr) bool {
					hasError = hasError || attr.Key == "error"
					return true
				})
				assert.True(t, hasError)
			}
		})
	}
}

func TestParseConfigurationEmptyFile(t *testing.T) {
	assert.Nil(t, parse(t, ""))
	assert.Nil(t, parse(t, "# only a comment\n"))
}

func TestParseConfigurationIgnoresUnknownKeys(t *testing.T) {
	configuration := parse(t, "http: {port: 1234, unknown-key: 1}\nbogus: 2\n"+requiredFields)
	assert.NotNil(t, configuration)
}

func TestSampleConfigurationParses(t *testing.T) {
	configuration := ParseConfiguration(t.Context(), "../../config.sample.yaml")
	if assert.NotNil(t, configuration) {
		assert.Equal(t, "!somewhere:example.com", configuration.Matrix.RoomMapping["warnings"])
	}
}

func TestParseConfigurationIgnoresTheCaseOfKeys(t *testing.T) {
	t.Setenv("KEY", "Basic-Password")
	testCases := map[string]string{
		"password":        "http:\n  port: 1234\n  Basic-Password: secret\n",
		"every-key":       "HTTP:\n  PORT: 1234\n  BASIC-PASSWORD: secret\n",
		"variable":        "http:\n  port: 1234\n  ${KEY}: secret\n",
		"key-alias":       "name: &key Basic-Password\nhttp:\n  port: 1234\n  *key : secret\n",
		"section-alias":   "shared: &shared {Port: 1234, Basic-Password: secret}\nhttp: *shared\n",
		"merge":           "shared: &shared {Basic-Password: secret}\nhttp:\n  port: 1234\n  <<: *shared\n",
		"list-of-merges":  "a: &a {Port: 1234}\nb: &b {Basic-Password: secret}\nhttp:\n  <<: [*a, *b]\n",
		"merge-in-merged": "a: &a {Basic-Password: secret}\nb: &b\n  Port: 1234\n  <<: *a\nhttp:\n  <<: *b\n",
	}
	for name, body := range testCases {
		t.Run(name, func(t *testing.T) {
			configuration := parse(t, body+requiredFields)
			if assert.NotNil(t, configuration) {
				assert.Equal(t, 1234, configuration.HTTPServer.Port)
				assert.Equal(t, "secret", configuration.HTTPServer.BasicPassword)
			}
		})
	}
}

func TestParseConfigurationNormalizesAnAnchorForEverySection(t *testing.T) {
	configuration := parse(t, `
shared: &shared {Port: 1234, Basic-Password: secret, User-ID: u, Access-Token: t}
matrix:
  homeserver-url: h
  <<: *shared
http:
  <<: *shared
templating: {firing-template: x}
`)
	if assert.NotNil(t, configuration) {
		assert.Equal(t, 1234, configuration.HTTPServer.Port)
		assert.Equal(t, "secret", configuration.HTTPServer.BasicPassword)
		assert.Equal(t, "u", configuration.Matrix.UserID)
		assert.Equal(t, "t", configuration.Matrix.AccessToken)
	}
}

func TestParseConfigurationKeepsTheCaseOfMapKeys(t *testing.T) {
	configuration := parse(t, `
http: {port: 1234}
matrix:
  homeserver-url: h
  user-id: u
  access-token: t
  Room-Mapping: {Port: "!a:example.com"}
templating:
  firing-template: x
  Computed-Values:
    - Values: {Color: red}
      When-Matching-Labels: {Values: V}
`)
	if assert.NotNil(t, configuration) {
		assert.Equal(t, map[string]string{"Port": "!a:example.com"}, configuration.Matrix.RoomMapping)
		assert.Equal(t, []ComputedValue{{
			Values:       KeyValue{"Color": "red"},
			LabelMatcher: KeyValue{"Values": "V"},
		}}, configuration.Templating.ComputedValues)
	}
}
