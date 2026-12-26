/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/metio/matrix-alertmanager-receiver/internal/alertmanager"
	"github.com/metio/matrix-alertmanager-receiver/internal/config"
	"github.com/prometheus/alertmanager/template"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestAlertsHandlerRejectsOversizedBody(t *testing.T) {
	sent := 0
	alertsHandler := AlertsHandler(context.Background(),
		func(string, string) error { sent++; return nil },
		func(template.Alert, *template.Data) (string, error) { return "message", nil },
		CreateRoomExtractor("/alerts/"),
		CreateAlwaysAllowedAuthorizer(),
		func(room string) string { return room },
		func(string) bool { return true })

	alert := `{"status":"firing","labels":{},"annotations":{}},`
	count := MaxAlertsBodyBytes/len(alert) + 1
	body := `{"alerts":[` + strings.Repeat(alert, count) + `{"status":"firing"}]}`

	request := httptest.NewRequest(http.MethodPost, "/alerts/room", bytes.NewBufferString(body))
	recorder := httptest.NewRecorder()
	alertsHandler(recorder, request)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status %d, got %d", http.StatusRequestEntityTooLarge, recorder.Code)
	}
	if sent != 0 {
		t.Errorf("expected no messages to be sent, got %d", sent)
	}
}

func TestAlertsHandlerAcceptsBodyWithinLimit(t *testing.T) {
	sent := 0
	alertsHandler := AlertsHandler(context.Background(),
		func(string, string) error { sent++; return nil },
		func(template.Alert, *template.Data) (string, error) { return "message", nil },
		CreateRoomExtractor("/alerts/"),
		CreateAlwaysAllowedAuthorizer(),
		func(room string) string { return room },
		func(string) bool { return true })

	request := httptest.NewRequest(http.MethodPost, "/alerts/room", strings.NewReader(`{"alerts":[{"status":"firing"}]}`))
	recorder := httptest.NewRecorder()
	alertsHandler(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, recorder.Code)
	}
	if sent != 1 {
		t.Errorf("expected one message to be sent, got %d", sent)
	}
}

func TestAlertsHandlerBoundsRoomLabel(t *testing.T) {
	alertsTotal.Reset()
	alertsHandler := AlertsHandler(context.Background(),
		func(string, string) error { return nil },
		func(template.Alert, *template.Data) (string, error) { return "message", nil },
		CreateRoomExtractor("/alerts/"),
		CreateAlwaysAllowedAuthorizer(),
		config.Matrix{RoomMapping: map[string]string{"ops": "!ops:example.com"}}.RoomLabel,
		func(string) bool { return true })

	paths := []string{"/alerts/ops", "/alerts/!ops:example.com"}
	for i := range 100 {
		paths = append(paths, fmt.Sprintf("/alerts/unknown-%d", i))
	}
	for _, path := range paths {
		request := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{"alerts":[{"status":"firing"}]}`))
		alertsHandler(httptest.NewRecorder(), request)
	}

	if series := testutil.CollectAndCount(alertsTotal); series != 3 {
		t.Errorf("expected 3 series, got %d", series)
	}
	if count := testutil.ToFloat64(alertsTotal.WithLabelValues("other")); count != 100 {
		t.Errorf("expected 100 alerts for unknown rooms, got %v", count)
	}
}

const twoAlerts = `{"alerts":[
	{"status":"firing","labels":{"alertname":"first"}},
	{"status":"firing","labels":{"alertname":"second"}}]}`

type delivery struct {
	message string
	room    string
}

// alertsRequest posts body to path and returns the response with every delivery the handler
// attempted. A message is the alertname of its alert; templating fails for the names in
// brokenTemplates, sending fails for the messages in failingMessages.
func alertsRequest(matrix config.Matrix, path string, body string, brokenTemplates []string, failingMessages []string) (*httptest.ResponseRecorder, []delivery) {
	var deliveries []delivery
	alertsHandler := AlertsHandler(context.Background(),
		func(message string, room string) error {
			deliveries = append(deliveries, delivery{message: message, room: room})
			if slices.Contains(failingMessages, message) {
				return errors.New("homeserver unavailable")
			}
			return nil
		},
		func(alert template.Alert, _ *template.Data) (string, error) {
			name := alert.Labels["alertname"]
			if slices.Contains(brokenTemplates, name) {
				return "", errors.New("broken template")
			}
			return name, nil
		},
		CreateRoomExtractor("/alerts/"),
		CreateAlwaysAllowedAuthorizer(),
		matrix.RoomLabel,
		matrix.AcceptsRoom)

	recorder := httptest.NewRecorder()
	alertsHandler(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return recorder, deliveries
}

func assertResponse(t *testing.T, recorder *httptest.ResponseRecorder, status int, deliveries []delivery, expected ...delivery) {
	t.Helper()
	if recorder.Code != status {
		t.Errorf("expected status %d, got %d", status, recorder.Code)
	}
	if !slices.Equal(deliveries, expected) {
		t.Errorf("expected deliveries %v, got %v", expected, deliveries)
	}
}

func TestAlertsHandlerAnswersBadGatewayWhenASendFails(t *testing.T) {
	recorder, deliveries := alertsRequest(config.Matrix{}, "/alerts/room", twoAlerts, nil, []string{"first"})

	assertResponse(t, recorder, http.StatusBadGateway, deliveries, delivery{"first", "room"}, delivery{"second", "room"})
	if body := strings.TrimSpace(recorder.Body.String()); body != "1 of 2 alerts could not be delivered to Matrix" {
		t.Errorf("unexpected body %q", body)
	}
}

func TestAlertsHandlerAnswersBadGatewayWhenEverySendFails(t *testing.T) {
	recorder, deliveries := alertsRequest(config.Matrix{}, "/alerts/room", twoAlerts, nil, []string{"first", "second"})

	assertResponse(t, recorder, http.StatusBadGateway, deliveries, delivery{"first", "room"}, delivery{"second", "room"})
}

func TestAlertsHandlerSendsFallbackForTemplateError(t *testing.T) {
	recorder, deliveries := alertsRequest(config.Matrix{}, "/alerts/room", twoAlerts, []string{"first"}, nil)

	fallback := alertmanager.FallbackMessage(template.Alert{Status: "firing", Labels: template.KV{"alertname": "first"}})
	assertResponse(t, recorder, http.StatusOK, deliveries, delivery{fallback, "room"}, delivery{"second", "room"})
}

func TestAlertsHandlerAnswersBadGatewayWhenFallbackFails(t *testing.T) {
	alert := template.Alert{Status: "firing", Labels: template.KV{"alertname": "first"}}
	fallback := alertmanager.FallbackMessage(alert)

	recorder, deliveries := alertsRequest(config.Matrix{}, "/alerts/room",
		`{"alerts":[{"status":"firing","labels":{"alertname":"first"}}]}`, []string{"first"}, []string{fallback})

	assertResponse(t, recorder, http.StatusBadGateway, deliveries, delivery{fallback, "room"})
}

func TestAlertsHandlerRejectsMissingRoom(t *testing.T) {
	recorder, deliveries := alertsRequest(config.Matrix{}, "/alerts/", twoAlerts, nil, nil)

	assertResponse(t, recorder, http.StatusBadRequest, deliveries)
	if body := strings.TrimSpace(recorder.Body.String()); body != "no room in request path" {
		t.Errorf("unexpected body %q", body)
	}
}

func TestAlertsHandlerAcceptsMappedEmptyRoom(t *testing.T) {
	matrix := config.Matrix{RoomMapping: map[string]string{"": "!default:example.com"}}
	recorder, deliveries := alertsRequest(matrix, "/alerts/",
		`{"alerts":[{"status":"firing","labels":{"alertname":"first"}}]}`, nil, nil)

	assertResponse(t, recorder, http.StatusOK, deliveries, delivery{"first", ""})
}

func TestAlertsHandlerAcceptsRoomWithSlash(t *testing.T) {
	recorder, deliveries := alertsRequest(config.Matrix{}, "/alerts/team/ops",
		`{"alerts":[{"status":"firing","labels":{"alertname":"first"}}]}`, nil, nil)

	assertResponse(t, recorder, http.StatusOK, deliveries, delivery{"first", "team/ops"})
}
