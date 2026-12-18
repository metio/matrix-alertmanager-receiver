/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package main

import "testing"

func TestNewServerSetsTimeouts(t *testing.T) {
	server := newServer("127.0.0.1:0")
	if server.ReadHeaderTimeout <= 0 {
		t.Error("expected a ReadHeaderTimeout")
	}
	if server.ReadTimeout <= 0 {
		t.Error("expected a ReadTimeout")
	}
	if server.WriteTimeout <= 0 {
		t.Error("expected a WriteTimeout")
	}
	if server.IdleTimeout <= 0 {
		t.Error("expected an IdleTimeout")
	}
}
