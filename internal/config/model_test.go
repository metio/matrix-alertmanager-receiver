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

// The secrets are spliced into the URLs so that no credential URL stands in the source, which secret
// scanners report.
const (
	proxySecret      = "pr0xy-s3cret"
	homeserverSecret = "h0me-s3cret"
	tokenSecret      = "t0ken-s3cret"
	basicSecret      = "b4sic-s3cret"
	accessSecret     = "acc3ss-s3cret"
)

func TestMatrixLogValue_RedactsURLCredentials(t *testing.T) {
	testCases := map[string]struct {
		matrix Matrix
		secret string
		want   string
	}{
		"proxy with password": {
			matrix: Matrix{HomeServerURL: "https://matrix.example.com", Proxy: "http://user:" + proxySecret + "@proxy:3128"},
			secret: proxySecret,
			want:   `"proxy":"http://user:xxxxx@proxy:3128"`,
		},
		"scheme-less proxy with password": {
			matrix: Matrix{HomeServerURL: "https://matrix.example.com", Proxy: "user:" + proxySecret + "@proxy:3128"},
			secret: proxySecret,
			want:   `"proxy":"xxxxx"`,
		},
		"unparseable proxy with password": {
			matrix: Matrix{HomeServerURL: "https://matrix.example.com", Proxy: "http://user:" + proxySecret + "@proxy:31x8"},
			secret: proxySecret,
			want:   `"proxy":"xxxxx"`,
		},
		"homeserver with password": {
			matrix: Matrix{HomeServerURL: "https://bot:" + homeserverSecret + "@matrix.example.com"},
			secret: homeserverSecret,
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
		HTTPServer: HTTPServer{BasicUsername: "alertmanager", BasicPassword: basicSecret},
		Matrix:     Matrix{HomeServerURL: "https://matrix.example.com", AccessToken: accessSecret},
	}
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("test", slog.Any("configuration", c.LogValue()))
	assert.NotContains(t, buf.String(), basicSecret)
	assert.NotContains(t, buf.String(), accessSecret)
}

func TestRedactURL(t *testing.T) {
	testCases := map[string]struct {
		raw    string
		secret string
		want   string
	}{
		"empty":                    {raw: "", want: ""},
		"plain URL":                {raw: "https://matrix.example.com", want: "https://matrix.example.com"},
		"host only":                {raw: "example.com", want: "example.com"},
		"host and port":            {raw: "proxy:3128", want: "proxy:3128"},
		"user and password":        {raw: "http://user:" + proxySecret + "@proxy:3128", secret: proxySecret, want: "http://user:xxxxx@proxy:3128"},
		"user-only token":          {raw: "http://" + tokenSecret + "@proxy:3128", secret: tokenSecret, want: "http://xxxxx@proxy:3128"},
		"token and empty password": {raw: "http://" + tokenSecret + ":@proxy:3128", secret: tokenSecret, want: "http://xxxxx@proxy:3128"},
		"scheme-less":              {raw: "user:" + proxySecret + "@proxy:3128", secret: proxySecret, want: "xxxxx"},
		"invalid port":             {raw: "http://user:" + proxySecret + "@proxy:31x8", secret: proxySecret, want: "xxxxx"},
		"space in user info":       {raw: "http://us er:" + proxySecret + "@proxy:3128", secret: proxySecret, want: "xxxxx"},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			got := redactURL(testCase.raw)
			assert.Equal(t, testCase.want, got)
			if testCase.secret != "" {
				assert.NotContains(t, got, testCase.secret)
			}
		})
	}
}
