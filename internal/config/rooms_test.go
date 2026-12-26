/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAcceptsRoom(t *testing.T) {
	tests := map[string]struct {
		mapping  map[string]string
		room     string
		expected bool
	}{
		"empty room without mapping":  {room: "", expected: false},
		"empty room with other key":   {mapping: map[string]string{"ops": "!ops:example.com"}, room: "", expected: false},
		"empty room with empty key":   {mapping: map[string]string{"": "!default:example.com"}, room: "", expected: true},
		"short name without mapping":  {room: "ops", expected: true},
		"room ID without mapping":     {room: "!a:example.com", expected: true},
		"room with slash, not mapped": {room: "team/ops", expected: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.expected, Matrix{RoomMapping: test.mapping}.AcceptsRoom(test.room))
		})
	}
}
