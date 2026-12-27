/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package matrix

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/metio/matrix-alertmanager-receiver/internal/config"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/rs/zerolog"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/format"
	"maunium.net/go/mautrix/id"
)

var (
	joinRoomSuccessTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_join_room_success_total",
		Help: "The total number of successful join room operations",
	}, []string{"room"})
	joinRoomFailureTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_join_room_failure_total",
		Help: "The total number of failed join room operations",
	}, []string{"room"})
	sendSuccessTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_send_success_total",
		Help: "The total number of successful send operations",
	})
	sendFailureTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "matrix_alertmanager_receiver_send_failure_total",
		Help: "The total number of failed send operations",
	})
)

// SendingFunc sends an HTML message to a room and returns an error when the room could not
// be joined or the homeserver did not accept the message.
type SendingFunc func(htmlText string, roomID string) error

var joinedRoomIDs []string

func CreatingSendingFunc(ctx context.Context, configuration config.Matrix) SendingFunc {
	matrixClient := createMatrixClient(ctx, configuration)
	fetchJoinedRooms(ctx, matrixClient)
	return func(htmlText string, room string) error {
		mappedRoom := room
		if mapped, ok := configuration.RoomMapping[room]; ok {
			mappedRoom = mapped
		}
		if err := joinRoom(ctx, matrixClient, mappedRoom); err != nil {
			joinRoomFailureTotal.WithLabelValues(configuration.RoomLabel(mappedRoom)).Inc()
			slog.ErrorContext(ctx, fmt.Sprintf("Could not join room %s", room), slog.Any("error", err))
			return fmt.Errorf("could not join room %s: %w", room, err)
		}
		joinRoomSuccessTotal.WithLabelValues(configuration.RoomLabel(mappedRoom)).Inc()

		respSendEvent, err := matrixClient.SendMessageEvent(ctx, id.RoomID(mappedRoom), event.NewEventType("m.room.message"), format.HTMLToContent(htmlText))
		if err != nil {
			sendFailureTotal.Inc()
			slog.ErrorContext(ctx, "Could not send message to Matrix homeserver", slog.Any("error", err))
			return fmt.Errorf("could not send message to room %s: %w", room, err)
		}
		sendSuccessTotal.Inc()
		slog.DebugContext(ctx, fmt.Sprintf("Message %s sent to Matrix homeserver", respSendEvent.EventID))
		return nil
	}
}

func createMatrixClient(ctx context.Context, configuration config.Matrix) *mautrix.Client {
	var err error
	var matrixClient *mautrix.Client
	slog.DebugContext(ctx, "Creating Matrix client", slog.Any("configuration", configuration.LogValue()))
	if configuration.Proxy != "" {
		// this is similar to mautrix.NewClient but sets a proxy in the http.Client
		hsURL, err := mautrix.ParseAndNormalizeBaseURL(configuration.HomeServerURL)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to parse/normalize base URL", slog.Any("error", withoutURL(err)))
			os.Exit(1)
		}
		proxyUrl, err := url.Parse(configuration.Proxy)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to parse proxy URL", slog.Any("error", withoutURL(err)))
			os.Exit(1)
		}
		matrixClient = &mautrix.Client{
			AccessToken:   configuration.AccessToken,
			UserAgent:     mautrix.DefaultUserAgent,
			HomeserverURL: hsURL,
			UserID:        id.UserID(configuration.UserID),
			Client:        &http.Client{Timeout: 180 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxyUrl)}},
			Syncer:        mautrix.NewDefaultSyncer(),
			Log:           zerolog.Nop(),
			Store:         mautrix.NewMemorySyncStore(),
		}
	} else {
		if matrixClient, err = mautrix.NewClient(configuration.HomeServerURL, id.UserID(configuration.UserID), configuration.AccessToken); err != nil {
			slog.ErrorContext(ctx, "Failed to create matrix client", slog.Any("error", withoutURL(err)))
			os.Exit(1)
		}
	}

	slog.DebugContext(ctx, "Created Matrix client")
	return matrixClient
}

func fetchJoinedRooms(ctx context.Context, client *mautrix.Client) {
	joinedRooms, err := client.JoinedRooms(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Could not fetch Matrix rooms", slog.Any("error", err))
		os.Exit(1)
	}
	for _, roomID := range joinedRooms.JoinedRooms {
		joinedRoomIDs = append(joinedRoomIDs, roomID.String())
	}
}

func joinRoom(ctx context.Context, client *mautrix.Client, roomToJoin string) error {
	if !slices.Contains(joinedRoomIDs, roomToJoin) {
		slog.DebugContext(ctx, "Joining room", slog.String("room", roomToJoin))
		_, err := client.JoinRoomByID(ctx, id.RoomID(roomToJoin))
		if err != nil {
			return err
		}
		joinedRoomIDs = append(joinedRoomIDs, roomToJoin)
	}
	return nil
}

// withoutURL returns the reason a configured URL failed to parse without the URL itself, which
// may carry credentials. The reasons net/url gives quote at most a bad port, a host character or
// an invalid percent-escape; any error that is not a *url.Error is replaced as a whole.
func withoutURL(err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		return urlErr.Err
	}
	return errors.New("invalid URL")
}
