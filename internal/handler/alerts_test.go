/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/alertmanager/template"
)

func TestAlertsHandlerRejectsOversizedBody(t *testing.T) {
	sent := 0
	alertsHandler := AlertsHandler(context.Background(),
		func(string, string) { sent++ },
		func(template.Alert, *template.Data) (string, error) { return "message", nil },
		CreateRoomExtractor("/alerts/"),
		CreateAlwaysAllowedAuthorizer())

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
		func(string, string) { sent++ },
		func(template.Alert, *template.Data) (string, error) { return "message", nil },
		CreateRoomExtractor("/alerts/"),
		CreateAlwaysAllowedAuthorizer())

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
