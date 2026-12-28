//go:build !unit && !integration

package storetest_test

import (
	"testing"

	dispatch16 "github.com/evcorehq/ocpp16/dispatch"
	memstore16 "github.com/evcorehq/ocpp16/memstore"
	memstore201 "github.com/evcorehq/ocpp201/memstore"
	store201 "github.com/evcorehq/ocpp201/store"
	memstore21 "github.com/evcorehq/ocpp21/memstore"
	store21 "github.com/evcorehq/ocpp21/store"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppcore/storetest"
)

func TestSessions(t *testing.T) {
	t.Parallel()

	storetest.Sessions(t, func(*testing.T) ocppcore.SessionStore {
		return new(ocppcore.MemoryStore)
	})
}

func TestStations(t *testing.T) {
	t.Parallel()

	storetest.Stations(t, func(*testing.T) registry.Store {
		return new(registry.Memory)
	})
}

func TestStore16(t *testing.T) {
	t.Parallel()

	storetest.Store16(t, func(*testing.T) dispatch16.Store {
		return memstore16.New()
	})
}

func TestStore201(t *testing.T) {
	t.Parallel()

	storetest.Store201(t, func(*testing.T) store201.Store {
		return memstore201.New()
	})
}

func TestStore21(t *testing.T) {
	t.Parallel()

	storetest.Store21(t, func(*testing.T) store21.Store {
		return memstore21.New()
	})
}
