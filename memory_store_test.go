//go:build !functional && !integration

package ocppcore_test

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/evcorehq/ocppcore"
)

const (
	workers      = 8
	oneWinner    = 1
	loadMismatch = "Load = %+v, want %+v"
)

func TestMemoryStoreLoadEmpty(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	_, err := store.Load(t.Context(), identity)
	wantError(t, err, ocppcore.ErrNoSession)
}

func TestMemoryStoreSaveLoad(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	session := newSession()
	wantNoError(t, store.Save(t.Context(), session))

	got, err := store.Load(t.Context(), identity)
	wantNoError(t, err)

	if !reflect.DeepEqual(got, session) {
		t.Errorf(loadMismatch, got, session)
	}
}

// A newer connection replaces the session of an older one, and closing the
// older connection leaves the newer session alone.
func TestMemoryStoreNewestConnectionWins(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	older := newSession()
	newer := newerSession()

	wantNoError(t, store.Save(t.Context(), older))
	wantNoError(t, store.Save(t.Context(), newer))

	err := store.Delete(t.Context(), identity, connectionOne)
	wantError(t, err, ocppcore.ErrNoSession)

	got, err := store.Load(t.Context(), identity)
	wantNoError(t, err)

	if !reflect.DeepEqual(got, newer) {
		t.Errorf(loadMismatch, got, newer)
	}
}

func TestMemoryStoreDelete(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	wantNoError(t, store.Save(t.Context(), newSession()))
	wantNoError(t, store.Delete(t.Context(), identity, connectionOne))

	_, err := store.Load(t.Context(), identity)
	wantError(t, err, ocppcore.ErrNoSession)

	err = store.Delete(t.Context(), identity, connectionOne)
	wantError(t, err, ocppcore.ErrNoSession)
}

func TestMemoryStoreSaveRecordsKey(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	key := messageKey()
	wantNotSeen(t, &store, key)
	wantNoError(t, store.Save(t.Context(), newSession(), key))
	wantSeen(t, &store, key)
}

// A repeated CALL stores nothing: the session stays as the first delivery
// left it.
func TestMemoryStoreSaveDuplicate(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	first := newSession()
	key := messageKey()
	wantNoError(t, store.Save(t.Context(), first, key))

	second := first
	second.Subprotocol = "ocpp2.0.1"

	err := store.Save(t.Context(), second, key)
	wantError(t, err, ocppcore.ErrDuplicateMessageId)

	got, err := store.Load(t.Context(), identity)
	wantNoError(t, err)

	if !reflect.DeepEqual(got, first) {
		t.Errorf(loadMismatch, got, first)
	}
}

// The message ID rule holds per sender and per connection (OCPP-J 1.6
// section 4.1.4).
func TestMemoryStoreKeyScope(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	key := messageKey()
	otherSender := key
	otherSender.Sender = ocppcore.CSMSToStation
	otherConnection := key
	otherConnection.ConnectionId = connectionTwo

	for _, taken := range []ocppcore.MessageKey{
		key, otherSender, otherConnection,
	} {
		wantNoError(t, store.Save(t.Context(), newSession(), taken))
	}
}

// Delete forgets the message IDs of its connection, even when no session
// matches.
func TestMemoryStoreDeleteForgetsMessageIds(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	older := newSession()
	newer := newerSession()
	key := messageKey()

	wantNoError(t, store.Save(t.Context(), older, key))
	wantNoError(t, store.Save(t.Context(), newer))

	err := store.Delete(t.Context(), identity, connectionOne)
	wantError(t, err, ocppcore.ErrNoSession)
	wantNotSeen(t, &store, key)
}

func TestMemoryStoreConcurrent(t *testing.T) {
	t.Parallel()

	var (
		store ocppcore.MemoryStore
		group sync.WaitGroup
	)

	for worker := range workers {
		group.Go(func() {
			useStore(t, &store, identity+"-"+strconv.Itoa(worker))
		})
	}

	group.Wait()
}

// A message delivered twice is applied once (OCPP-J 1.6 section 4.1.4):
// when workers save the same message key at once, exactly one Save wins and
// every other one returns ErrDuplicateMessageId.
func TestMemoryStoreConcurrentDuplicate(t *testing.T) {
	t.Parallel()

	var (
		store ocppcore.MemoryStore
		group sync.WaitGroup
	)

	key := messageKey()
	errs := make(chan error, workers)

	for worker := range workers {
		group.Go(func() {
			session := newSession()
			session.Subprotocol = subprotocol + "-" + strconv.Itoa(worker)

			errs <- store.Save(t.Context(), session, key)
		})
	}

	group.Wait()
	close(errs)

	if wins := countWins(t, errs); wins != oneWinner {
		t.Errorf("%d Save calls won, want %d", wins, oneWinner)
	}

	wantSeen(t, &store, key)
}

// countWins returns how many errors are nil, and fails the test for an
// error other than ErrDuplicateMessageId.
func countWins(t *testing.T, errs <-chan error) int {
	t.Helper()

	var wins int

	for err := range errs {
		if err == nil {
			wins++

			continue
		}

		if !errors.Is(err, ocppcore.ErrDuplicateMessageId) {
			t.Errorf("Save = %v, want nil or ErrDuplicateMessageId", err)
		}
	}

	return wins
}

// useStore runs every method of the store once for one station.
func useStore(t *testing.T, store *ocppcore.MemoryStore, station string) {
	t.Helper()

	session := newSession()
	session.Identity = station
	key := messageKey()
	key.Identity = station

	saveErr := store.Save(t.Context(), session, key)
	_, seenErr := store.Seen(t.Context(), key)
	_, loadErr := store.Load(t.Context(), station)
	deleteErr := store.Delete(t.Context(), station, connectionOne)

	for _, err := range []error{saveErr, seenErr, loadErr, deleteErr} {
		if err != nil {
			t.Error(err)
		}
	}
}

func wantSeen(
	t *testing.T,
	store *ocppcore.MemoryStore,
	key ocppcore.MessageKey,
) {
	t.Helper()

	if !seen(t, store, key) {
		t.Error("Seen = false, want true")
	}
}

func wantNotSeen(
	t *testing.T,
	store *ocppcore.MemoryStore,
	key ocppcore.MessageKey,
) {
	t.Helper()

	if seen(t, store, key) {
		t.Error("Seen = true, want false")
	}
}

func seen(
	t *testing.T,
	store *ocppcore.MemoryStore,
	key ocppcore.MessageKey,
) bool {
	t.Helper()

	got, err := store.Seen(t.Context(), key)
	wantNoError(t, err)

	return got
}

func messageKey() ocppcore.MessageKey {
	return ocppcore.MessageKey{
		Identity:     identity,
		ConnectionId: connectionOne,
		Sender:       ocppcore.StationToCSMS,
		MessageId:    messageIdA,
	}
}

// The newest connection is the latest Connect in message order, never the
// later time: a reconnect on a gateway node whose clock runs behind still
// wins (engine ADR 0030 section 4).
func TestMemoryStoreNewestByOrderNotTime(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	wantNoError(t, store.Save(t.Context(), newerSession()))

	reconnect := newSession()
	reconnect.ConnectionId = connectionThree
	wantNoError(t, store.Save(t.Context(), reconnect))

	got, err := store.Load(t.Context(), identity)
	wantNoError(t, err)

	if !reflect.DeepEqual(got, reconnect) {
		t.Errorf(loadMismatch, got, reconnect)
	}
}

// Station identities are compared without regard to case (engine ADR
// 0027).
func TestMemoryStoreIdentityCase(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	key := messageKey()
	wantNoError(t, store.Save(t.Context(), newSession(), key))

	lower := strings.ToLower(identity)

	got, err := store.Load(t.Context(), lower)
	wantNoError(t, err)

	if !reflect.DeepEqual(got, newSession()) {
		t.Errorf(loadMismatch, got, newSession())
	}

	other := key
	other.Identity = lower

	seen, err := store.Seen(t.Context(), other)
	wantNoError(t, err)

	if !seen {
		t.Errorf("Seen(%+v) = false, want true", other)
	}

	wantNoError(t, store.Delete(t.Context(), lower, connectionOne))
	wantNotSeen(t, &store, key)
}
