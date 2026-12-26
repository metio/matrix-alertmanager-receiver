/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package handler

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
