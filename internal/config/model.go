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
	HTTPServer HTTPServer `yaml:"http"`
	Matrix     Matrix     `yaml:"matrix"`
	Templating Templating `yaml:"templating"`
}

func (c *Configuration) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Any("http", c.HTTPServer.LogValue()),
		slog.Any("matrix", c.Matrix.LogValue()),
		slog.Any("templating", c.Templating.LogValue()),
	)
}

type HTTPServer struct {
	Address          string `yaml:"address"`
	Port             int    `yaml:"port"`
	AlertsPathPrefix string `yaml:"alerts-path-prefix"`
	MetricsPath      string `yaml:"metrics-path"`
	MetricsEnabled   bool   `yaml:"metrics-enabled"`
	BasicUsername    string `yaml:"basic-username"`
	BasicPassword    string `yaml:"basic-password"`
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
	HomeServerURL string            `yaml:"homeserver-url"`
	UserID        string            `yaml:"user-id"`
	AccessToken   string            `yaml:"access-token"`
	Proxy         string            `yaml:"proxy"`
	RoomMapping   map[string]string `yaml:"room-mapping"`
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
	ExternalURLMapping  KeyValue        `yaml:"external-url-mapping"`
	GeneratorURLMapping KeyValue        `yaml:"generator-url-mapping"`
	ComputedValues      []ComputedValue `yaml:"computed-values"`
	Firing              string          `yaml:"firing-template"`
	Resolved            string          `yaml:"resolved-template"`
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
	Values            KeyValue `yaml:"values"`
	LabelMatcher      KeyValue `yaml:"when-matching-labels"`
	AnnotationMatcher KeyValue `yaml:"when-matching-annotations"`
	StatusMatcher     string   `yaml:"when-matching-status"`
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
