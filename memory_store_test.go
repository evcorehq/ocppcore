//go:build !functional && !integration

package ocppcore_test

import (
	"reflect"
	"testing"

	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/storetest"
)

func TestMemoryStore(t *testing.T) {
	t.Parallel()

	storetest.Sessions(t, func(*testing.T) ocppcore.SessionStore {
		return new(ocppcore.MemoryStore)
	})
}

// The store and its callers share no list.
func TestMemoryStore_sharesNoList(t *testing.T) {
	t.Parallel()

	const changed = "changed"

	// newLists returns a Session with one entry in each list.
	newLists := func() ocppcore.Session {
		session := newSession()
		session.FromStation = make([]ocppcore.PendingCall, one)
		session.Outbox = make([]ocppcore.Outgoing, one)
		session.Sent = make([]ocppcore.Outgoing, one)

		return session
	}
	spoil := func(session ocppcore.Session) {
		session.FromStation[none].MessageId = changed
		session.Outbox[none].MessageId = changed
		session.Sent[none].MessageId = changed
	}

	var store ocppcore.MemoryStore

	given := newLists()
	saved, err := store.Save(t.Context(), given)
	wantNoError(t, err)
	spoil(given)

	loaded, err := store.Load(t.Context(), identity)
	wantNoError(t, err)
	spoil(loaded)

	got, err := store.Load(t.Context(), identity)
	wantNoError(t, err)

	want := newLists()
	want.Revision = saved.Revision

	if !reflect.DeepEqual(got, want) {
		t.Errorf("session = %+v, want %+v", got, want)
	}
}
