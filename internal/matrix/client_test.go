/*
 * SPDX-FileCopyrightText: The matrix-alertmanager-receiver Authors
 * SPDX-License-Identifier: GPL-3.0-or-later
 */

package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/metio/matrix-alertmanager-receiver/internal/config"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHomeserver answers the three client-server endpoints the sending func uses and counts
// joins and sends per room.
type fakeHomeserver struct {
	mu     sync.Mutex
	joined []string
	// forbiddenUntilJoin refuses sends to a room until a join for it arrives.
	forbiddenUntilJoin bool
	// alwaysForbidden refuses every send.
	alwaysForbidden bool
	// refuseJoin answers every join with 403.
	refuseJoin bool
	// beforeJoin, when set, runs before a join is answered.
	beforeJoin func()

	joins     map[string]int
	sends     map[string]int
	hasJoined map[string]bool
}

func newFakeHomeserver(t *testing.T, f *fakeHomeserver) *httptest.Server {
	t.Helper()
	f.joins = map[string]int{}
	f.sends = map[string]int{}
	f.hasJoined = map[string]bool{}
	forbidden := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errcode":"M_FORBIDDEN","error":"forbidden"}`))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_matrix/client/v3/joined_rooms", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string][]string{"joined_rooms": append([]string{}, f.joined...)})
	})
	mux.HandleFunc("POST /_matrix/client/v3/rooms/{room}/join", func(w http.ResponseWriter, r *http.Request) {
		room := r.PathValue("room")
		f.mu.Lock()
		f.joins[room]++
		before := f.beforeJoin
		f.mu.Unlock()
		if before != nil {
			before()
		}
		if f.refuseJoin {
			forbidden(w)
			return
		}
		f.mu.Lock()
		f.hasJoined[room] = true
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"room_id": room})
	})
	mux.HandleFunc("PUT /_matrix/client/v3/rooms/{room}/send/{type}/{txn}", func(w http.ResponseWriter, r *http.Request) {
		room := r.PathValue("room")
		f.mu.Lock()
		f.sends[room]++
		refuse := f.alwaysForbidden || (f.forbiddenUntilJoin && !f.hasJoined[room])
		f.mu.Unlock()
		if refuse {
			forbidden(w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event_id":"$x"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeHomeserver) counts(room string) (joins, sends int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.joins[room], f.sends[room]
}

func newSendingFunc(srv *httptest.Server) SendingFunc {
	return CreatingSendingFunc(context.Background(), config.Matrix{
		HomeServerURL: srv.URL,
		UserID:        "@bot:example.com",
		AccessToken:   "token",
	})
}

type counterSnapshot struct {
	joinSuccess, joinFailure, sendSuccess, sendFailure float64
}

func snapshot() counterSnapshot {
	return counterSnapshot{
		joinSuccess: testutil.ToFloat64(joinRoomSuccessTotal.WithLabelValues(config.OtherRoomLabel)),
		joinFailure: testutil.ToFloat64(joinRoomFailureTotal.WithLabelValues(config.OtherRoomLabel)),
		sendSuccess: testutil.ToFloat64(sendSuccessTotal),
		sendFailure: testutil.ToFloat64(sendFailureTotal),
	}
}

func (s counterSnapshot) delta(before counterSnapshot) counterSnapshot {
	return counterSnapshot{
		joinSuccess: s.joinSuccess - before.joinSuccess,
		joinFailure: s.joinFailure - before.joinFailure,
		sendSuccess: s.sendSuccess - before.sendSuccess,
		sendFailure: s.sendFailure - before.sendFailure,
	}
}

const roomA = "!a:example.com"

func TestSendingFuncRejoinsRoomAfterForbidden(t *testing.T) {
	f := &fakeHomeserver{joined: []string{roomA}, forbiddenUntilJoin: true}
	send := newSendingFunc(newFakeHomeserver(t, f))

	before := snapshot()
	send("<p>alert</p>", roomA)
	joins, sends := f.counts(roomA)
	assert.Equal(t, 1, joins)
	assert.Equal(t, 2, sends)
	assert.Equal(t, counterSnapshot{joinSuccess: 1, sendSuccess: 1}, snapshot().delta(before))

	send("<p>alert</p>", roomA)
	joins, sends = f.counts(roomA)
	assert.Equal(t, 1, joins)
	assert.Equal(t, 3, sends)
}

func TestSendingFuncCountsFailedRejoin(t *testing.T) {
	f := &fakeHomeserver{joined: []string{roomA}, alwaysForbidden: true, refuseJoin: true}
	send := newSendingFunc(newFakeHomeserver(t, f))

	before := snapshot()
	send("<p>alert</p>", roomA)
	joins, sends := f.counts(roomA)
	assert.Equal(t, 1, joins)
	assert.Equal(t, 1, sends)
	assert.Equal(t, counterSnapshot{joinFailure: 1, sendFailure: 1}, snapshot().delta(before))

	before = snapshot()
	send("<p>alert</p>", roomA)
	joins, sends = f.counts(roomA)
	assert.Equal(t, 2, joins)
	assert.Equal(t, 1, sends)
	assert.Equal(t, counterSnapshot{joinFailure: 1}, snapshot().delta(before))
}

func TestSendingFuncDoesNotRetryAfterFreshJoin(t *testing.T) {
	f := &fakeHomeserver{alwaysForbidden: true}
	send := newSendingFunc(newFakeHomeserver(t, f))

	before := snapshot()
	send("<p>alert</p>", roomA)
	joins, sends := f.counts(roomA)
	assert.Equal(t, 1, joins)
	assert.Equal(t, 1, sends)
	assert.Equal(t, counterSnapshot{joinSuccess: 1, sendFailure: 1}, snapshot().delta(before))
}

func TestSendingFuncDoesNotCountCacheHitAsJoin(t *testing.T) {
	f := &fakeHomeserver{joined: []string{roomA}}
	send := newSendingFunc(newFakeHomeserver(t, f))

	before := snapshot()
	send("<p>alert</p>", roomA)
	send("<p>alert</p>", roomA)
	joins, sends := f.counts(roomA)
	assert.Equal(t, 0, joins)
	assert.Equal(t, 2, sends)
	assert.Equal(t, counterSnapshot{sendSuccess: 2}, snapshot().delta(before))
}

func TestSendingFuncIsSafeForConcurrentUse(t *testing.T) {
	const n = 20
	var (
		arrivedMu sync.Mutex
		arrived   int
		release   = make(chan struct{})
	)
	f := &fakeHomeserver{}
	// Every join waits until all n have arrived, so the reads and writes of the joined set
	// overlap. The timer keeps a regression that serialises joins from hanging the test.
	f.beforeJoin = func() {
		arrivedMu.Lock()
		arrived++
		if arrived == n {
			close(release)
		}
		arrivedMu.Unlock()
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}
	send := newSendingFunc(newFakeHomeserver(t, f))

	rooms := make([]string, n)
	for i := range rooms {
		rooms[i] = fmt.Sprintf("!r%d:example.com", i)
	}
	var wg sync.WaitGroup
	for _, room := range rooms {
		wg.Go(func() { send("<p>alert</p>", room) })
	}
	wg.Wait()
	for _, room := range rooms {
		joins, sends := f.counts(room)
		require.Equal(t, 1, joins, room)
		require.Equal(t, 1, sends, room)
	}

	f.mu.Lock()
	f.beforeJoin = nil
	f.mu.Unlock()
	for _, room := range rooms {
		send("<p>alert</p>", room)
		joins, sends := f.counts(room)
		assert.Equal(t, 1, joins, room)
		assert.Equal(t, 2, sends, room)
	}
}
