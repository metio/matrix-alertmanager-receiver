/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package config

import (
	"log/slog"
	"net/url"
	"strings"
)

type Configuration struct {
	HTTPServer HTTPServer `json:"http"`
	Matrix     Matrix     `json:"matrix"`
	Templating Templating `json:"templating"`
}

func (c *Configuration) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Any("http", c.HTTPServer.LogValue()),
		slog.Any("matrix", c.Matrix.LogValue()),
		slog.Any("templating", c.Templating.LogValue()),
	)
}

type HTTPServer struct {
	Address          string `json:"address"`
	Port             int    `json:"port"`
	AlertsPathPrefix string `json:"alerts-path-prefix"`
	MetricsPath      string `json:"metrics-path"`
	MetricsEnabled   bool   `json:"metrics-enabled"`
	BasicUsername    string `json:"basic-username"`
	BasicPassword    string `json:"basic-password"`
}

func (h *HTTPServer) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("address", h.Address),
		slog.Int("port", h.Port),
		slog.String("alerts-path", h.AlertsPathPrefix),
		slog.String("metrics-path", h.MetricsPath),
		slog.Bool("metrics-enabled", h.MetricsEnabled),
		slog.String("basic-username", h.BasicUsername),
	)
}

type Matrix struct {
	HomeServerURL string            `json:"homeserver-url"`
	UserID        string            `json:"user-id"`
	AccessToken   string            `json:"access-token"`
	Proxy         string            `json:"proxy"`
	RoomMapping   map[string]string `json:"room-mapping"`
}

func (m *Matrix) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("homeserver-url", redactURL(m.HomeServerURL)),
		slog.String("user-id", m.UserID),
		slog.String("proxy", redactURL(m.Proxy)),
		slog.Any("room-mapping", m.RoomMapping),
	)
}

type Templating struct {
	ExternalURLMapping  KeyValue        `json:"external-url-mapping"`
	GeneratorURLMapping KeyValue        `json:"generator-url-mapping"`
	ComputedValues      []ComputedValue `json:"computed-values"`
	Firing              string          `json:"firing-template"`
	Resolved            string          `json:"resolved-template"`
}

func (t *Templating) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("firing-template", t.Firing),
		slog.String("resolved-template", t.Resolved),
		slog.Any("external-url-mapping", t.ExternalURLMapping),
		slog.Any("computed-values", t.ComputedValues),
	)
}

type KeyValue map[string]string

type ComputedValue struct {
	Values            KeyValue `json:"values"`
	LabelMatcher      KeyValue `json:"when-matching-labels"`
	AnnotationMatcher KeyValue `json:"when-matching-annotations"`
	StatusMatcher     string   `json:"when-matching-status"`
}

// OtherRoomLabel is the metric label for every room outside the room mapping. Rooms arrive
// verbatim from the request path, so labelling them as they are would let any client create
// unbounded time series.
const OtherRoomLabel = "other"

// RoomLabel returns the metric label for a room: the room itself when the room mapping names it
// as a key or a target, OtherRoomLabel otherwise.
func (m Matrix) RoomLabel(room string) string {
	if _, ok := m.RoomMapping[room]; ok {
		return room
	}
	for _, mapped := range m.RoomMapping {
		if mapped == room {
			return room
		}
	}
	return OtherRoomLabel
}

// AcceptsRoom reports whether a request for room can be delivered. Every room named in the
// request path can; the empty room only when the room mapping has an empty key, which makes
// the bare alerts path a default room.
func (m Matrix) AcceptsRoom(room string) bool {
	if room != "" {
		return true
	}
	_, ok := m.RoomMapping[room]
	return ok
}

// redacted replaces credentials in logged URLs, the same marker net/url's Redacted uses.
const redacted = "xxxxx"

// redactURL returns raw with the credentials of its userinfo replaced by redacted. A value whose
// userinfo cannot be located - it does not parse, or it parses without a user but contains '@',
// as the scheme-less user:password@host does - is replaced as a whole, which also hides URLs that
// carry '@' only in their path or query. A user name with no or an empty password is replaced
// too, since proxies and homeservers take bearer tokens that way.
func redactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return redacted
	}
	if u.User == nil {
		if strings.Contains(raw, "@") {
			return redacted
		}
		return raw
	}
	if password, _ := u.User.Password(); password != "" {
		return u.Redacted()
	}
	u.User = url.User(redacted)
	return u.String()
}
