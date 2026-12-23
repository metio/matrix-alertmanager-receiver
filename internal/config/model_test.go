/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package config

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMatrixLogValue_RedactsURLCredentials(t *testing.T) {
	testCases := map[string]struct {
		matrix Matrix
		secret string
		want   string
	}{
		"proxy with password": {
			matrix: Matrix{HomeServerURL: "https://matrix.example.com", Proxy: "http://user:pr0xy-s3cret@proxy:3128"},
			secret: "pr0xy-s3cret",
			want:   `"proxy":"http://user:xxxxx@proxy:3128"`,
		},
		"scheme-less proxy with password": {
			matrix: Matrix{HomeServerURL: "https://matrix.example.com", Proxy: "user:pr0xy-s3cret@proxy:3128"},
			secret: "pr0xy-s3cret",
			want:   `"proxy":"xxxxx"`,
		},
		"unparseable proxy with password": {
			matrix: Matrix{HomeServerURL: "https://matrix.example.com", Proxy: "http://user:pr0xy-s3cret@proxy:31x8"},
			secret: "pr0xy-s3cret",
			want:   `"proxy":"xxxxx"`,
		},
		"homeserver with password": {
			matrix: Matrix{HomeServerURL: "https://bot:h0me-s3cret@matrix.example.com"},
			secret: "h0me-s3cret",
			want:   `"homeserver-url":"https://bot:xxxxx@matrix.example.com"`,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			m := testCase.matrix
			slog.New(slog.NewJSONHandler(&buf, nil)).Info("test", slog.Any("matrix", m.LogValue()))
			assert.NotContains(t, buf.String(), testCase.secret)
			assert.Contains(t, buf.String(), testCase.want)
		})
	}
}

func TestConfigurationLogValue_OmitsSecrets(t *testing.T) {
	var buf bytes.Buffer
	c := Configuration{
		HTTPServer: HTTPServer{BasicUsername: "alertmanager", BasicPassword: "b4sic-s3cret"},
		Matrix:     Matrix{HomeServerURL: "https://matrix.example.com", AccessToken: "acc3ss-s3cret"},
	}
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("test", slog.Any("configuration", c.LogValue()))
	assert.NotContains(t, buf.String(), "b4sic-s3cret")
	assert.NotContains(t, buf.String(), "acc3ss-s3cret")
}
