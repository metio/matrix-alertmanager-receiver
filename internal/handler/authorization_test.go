/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package handler

import (
	"net/http"
	"reflect"
	"testing"
)

func TestAlwaysAllowedAuthorizer(t *testing.T) {
	tests := map[string]struct {
		authorizer AuthorizerFunc
		want       bool
	}{
		"always-allowed": {
			authorizer: CreateAlwaysAllowedAuthorizer(),
			want:       true,
		},
	}
	for name, testcase := range tests {
		t.Run(name, func(t *testing.T) {
			request := http.Request{}
			if got := testcase.authorizer(&request); !reflect.DeepEqual(got, testcase.want) {
				t.Errorf("got %v, want %v", got, testcase.want)
			}
		})
	}
}

func TestCreateBasicAuthAuthorizer(t *testing.T) {
	tests := map[string]struct {
		authorizer AuthorizerFunc
		username   string
		password   string
		want       bool
	}{
		"correct-credentials": {
			authorizer: CreateBasicAuthAuthorizer("alertmanager", "some-password"),
			username:   "alertmanager",
			password:   "some-password",
			want:       true,
		},
		"wrong-username": {
			authorizer: CreateBasicAuthAuthorizer("alertmanager", "some-password"),
			username:   "someone",
			password:   "some-password",
			want:       false,
		},
		"wrong-password": {
			authorizer: CreateBasicAuthAuthorizer("alertmanager", "some-password"),
			username:   "alertmanager",
			password:   "something",
			want:       false,
		},
		"no-credentials": {
			authorizer: CreateBasicAuthAuthorizer("alertmanager", "some-password"),
			username:   "",
			password:   "",
			want:       false,
		},
	}
	for name, testcase := range tests {
		t.Run(name, func(t *testing.T) {
			request := http.Request{Header: map[string][]string{}}
			if testcase.username != "" && testcase.password != "" {
				request.SetBasicAuth(testcase.username, testcase.password)
			}
			if got := testcase.authorizer(&request); !reflect.DeepEqual(got, testcase.want) {
				t.Errorf("got %v, want %v", got, testcase.want)
			}
		})
	}
}

func TestCreateBasicAuthAuthorizerComparesInConstantTime(t *testing.T) {
	type comparison struct{ supplied, expected string }
	tests := map[string]struct {
		username string
		password string
	}{
		"correct-credentials": {username: "alertmanager", password: "some-password"},
		"wrong-username":      {username: "someone", password: "some-password"},
		"wrong-password":      {username: "alertmanager", password: "something"},
		"both-wrong":          {username: "someone", password: "something"},
	}
	for name, testcase := range tests {
		t.Run(name, func(t *testing.T) {
			original := credentialEqual
			t.Cleanup(func() { credentialEqual = original })
			var comparisons []comparison
			credentialEqual = func(supplied string, expected string) bool {
				comparisons = append(comparisons, comparison{supplied, expected})
				return original(supplied, expected)
			}

			request := http.Request{Header: map[string][]string{}}
			request.SetBasicAuth(testcase.username, testcase.password)
			CreateBasicAuthAuthorizer("alertmanager", "some-password")(&request)

			want := []comparison{
				{testcase.username, "alertmanager"},
				{testcase.password, "some-password"},
			}
			if !reflect.DeepEqual(comparisons, want) {
				t.Errorf("got comparisons %v, want %v", comparisons, want)
			}
		})
	}
}

func TestCredentialEqual(t *testing.T) {
	tests := map[string]struct {
		supplied string
		expected string
		want     bool
	}{
		"equal":          {supplied: "secret", expected: "secret", want: true},
		"different":      {supplied: "secrex", expected: "secret", want: false},
		"prefix":         {supplied: "sec", expected: "secret", want: false},
		"empty-supplied": {supplied: "", expected: "secret", want: false},
		"both-empty":     {supplied: "", expected: "", want: true},
	}
	for name, testcase := range tests {
		t.Run(name, func(t *testing.T) {
			if got := credentialEqual(testcase.supplied, testcase.expected); got != testcase.want {
				t.Errorf("got %v, want %v", got, testcase.want)
			}
		})
	}
}
