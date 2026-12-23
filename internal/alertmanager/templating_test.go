/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package alertmanager

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/metio/matrix-alertmanager-receiver/internal/config"
	amtemplate "github.com/prometheus/alertmanager/template"
	"github.com/stretchr/testify/assert"
)

func TestMaybeMapValue(t *testing.T) {
	testCases := map[string]struct {
		original string
		mapping  map[string]string
		expected string
	}{
		"single-mapped": {
			original: "alertmanager:9093",
			mapping: map[string]string{
				"alertmanager:9093": "https://alertmanager.example.com",
			},
			expected: "https://alertmanager.example.com",
		},
		"multi-mapped": {
			original: "alertmanager:9093",
			mapping: map[string]string{
				"alertmanager:9093": "https://alertmanager.example.com",
				"alerts:12345":      "https://alertmanager.example.com",
			},
			expected: "https://alertmanager.example.com",
		},
		"single-not-mapped": {
			original: "alerts:12345",
			mapping: map[string]string{
				"alertmanager:9093": "https://alertmanager.example.com",
			},
			expected: "alerts:12345",
		},
		"empty-mapping-data": {
			original: "alerts:12345",
			mapping:  map[string]string{},
			expected: "alerts:12345",
		},
		"empty-data": {
			original: "",
			mapping:  map[string]string{},
			expected: "",
		},
		"single-original": {
			original: "",
			mapping: map[string]string{
				"alertmanager:9093": "https://alertmanager.example.com",
			},
			expected: "",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, maybeMapValue(testCase.original, testCase.mapping))
		})
	}
}

func TestSilenceURL(t *testing.T) {
	testCases := map[string]struct {
		alert       amtemplate.Alert
		externalURL string
		expected    string
	}{
		"no-labels": {
			alert:       amtemplate.Alert{},
			externalURL: "example.com/",
			expected:    "example.com/#/silences/new",
		},
		"no-slash": {
			alert:       amtemplate.Alert{},
			externalURL: "example.com",
			expected:    "example.com/#/silences/new",
		},
		"one-label": {
			alert: amtemplate.Alert{
				Labels: map[string]string{
					"something": "value",
				},
			},
			externalURL: "example.com",
			expected:    "example.com/#/silences/new?filter=%7Bsomething%3D%22value%22%7D",
		},
		"multiple-labels": {
			alert: amtemplate.Alert{
				Labels: map[string]string{
					"something": "value",
					"else":      "other",
					"more":      "labels",
				},
			},
			externalURL: "example.com",
			expected:    "example.com/#/silences/new?filter=%7Belse%3D%22other%22%2C%20more%3D%22labels%22%2C%20something%3D%22value%22%7D",
		},
		"backslash-and-quote": {
			alert: amtemplate.Alert{
				Labels: map[string]string{
					"path": "C:\\tmp \"x\"",
				},
			},
			externalURL: "example.com",
			expected:    "example.com/#/silences/new?filter=%7Bpath%3D%22C%3A%5C%5Ctmp%20%5C%22x%5C%22%22%7D",
		},
		"newline": {
			alert: amtemplate.Alert{
				Labels: map[string]string{
					"msg": "line one\nline two",
				},
			},
			externalURL: "example.com",
			expected:    "example.com/#/silences/new?filter=%7Bmsg%3D%22line%20one%5Cnline%20two%22%7D",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, silenceURL(testCase.alert, testCase.externalURL))
		})
	}
}

func TestReplace(t *testing.T) {
	testCases := map[string]struct {
		templateStr string
		expected    string
	}{
		"replace-all": {
			templateStr: `{{ "foo bar foo" | Replace "foo" "baz" }}`,
			expected:    "baz bar baz",
		},
		"no-match": {
			templateStr: `{{ "foo bar" | Replace "xyz" "baz" }}`,
			expected:    "foo bar",
		},
		"empty-string": {
			templateStr: `{{ "" | Replace "foo" "baz" }}`,
			expected:    "",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			templatingFunc := CreateTemplatingFunc(context.Background(), config.Templating{Firing: testCase.templateStr})
			result, err := templatingFunc(amtemplate.Alert{}, &amtemplate.Data{})
			assert.NoError(t, err)
			assert.Equal(t, testCase.expected, result)
		})
	}
}

func TestRegexReplace(t *testing.T) {
	testCases := map[string]struct {
		templateStr string
		expected    string
	}{
		"simple-replace": {
			templateStr: `{{ "foo bar foo" | RegexReplace "foo" "baz" }}`,
			expected:    "baz bar baz",
		},
		"pattern-match": {
			templateStr: `{{ "version 1.2.3" | RegexReplace "\\d+\\.\\d+" "X.Y" }}`,
			expected:    "version X.Y.3",
		},
		"invalid-pattern": {
			templateStr: `{{ "foo bar" | RegexReplace "[" "baz" }}`,
			expected:    "foo bar",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			templatingFunc := CreateTemplatingFunc(context.Background(), config.Templating{Firing: testCase.templateStr})
			result, err := templatingFunc(amtemplate.Alert{}, &amtemplate.Data{})
			assert.NoError(t, err)
			assert.Equal(t, testCase.expected, result)
		})
	}
}

func TestComputedValues(t *testing.T) {
	testCases := map[string]struct {
		alert    amtemplate.Alert
		values   []config.ComputedValue
		expected map[string]string
	}{
		"no-values": {
			alert:    amtemplate.Alert{},
			values:   []config.ComputedValue{},
			expected: map[string]string{},
		},
		"no-matcher": {
			alert: amtemplate.Alert{},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
				},
			},
			expected: map[string]string{
				"key": "value",
			},
		},
		"status-matcher-miss": {
			alert: amtemplate.Alert{
				Status: "firing",
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					StatusMatcher: "resolved",
				},
			},
			expected: map[string]string{},
		},
		"status-matcher-hit": {
			alert: amtemplate.Alert{
				Status: "firing",
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					StatusMatcher: "firing",
				},
			},
			expected: map[string]string{
				"key": "value",
			},
		},
		"label-matcher-miss": {
			alert: amtemplate.Alert{
				Labels: map[string]string{
					"label": "value",
				},
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					LabelMatcher: map[string]string{
						"label": "different",
					},
				},
			},
			expected: map[string]string{},
		},
		"label-matcher-hit": {
			alert: amtemplate.Alert{
				Labels: map[string]string{
					"label": "same",
				},
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					LabelMatcher: map[string]string{
						"label": "same",
					},
				},
			},
			expected: map[string]string{
				"key": "value",
			},
		},
		"annotation-matcher-miss": {
			alert: amtemplate.Alert{
				Annotations: map[string]string{
					"annotation": "value",
				},
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					AnnotationMatcher: map[string]string{
						"annotation": "different",
					},
				},
			},
			expected: map[string]string{},
		},
		"annotation-matcher-hit": {
			alert: amtemplate.Alert{
				Annotations: map[string]string{
					"annotation": "same",
				},
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					AnnotationMatcher: map[string]string{
						"annotation": "same",
					},
				},
			},
			expected: map[string]string{
				"key": "value",
			},
		},
		"multiple-matcher-hit": {
			alert: amtemplate.Alert{
				Status: "firing",
				Labels: map[string]string{
					"label": "same",
				},
				Annotations: map[string]string{
					"annotation": "same",
				},
			},
			values: []config.ComputedValue{
				{
					Values: map[string]string{
						"key": "value",
					},
					StatusMatcher: "firing",
					LabelMatcher: map[string]string{
						"label": "same",
					},
					AnnotationMatcher: map[string]string{
						"annotation": "same",
					},
				},
			},
			expected: map[string]string{
				"key": "value",
			},
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, computeValues(testCase.alert, testCase.values))
		})
	}
}

// recordingHandler keeps every record it receives so a test can inspect what was logged.
type recordingHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, record slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, record.Clone())
	return nil
}

func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *recordingHandler) WithGroup(string) slog.Handler { return h }

// TestGeneratorURLMappedLog swaps the process-wide default logger and therefore must not run in parallel.
func TestGeneratorURLMappedLog(t *testing.T) {
	handler := &recordingHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(prev) })

	templating := CreateTemplatingFunc(context.Background(), config.Templating{
		Firing:              "x",
		ExternalURLMapping:  config.KeyValue{"http://am:9093": "https://am.example.com"},
		GeneratorURLMapping: config.KeyValue{"http://prom:9090/graph": "https://prom.example.com/graph"},
	})
	_, err := templating(amtemplate.Alert{GeneratorURL: "http://prom:9090/graph"}, &amtemplate.Data{ExternalURL: "http://am:9093"})
	assert.NoError(t, err)

	handler.mu.Lock()
	defer handler.mu.Unlock()
	var attrs []map[string]string
	for _, record := range handler.records {
		if record.Message != "GeneratorURL mapped" {
			continue
		}
		values := map[string]string{}
		record.Attrs(func(attr slog.Attr) bool {
			values[attr.Key] = attr.Value.String()
			return true
		})
		attrs = append(attrs, values)
	}
	if assert.Len(t, attrs, 1) {
		assert.Equal(t, "http://prom:9090/graph", attrs[0]["original-url"])
		assert.Equal(t, "https://prom.example.com/graph", attrs[0]["mapped-url"])
	}
}
