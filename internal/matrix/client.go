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
	"sync"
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

type SendingFunc func(htmlText string, roomID string)

// joinedRooms holds the rooms the client is known to be a member of. Concurrent requests
// read and change it, so every access holds mu; mu is never held across a call to the
// homeserver, because such a call may take up to the client timeout.
type joinedRooms struct {
	mu    sync.Mutex
	rooms map[id.RoomID]struct{}
}

func newJoinedRooms(rooms []id.RoomID) *joinedRooms {
	j := &joinedRooms{rooms: make(map[id.RoomID]struct{}, len(rooms))}
	for _, room := range rooms {
		j.rooms[room] = struct{}{}
	}
	return j
}

func (j *joinedRooms) contains(room id.RoomID) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	_, ok := j.rooms[room]
	return ok
}

func (j *joinedRooms) add(room id.RoomID) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.rooms[room] = struct{}{}
}

func (j *joinedRooms) remove(room id.RoomID) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.rooms, room)
}

func CreatingSendingFunc(ctx context.Context, configuration config.Matrix) SendingFunc {
	matrixClient := createMatrixClient(ctx, configuration)
	joined := fetchJoinedRooms(ctx, matrixClient)
	return func(htmlText string, room string) {
		mappedRoom := room
		if mapped, ok := configuration.RoomMapping[room]; ok {
			mappedRoom = mapped
		}
		roomID := id.RoomID(mappedRoom)
		label := configuration.RoomLabel(mappedRoom)
		content := format.HTMLToContent(htmlText)

		justJoined := false
		if !joined.contains(roomID) {
			if err := joinRoom(ctx, matrixClient, roomID); err != nil {
				joinRoomFailureTotal.WithLabelValues(label).Inc()
				slog.ErrorContext(ctx, fmt.Sprintf("Could not join room %s", room), slog.Any("error", err))
				return
			}
			joinRoomSuccessTotal.WithLabelValues(label).Inc()
			joined.add(roomID)
			justJoined = true
		}

		respSendEvent, err := sendMessage(ctx, matrixClient, roomID, content)
		// A refusal right after a fresh join has another cause than a stale joined set, so
		// only a room taken from the set is rejoined, and only once.
		if err != nil && !justJoined && errors.Is(err, mautrix.MForbidden) {
			joined.remove(roomID)
			slog.WarnContext(ctx, "Matrix homeserver refused the message, rejoining room", slog.String("room", room), slog.Any("error", err))
			if joinErr := joinRoom(ctx, matrixClient, roomID); joinErr != nil {
				joinRoomFailureTotal.WithLabelValues(label).Inc()
				sendFailureTotal.Inc()
				slog.ErrorContext(ctx, fmt.Sprintf("Could not join room %s", room), slog.Any("error", joinErr))
				slog.ErrorContext(ctx, "Could not send message to Matrix homeserver", slog.Any("error", err))
				return
			}
			joinRoomSuccessTotal.WithLabelValues(label).Inc()
			joined.add(roomID)
			respSendEvent, err = sendMessage(ctx, matrixClient, roomID, content)
		}
		if err != nil {
			sendFailureTotal.Inc()
			slog.ErrorContext(ctx, "Could not send message to Matrix homeserver", slog.Any("error", err))
			return
		}
		sendSuccessTotal.Inc()
		slog.DebugContext(ctx, fmt.Sprintf("Message %s sent to Matrix homeserver", respSendEvent.EventID))
	}
}

func sendMessage(ctx context.Context, client *mautrix.Client, roomID id.RoomID, content event.MessageEventContent) (*mautrix.RespSendEvent, error) {
	return client.SendMessageEvent(ctx, roomID, event.NewEventType("m.room.message"), content)
}

func createMatrixClient(ctx context.Context, configuration config.Matrix) *mautrix.Client {
	var err error
	var matrixClient *mautrix.Client
	slog.DebugContext(ctx, "Creating Matrix client", slog.Any("configuration", configuration.LogValue()))
	if configuration.Proxy != "" {
		// this is similar to mautrix.NewClient but sets a proxy in the http.Client
		hsURL, err := mautrix.ParseAndNormalizeBaseURL(configuration.HomeServerURL)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to parse/normalize base URL", slog.Any("error", err))
			os.Exit(1)
		}
		proxyUrl, err := url.Parse(configuration.Proxy)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to parse proxy URL", slog.Any("error", err))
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
			slog.ErrorContext(ctx, "Failed to create matrix client", slog.Any("error", err))
			os.Exit(1)
		}
	}

	slog.DebugContext(ctx, "Created Matrix client")
	return matrixClient
}

func fetchJoinedRooms(ctx context.Context, client *mautrix.Client) *joinedRooms {
	resp, err := client.JoinedRooms(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Could not fetch Matrix rooms", slog.Any("error", err))
		os.Exit(1)
	}
	return newJoinedRooms(resp.JoinedRooms)
}

func joinRoom(ctx context.Context, client *mautrix.Client, roomID id.RoomID) error {
	slog.DebugContext(ctx, "Joining room", slog.String("room", roomID.String()))
	_, err := client.JoinRoomByID(ctx, roomID)
	return err
}
