/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package matrix

import (
	"errors"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix"
)

func TestWithoutURL(t *testing.T) {
	// Variables keep credential URLs out of the source, which secret scanners report, and the
	// deliberately invalid URL out of reach of staticcheck.
	proxySecret, homeserverSecret := "pr0xy-s3cret", "h0me-s3cret"
	_, proxyErr := url.Parse("http://user:" + proxySecret + "@proxy:31x8")
	require.Error(t, proxyErr)
	_, homeserverErr := mautrix.ParseAndNormalizeBaseURL("https://bot:" + homeserverSecret + "@matrix.example.com:8x")
	require.Error(t, homeserverErr)
	var homeserverURLErr *url.Error
	require.ErrorAs(t, homeserverErr, &homeserverURLErr)

	testCases := map[string]struct {
		err    error
		secret string
		want   string
	}{
		"proxy":      {err: proxyErr, secret: proxySecret, want: `invalid port ":31x8" after host`},
		"homeserver": {err: homeserverErr, secret: homeserverSecret, want: homeserverURLErr.Err.Error()},
		"other":      {err: errors.New("failed to parse fixed URL 'bot:" + homeserverSecret + "@x'"), secret: homeserverSecret, want: "invalid URL"},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			got := withoutURL(testCase.err).Error()
			assert.Equal(t, testCase.want, got)
			assert.NotContains(t, got, testCase.secret)
		})
	}
}
