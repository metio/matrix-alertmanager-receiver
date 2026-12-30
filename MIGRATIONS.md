<!--
SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
SPDX-License-Identifier: GPL-3.0-or-later
 -->

This file contains migration guidelines for updating the matrix-alertmanager-receiver on your systems.

# Starting with the release after 2026.12.23

- Requests to the alerts path without a room, such as `/alerts/`, are answered with `400 Bad Request` unless `matrix.room-mapping` has an empty key. Add the room to the webhook URL of your Alertmanager, or map the empty key to a default room.
- Requests are answered with `502 Bad Gateway` when joining the room or sending a message fails for at least one alert. An Alertmanager then retries the whole alert group, so alerts that were already delivered can appear more than once.
- Alerts that the configured template cannot render are posted as a fallback message with their status and labels instead of being dropped.
- A configuration file that does not decode stops the receiver with the cause in the log. This covers YAML syntax errors and values of the wrong type, such as a quoted `port: "1234"` or a list as `basic-password`, which used to leave the field at its zero value.
- Environment variables are expanded inside a parsed value or key, so their content can no longer add YAML structure such as lists, mappings, anchors, comments or further keys. Split a variable that carries further lines, for example a user name followed by a `basic-password` line, into one variable per key. Those lines become part of the value, and **the receiver starts without authentication when the password was among them**.
- In block style, `key: ${VAR}` and `key: "${VAR}"` both take the value verbatim. Inside `{...}` and `[...]` a reference must be quoted, as in `{basic-password: "${PW}"}`, because its braces are YAML syntax there. An unquoted one stops the receiver. `port` and `metrics-enabled` take a variable only in block style, since a quoted value is text.
- Values of text fields are taken as written. `basic-password: 0123` and `access-token: yes` used to become `83` and `true`, and stay `0123` and `yes`.
- A key defined twice in one mapping is an error, also when the two spellings differ only in case. One of them used to win.

# Starting with version 2025.9.17

- The `templating.computed-values` feature is DEPRECATED and will be removed in a future version. Use Go template [variable assignments](https://pkg.go.dev/text/template#hdr-Variables) instead.
