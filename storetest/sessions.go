package storetest

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
)

const (
	connectionOne = "conn-1"
	connectionTwo = "conn-2"
	messageID     = "19223201"

	// unsaved is the Revision of a session that no store has.
	unsaved = 0

	save   = "Save"
	load   = "Load"
	remove = "Delete"
)

// Sessions checks an [ocppcore.SessionStore]. open returns an empty store.
func Sessions(
	t *testing.T,
	open func(t *testing.T) ocppcore.SessionStore,
) {
	t.Helper()

	runAll(t, open, []check[ocppcore.SessionStore]{
		{name: "SaveLoad", run: checkSaveLoad},
		{name: "Conflict", run: checkConflict},
		{name: "ConcurrentSave", run: checkConcurrentSave},
		{name: "MessageOnce", run: checkMessageOnce},
		{name: "ConcurrentMessage", run: checkConcurrentMessage},
		{name: "MessageScope", run: checkMessageScope},
		{name: "Delete", run: checkDeleteSession},
	})
}

// fullSession returns a session with something in every field. Two sessions
// with one start are equal and share no list.
func fullSession(start time.Time) ocppcore.Session {
	pending := func(id, action string) ocppcore.PendingCall {
		return ocppcore.PendingCall{
			MessageId: id, Action: action, Caller: "caller-" + id,
			SentAt: start, Deadline: start.Add(time.Minute),
		}
	}

	return ocppcore.Session{
		Identity:     station,
		ConnectionId: connectionOne,
		Subprotocol:  engine.OCPP21,
		ConnectedAt:  start,
		Timeout:      time.Minute,
		ToStation:    pending("csms-1", "Reset"),
		FromStation: []ocppcore.PendingCall{
			// A message ID may hold any character.
			pending("a\u0000b", "Heartbeat"), pending("é", "Authorize"),
		},
		Outbox: []ocppcore.Outgoing{
			{
				Call: false, MessageId: messageID, Action: "",
				Frame:  `[3,"19223201",{"note":"<é>\u0000"}]`,
				Caller: "", Deadline: time.Time{},
			},
			{
				Call: true, MessageId: "csms-2", Action: "ClearCache",
				Frame:  `[2,"csms-2","ClearCache",{}]`,
				Caller: "instance-1/3", Deadline: start.Add(time.Minute),
			},
		},
		Sent: []ocppcore.Outgoing{{
			Call: false, MessageId: "station-1", Action: "",
			Frame: `[3,"station-1",{}]`, Caller: "", Deadline: time.Time{},
		}},
		Revision: unsaved,
	}
}

// emptySession returns the session of a new connection, to save after
// revision.
func emptySession(connectionID string, revision int64) ocppcore.Session {
	return ocppcore.Session{
		Identity:     stationLower,
		ConnectionId: connectionID,
		Subprotocol:  engine.OCPP16,
		ConnectedAt:  now(),
		Timeout:      ocppcore.ResponseTimeout,
		ToStation:    ocppcore.PendingCall{},
		FromStation:  nil,
		Outbox:       nil,
		Sent:         nil,
		Revision:     revision,
	}
}

func messageKey(connectionID string) ocppcore.MessageKey {
	return ocppcore.MessageKey{
		Identity: station, ConnectionId: connectionID,
		Sender: ocppcore.StationToCSMS, MessageId: messageID,
	}
}

func expectSession(
	t *testing.T,
	store ocppcore.SessionStore,
	want ocppcore.Session,
) {
	t.Helper()

	got, err := store.Load(t.Context(), station)
	expectOK(t, load, err)

	got, want = normal(got), normal(want)
	expectf(t, reflect.DeepEqual(got, want), "Load = %+v, want %+v", got, want)
}

// normal returns session with its times in UTC and nil for an empty list: a
// store may give back another time zone, and an empty list that is not nil.
func normal(session ocppcore.Session) ocppcore.Session {
	session.ToStation = callInUTC(session.ToStation)
	for index, call := range session.FromStation {
		session.FromStation[index] = callInUTC(call)
	}

	for index, out := range session.Outbox {
		session.Outbox[index].Deadline = out.Deadline.UTC()
	}

	session.ConnectedAt = session.ConnectedAt.UTC()

	session.FromStation = nilWhenEmpty(session.FromStation)
	session.Outbox = nilWhenEmpty(session.Outbox)
	session.Sent = nilWhenEmpty(session.Sent)

	return session
}

// nilWhenEmpty returns nil for an empty list, and another list as it is.
func nilWhenEmpty[E any](list []E) []E {
	return append([]E(nil), list...)
}

func callInUTC(call ocppcore.PendingCall) ocppcore.PendingCall {
	call.SentAt = call.SentAt.UTC()
	call.Deadline = call.Deadline.UTC()

	return call
}

func expectSeen(
	t *testing.T,
	store ocppcore.SessionStore,
	key ocppcore.MessageKey,
	want bool,
) {
	t.Helper()

	got, err := store.Seen(t.Context(), key)
	expectOK(t, "Seen", err)
	expectf(t, got == want, "Seen(%+v) = %t, want %t", key, got, want)
}

// Every field survives, and identities ignore case.
func checkSaveLoad(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	_, err := store.Load(t.Context(), station)
	expectError(t, load, err, ocppcore.ErrNoSession)

	start := now()
	first, err := store.Save(t.Context(), fullSession(start))
	expectOK(t, save, err)
	expectf(t, first.Revision != unsaved, "Revision = 0 after Save")

	// The session that went in, not the one that Save gave back.
	want := fullSession(start)
	want.Revision = first.Revision
	got := normal(first)
	want = normal(want)
	expectf(t, reflect.DeepEqual(got, want), "Save = %+v, want %+v", got, want)
	expectSession(t, store, want)

	// A new connection replaces the session.
	second, err := store.Save(
		t.Context(), emptySession(connectionTwo, first.Revision),
	)
	expectOK(t, save, err)
	expectf(t, second.Revision != first.Revision,
		"Revision = %d after two saves", second.Revision)
	expectSession(t, store, second)
}

// A Session that changed since it was loaded is not saved.
func checkConflict(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	first, err := store.Save(t.Context(), emptySession(connectionOne, unsaved))
	expectOK(t, save, err)

	second, err := store.Save(t.Context(), first)
	expectOK(t, save, err)

	key := messageKey(connectionOne)

	for _, stale := range []ocppcore.Session{
		first, emptySession(connectionTwo, unsaved),
	} {
		_, err = store.Save(t.Context(), stale, key)
		expectError(t, save, err, ocppcore.ErrConflict)
	}

	expectSession(t, store, second)
	expectSeen(t, store, key, false)
}

func checkConcurrentSave(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	first, err := store.Save(t.Context(), emptySession(connectionOne, unsaved))
	expectOK(t, save, err)

	expectOneWinner(t, race(func(int) error {
		_, err := store.Save(t.Context(), first)

		return err //nolint:wrapcheck // the check compares it.
	}), ocppcore.ErrConflict)
}

// Save stores the session and the message IDs together or not at all.
func checkMessageOnce(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	key := messageKey(connectionOne)
	expectSeen(t, store, key, false)

	first, err := store.Save(
		t.Context(), emptySession(connectionOne, unsaved), key,
	)
	expectOK(t, save, err)
	expectSeen(t, store, key, true)

	fresh := key
	fresh.MessageId = "19223202"

	changed := first
	changed.Subprotocol = engine.OCPP21

	_, err = store.Save(t.Context(), changed, fresh, key)
	expectError(t, save, err, ocppcore.ErrDuplicateMessageId)

	_, err = store.Save(t.Context(), changed, key)
	expectError(t, save, err, ocppcore.ErrDuplicateMessageId)
	expectSession(t, store, first)
	expectSeen(t, store, fresh, false)
}

// A CALL that two processes handle at once is applied once. The store may tell
// the others that the message ID is used, or that the session changed.
func checkConcurrentMessage(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	first, err := store.Save(t.Context(), emptySession(connectionOne, unsaved))
	expectOK(t, save, err)

	var wins int

	for _, err := range race(func(int) error {
		_, err := store.Save(t.Context(), first, messageKey(connectionOne))

		return err //nolint:wrapcheck // the check counts it.
	}) {
		if err == nil {
			wins++
		} else if !errors.Is(err, ocppcore.ErrConflict) {
			expectError(t, save, err, ocppcore.ErrDuplicateMessageId)
		}
	}

	expectf(t, wins == oneWinner, "%d workers won, want 1", wins)
	expectSeen(t, store, messageKey(connectionOne), true)
}

// A store remembers a message ID per sender and per connection. See
// [ocppcore.MessageKey].
func checkMessageScope(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	key := messageKey(connectionOne)
	otherSender := key
	otherSender.Sender = ocppcore.CSMSToStation
	otherIdentity := key
	otherIdentity.Identity = otherStation

	_, err := store.Save(t.Context(), emptySession(connectionOne, unsaved), key)
	expectOK(t, save, err)

	lower := key
	lower.Identity = stationLower
	expectSeen(t, store, lower, true)

	for _, other := range []ocppcore.MessageKey{
		otherSender, otherIdentity, messageKey(connectionTwo),
	} {
		expectSeen(t, store, other, false)
	}
}

// Closing an old connection forgets its message IDs, and keeps the session of
// the newer one.
func checkDeleteSession(t *testing.T, store ocppcore.SessionStore) {
	t.Helper()

	older, newer := messageKey(connectionOne), messageKey(connectionTwo)

	first, err := store.Save(
		t.Context(), emptySession(connectionOne, unsaved), older,
	)
	expectOK(t, save, err)

	second, err := store.Save(
		t.Context(), emptySession(connectionTwo, first.Revision), newer,
	)
	expectOK(t, save, err)

	// Another station can have a connection with the same ID.
	other := emptySession(connectionTwo, unsaved)
	other.Identity = otherStation
	otherKey := newer
	otherKey.Identity = otherStation

	_, err = store.Save(t.Context(), other, otherKey)
	expectOK(t, save, err)

	err = store.Delete(t.Context(), station, connectionOne)
	expectError(t, remove, err, ocppcore.ErrNoSession)
	expectSeen(t, store, older, false)
	expectSeen(t, store, newer, true)
	expectSession(t, store, second)

	expectOK(t, remove, store.Delete(t.Context(), station, connectionTwo))
	expectSeen(t, store, newer, false)
	expectSeen(t, store, otherKey, true)

	_, err = store.Load(t.Context(), station)
	expectError(t, load, err, ocppcore.ErrNoSession)

	checkNewLife(t, store, first, second)
}

// checkNewLife saves a session after a Delete. It starts again from Revision
// 0, and no copy of an older session replaces it.
func checkNewLife(
	t *testing.T,
	store ocppcore.SessionStore,
	older ...ocppcore.Session,
) {
	t.Helper()

	// As many saves as before the Delete.
	current := emptySession(connectionOne, unsaved)

	for range older {
		saved, err := store.Save(t.Context(), current)
		expectOK(t, save, err)

		current = saved

		for _, stale := range older {
			_, err = store.Save(t.Context(), stale)
			expectError(t, save, err, ocppcore.ErrConflict)
		}
	}

	expectSession(t, store, current)
}
