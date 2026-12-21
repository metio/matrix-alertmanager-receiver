/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package handler

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

type AuthorizerFunc func(request *http.Request) bool

func CreateAlwaysAllowedAuthorizer() AuthorizerFunc {
	return func(request *http.Request) bool {
		return true
	}
}

// credentialEqual compares two credentials in time independent of their
// content. Hashing first gives both operands the same length, so the
// comparison does not reveal the length of the expected credential either.
var credentialEqual = func(supplied string, expected string) bool {
	suppliedDigest := sha256.Sum256([]byte(supplied))
	expectedDigest := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(suppliedDigest[:], expectedDigest[:]) == 1
}

func CreateBasicAuthAuthorizer(username string, password string) AuthorizerFunc {
	return func(request *http.Request) bool {
		basicUsername, basicPassword, ok := request.BasicAuth()
		// Both comparisons run on every request, so a wrong username takes as
		// long as a wrong password.
		userMatch := credentialEqual(basicUsername, username)
		passMatch := credentialEqual(basicPassword, password)
		return ok && userMatch && passMatch
	}
}
