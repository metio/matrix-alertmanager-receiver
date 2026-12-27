/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package alertmanager

import (
	"fmt"
	"html"
	"maps"
	"slices"
	"strings"

	amtemplate "github.com/prometheus/alertmanager/template"
)

// FallbackMessage renders an alert without the configured templates, for an alert the
// templates fail on. It names the status and every label, escaped, so the alert still
// reaches the room.
func FallbackMessage(alert amtemplate.Alert) string {
	var message strings.Builder
	fmt.Fprintf(&message, "<strong>[%s]</strong> This alert could not be rendered with the configured template.",
		html.EscapeString(strings.ToUpper(alert.Status)))
	for i, key := range slices.Sorted(maps.Keys(alert.Labels)) {
		separator := ", "
		if i == 0 {
			separator = "<br/>"
		}
		fmt.Fprintf(&message, `%s<code>%s="%s"</code>`, separator, html.EscapeString(key), html.EscapeString(alert.Labels[key]))
	}
	return message.String()
}
