/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/metio/matrix-alertmanager-receiver/internal/alertmanager"
	"github.com/metio/matrix-alertmanager-receiver/internal/matrix"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	httpRequestsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_http_requests_total",
		Help: "The total number of HTTP requests received at the /alerts endpoint",
	})
	unauthorizedRequestsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_unauthorized_http_requests_total",
		Help: "The total number of HTTP requests without valid credentials",
	})
	unsupportedMethodTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_unsupported_http_method_total",
		Help: "The total number of HTTP requests using unsupported HTTP methods received at the /alerts endpoint",
	}, []string{"method"})
	invalidPayloadTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_invalid_payload_total",
		Help: "The total number of HTTP requests that contain invalid payload data at the /alerts endpoint",
	})
	alertsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_alerts_total",
		Help: "The total number of alerts processed",
	}, []string{"room"})
)

// MaxAlertsBodyBytes bounds the alerts request body. Alertmanager batches stay far below it,
// and a larger body is rejected before it is decoded into memory.
const MaxAlertsBodyBytes = 10 << 20

func AlertsHandler(ctx context.Context, sendingFunc matrix.SendingFunc, templatingFunc alertmanager.TemplatingFunc, roomExtractorFunc RoomExtractorFunc, authorizerFunc AuthorizerFunc, roomLabelFunc func(room string) string, roomAcceptedFunc func(room string) bool) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		httpRequestsTotal.Inc()

		if !authorizerFunc(request) {
			unauthorizedRequestsTotal.Inc()
			slog.ErrorContext(ctx, "Not authorized to perform request")
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}

		if request.Method != http.MethodPost {
			unsupportedMethodTotal.WithLabelValues(request.Method).Inc()
			slog.ErrorContext(ctx, "Unsupported HTTP method used", slog.String("method", request.Method))
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		room := roomExtractorFunc(request)
		slog.DebugContext(ctx, "Extracted roomID", slog.String("room", room))
		if !roomAcceptedFunc(room) {
			slog.ErrorContext(ctx, "No room in request path", slog.String("path", request.URL.Path))
			http.Error(writer, "no room in request path", http.StatusBadRequest)
			return
		}

		data, err := alertmanager.DecodePayload(http.MaxBytesReader(writer, request.Body, MaxAlertsBodyBytes))
		if maxBytesError := (*http.MaxBytesError)(nil); errors.As(err, &maxBytesError) {
			invalidPayloadTotal.Inc()
			slog.ErrorContext(ctx, "Request body too large", slog.Int64("limit", maxBytesError.Limit))
			writer.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			invalidPayloadTotal.Inc()
			slog.ErrorContext(ctx, "Received invalid data", slog.Any("error", err))
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		slog.DebugContext(ctx, "Received valid data", slog.String("remote-address", request.RemoteAddr))

		failed := 0
		for _, alert := range data.Alerts {
			alertsTotal.WithLabelValues(roomLabelFunc(room)).Inc()
			message, templateError := templatingFunc(alert, data)
			if templateError != nil {
				slog.WarnContext(ctx, "Sending fallback message for alert the template could not render", slog.Any("error", templateError))
				message = alertmanager.FallbackMessage(alert)
			}
			slog.DebugContext(ctx, "Created message", slog.String("html", message))
			if err := sendingFunc(message, room); err != nil {
				failed++
			}
		}

		// Alertmanager retries only 5xx answers, and always with the whole group.
		if failed > 0 {
			slog.ErrorContext(ctx, "Could not deliver all alerts to Matrix",
				slog.Int("failed", failed),
				slog.Int("alerts", len(data.Alerts)),
				slog.String("room", roomLabelFunc(room)))
			http.Error(writer, fmt.Sprintf("%d of %d alerts could not be delivered to Matrix", failed, len(data.Alerts)), http.StatusBadGateway)
			return
		}
		writer.WriteHeader(http.StatusOK)
	}
}
