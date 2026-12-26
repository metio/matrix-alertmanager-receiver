/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package matrix

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/metio/matrix-alertmanager-receiver/internal/config"
	"github.com/stretchr/testify/assert"
)

// fakeHomeserver answers the joined-rooms, join and send endpoints of a homeserver and counts
// the send requests.
type fakeHomeserver struct {
	joined     string
	joinStatus int
	joinBody   string
	sendStatus int
	sendBody   string
	sends      int
}

func (f *fakeHomeserver) sendingFunc(t *testing.T) SendingFunc {
	t.Helper()
	joinedRoomIDs = nil
	t.Cleanup(func() { joinedRoomIDs = nil })

	respond := func(writer http.ResponseWriter, status int, body string) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = fmt.Fprint(writer, body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_matrix/client/v3/joined_rooms", func(writer http.ResponseWriter, _ *http.Request) {
		respond(writer, http.StatusOK, fmt.Sprintf(`{"joined_rooms":[%s]}`, f.joined))
	})
	mux.HandleFunc("POST /_matrix/client/v3/rooms/{room}/join", func(writer http.ResponseWriter, _ *http.Request) {
		respond(writer, f.joinStatus, f.joinBody)
	})
	mux.HandleFunc("PUT /_matrix/client/v3/rooms/{room}/send/m.room.message/{transaction}", func(writer http.ResponseWriter, _ *http.Request) {
		f.sends++
		respond(writer, f.sendStatus, f.sendBody)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return CreatingSendingFunc(context.Background(), config.Matrix{
		HomeServerURL: server.URL,
		UserID:        "@user:example.com",
		AccessToken:   "token",
	})
}

func TestSendingFuncReportsJoinFailure(t *testing.T) {
	homeserver := &fakeHomeserver{joinStatus: http.StatusForbidden, joinBody: `{"errcode":"M_FORBIDDEN","error":"not invited"}`}

	err := homeserver.sendingFunc(t)("message", "!ops:example.com")

	assert.ErrorContains(t, err, "could not join room !ops:example.com")
	assert.ErrorContains(t, err, "M_FORBIDDEN")
	assert.Zero(t, homeserver.sends)
}

func TestSendingFuncReportsSendFailure(t *testing.T) {
	homeserver := &fakeHomeserver{
		joined:     `"!ops:example.com"`,
		sendStatus: http.StatusInternalServerError,
		sendBody:   `{"errcode":"M_UNKNOWN","error":"broken"}`,
	}

	err := homeserver.sendingFunc(t)("message", "!ops:example.com")

	assert.ErrorContains(t, err, "could not send message to room !ops:example.com")
	assert.NotZero(t, homeserver.sends)
}

func TestSendingFuncReportsSuccess(t *testing.T) {
	homeserver := &fakeHomeserver{
		joined:     `"!ops:example.com"`,
		sendStatus: http.StatusOK,
		sendBody:   `{"event_id":"$x"}`,
	}

	assert.NoError(t, homeserver.sendingFunc(t)("message", "!ops:example.com"))
	assert.Equal(t, 1, homeserver.sends)
}
