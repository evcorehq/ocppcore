//go:build !functional && !integration

package registry_test

import (
	"context"
	"errors"
	"testing"

	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppcore/storetest"
	"github.com/evcorehq/ocppsecurity"
)

const (
	memoryStation = "CS001"
	pageSize      = 2
	first         = 0
)

func TestMemory(t *testing.T) {
	t.Parallel()

	storetest.Stations(t, func(*testing.T) registry.Store {
		return new(registry.Memory)
	})
}

// A caller that changes a station it got changes nothing in the store.
func TestMemory_SharesNoList(t *testing.T) {
	t.Parallel()

	const kept, changed = "kept", "changed"

	var store registry.Memory

	spoil := func(station registry.Station) {
		station.KeyChanges[first].MessageID = changed
		station.ProfileChanges[first].MessageID = changed
		station.NetworkKeys[first].Slot = changed
	}
	noError := func(err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}
	}

	hash, err := ocppsecurity.HashBasicAuthPassword("a-password-of-the-test")
	noError(err)

	given := registry.New(memoryStation).
		ProposeKey(call(kept), "", hash).
		ProposeProfile(call(kept), "", ocppsecurity.ProfileBasic)
	given.NetworkKeys = []registry.NetworkKey{{Slot: kept, Key: hash}}

	noError(store.Create(t.Context(), given))
	spoil(given)

	one, err := store.Station(t.Context(), memoryStation)
	noError(err)
	spoil(one)

	page, err := store.Stations(t.Context(), "", pageSize)
	noError(err)
	spoil(page[first])

	var held registry.Station

	noError(store.Update(t.Context(), memoryStation,
		func(station registry.Station) registry.Station {
			held = station

			return station
		},
	))
	spoil(held)

	got, err := store.Station(t.Context(), memoryStation)
	noError(err)

	if got.KeyChanges[first].MessageID != kept ||
		got.ProfileChanges[first].MessageID != kept ||
		got.NetworkKeys[first].Slot != kept {
		t.Errorf("station = %+v, want %q", got, kept)
	}
}

// No method works after its context ended.
func TestMemory_CanceledContext(t *testing.T) {
	t.Parallel()

	var store registry.Memory

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, stationErr := store.Station(ctx, memoryStation)
	_, stationsErr := store.Stations(ctx, "", pageSize)

	for name, err := range map[string]error{
		"Station":  stationErr,
		"Stations": stationsErr,
		"Create":   store.Create(ctx, registry.New(memoryStation)),
		"Update": store.Update(ctx, memoryStation,
			func(station registry.Station) registry.Station {
				return station
			}),
		"Delete": store.Delete(ctx, memoryStation),
	} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v, want context.Canceled", name, err)
		}
	}
}

// call returns the CALL with the message ID.
func call(messageID string) registry.Call {
	return registry.Call{MessageID: messageID, Action: "SetVariables"}
}
