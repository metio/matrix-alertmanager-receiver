<!--
SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
SPDX-License-Identifier: GPL-3.0-or-later
 -->

This file contains migration guidelines for updating the matrix-alertmanager-receiver on your systems.

# Starting with the release after 2026.12.23

- Requests to the alerts path without a room, such as `/alerts/`, are answered with `400 Bad Request` unless `matrix.room-mapping` has an empty key. Add the room to the webhook URL of your Alertmanager, or map the empty key to a default room.
- Requests are answered with `502 Bad Gateway` when joining the room or sending a message fails for at least one alert. An Alertmanager then retries the whole alert group, so alerts that were already delivered can appear more than once.
- Alerts that the configured template cannot render are posted as a fallback message with their status and labels instead of being dropped.

# Starting with version 2025.9.17

- The `templating.computed-values` feature is DEPRECATED and will be removed in a future version. Use Go template [variable assignments](https://pkg.go.dev/text/template#hdr-Variables) instead.
