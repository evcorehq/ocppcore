package ocppcore_test

import (
	"strconv"
	"sync"
	"testing"

	"github.com/evcorehq/ocppcore"
)

const workers = 8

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

	if got != session {
		t.Errorf("Load = %+v, want %+v", got, session)
	}
}

// A newer connection replaces the session of an older one, and closing the
// older connection leaves the newer session alone.
func TestMemoryStoreNewestConnectionWins(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	older := newSession()
	newer := older
	newer.ConnectionId = connectionTwo

	wantNoError(t, store.Save(t.Context(), older))
	wantNoError(t, store.Save(t.Context(), newer))

	err := store.Delete(t.Context(), identity, connectionOne)
	wantError(t, err, ocppcore.ErrNoSession)

	got, err := store.Load(t.Context(), identity)
	wantNoError(t, err)

	if got != newer {
		t.Errorf("Load = %+v, want %+v", got, newer)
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

func TestMemoryStoreRemember(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	key := messageKey()
	wantNoError(t, store.Remember(t.Context(), key))

	err := store.Remember(t.Context(), key)
	wantError(t, err, ocppcore.ErrDuplicateMessageId)
}

// The message ID rule holds per sender and per connection (OCPP-J 1.6
// section 4.1.4).
func TestMemoryStoreRememberScope(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	key := messageKey()
	otherSender := key
	otherSender.Sender = ocppcore.CSMSToStation
	otherConnection := key
	otherConnection.ConnectionId = connectionTwo

	for _, k := range []ocppcore.MessageKey{key, otherSender, otherConnection} {
		wantNoError(t, store.Remember(t.Context(), k))
	}
}

// Delete forgets the message IDs of its connection, even when no session
// matches.
func TestMemoryStoreDeleteForgetsMessageIds(t *testing.T) {
	t.Parallel()

	var store ocppcore.MemoryStore

	key := messageKey()
	wantNoError(t, store.Remember(t.Context(), key))

	err := store.Delete(t.Context(), identity, connectionOne)
	wantError(t, err, ocppcore.ErrNoSession)
	wantNoError(t, store.Remember(t.Context(), key))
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

// useStore runs every method of the store once for one station.
func useStore(t *testing.T, store *ocppcore.MemoryStore, station string) {
	t.Helper()

	session := newSession()
	session.Identity = station
	key := messageKey()
	key.Identity = station

	for _, err := range []error{
		store.Save(t.Context(), session),
		store.Remember(t.Context(), key),
		store.Delete(t.Context(), station, connectionOne),
	} {
		if err != nil {
			t.Error(err)
		}
	}
}

func messageKey() ocppcore.MessageKey {
	return ocppcore.MessageKey{
		Identity:     identity,
		ConnectionId: connectionOne,
		Sender:       ocppcore.StationToCSMS,
		MessageId:    messageIdA,
	}
}
