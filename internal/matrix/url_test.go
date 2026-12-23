/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package matrix

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix"
)

func TestWithoutURL(t *testing.T) {
	// Joined at run time so staticcheck does not reject the deliberately invalid literal.
	invalidProxy := strings.Join([]string{"http://user:pr0xy-s3cret@proxy", "31x8"}, ":")
	_, proxyErr := url.Parse(invalidProxy)
	require.Error(t, proxyErr)
	_, homeserverErr := mautrix.ParseAndNormalizeBaseURL("https://bot:h0me-s3cret@matrix.example.com:8x")
	require.Error(t, homeserverErr)
	var homeserverURLErr *url.Error
	require.ErrorAs(t, homeserverErr, &homeserverURLErr)

	testCases := map[string]struct {
		err    error
		secret string
		want   string
	}{
		"proxy":      {err: proxyErr, secret: "pr0xy-s3cret", want: `invalid port ":31x8" after host`},
		"homeserver": {err: homeserverErr, secret: "h0me-s3cret", want: homeserverURLErr.Err.Error()},
		"other":      {err: errors.New("failed to parse fixed URL 'bot:h0me-s3cret@x'"), secret: "h0me-s3cret", want: "invalid URL"},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			got := withoutURL(testCase.err).Error()
			assert.Equal(t, testCase.want, got)
			assert.NotContains(t, got, testCase.secret)
		})
	}
}
