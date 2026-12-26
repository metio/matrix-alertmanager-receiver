/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package alertmanager

import (
	"testing"

	"github.com/prometheus/alertmanager/template"
	"github.com/stretchr/testify/assert"
)

func TestFallbackMessageEscapesAndSortsLabels(t *testing.T) {
	message := FallbackMessage(template.Alert{
		Status: "firing",
		Labels: template.KV{"zone": "a", "alertname": "<b>Disk</b>"},
	})

	assert.Equal(t, `<strong>[FIRING]</strong> This alert could not be rendered with the configured template.<br/>`+
		`<code>alertname="&lt;b&gt;Disk&lt;/b&gt;"</code>, <code>zone="a"</code>`, message)
}

func TestFallbackMessageWithoutLabels(t *testing.T) {
	message := FallbackMessage(template.Alert{Status: "resolved"})

	assert.Equal(t, "<strong>[RESOLVED]</strong> This alert could not be rendered with the configured template.", message)
}
