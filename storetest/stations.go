package storetest

import (
	"slices"
	"testing"

	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

const (
	create = "Create"
	update = "Update"
	read   = "Station"

	password = "0123456789ABCDEF"
)

// Stations checks a [registry.Store]. open returns an empty store.
func Stations(t *testing.T, open func(t *testing.T) registry.Store) {
	t.Helper()

	runAll(t, open, []check[registry.Store]{
		{name: "Create", run: checkCreate},
		{name: "ConcurrentCreate", run: checkConcurrentCreate},
		{name: "Update", run: checkUpdate},
		{name: "ConcurrentUpdate", run: checkConcurrentUpdate},
		{name: "Delete", run: checkDeleteStation},
		{name: "Pages", run: checkPages},
	})
}

func expectStation(
	t *testing.T,
	store registry.Store,
	want registry.Station,
) {
	t.Helper()

	got, err := store.Station(t.Context(), stationLower)
	expectOK(t, read, err)
	expectf(t, got.Equal(want), "Station = %+v, want %+v", got, want)
}

// keep changes nothing.
func keep(current registry.Station) registry.Station {
	return current
}

// Identities ignore case.
func checkCreate(t *testing.T, store registry.Store) {
	t.Helper()

	_, err := store.Station(t.Context(), station)
	expectError(t, read, err, registry.ErrUnknownStation)

	expectOK(t, create, store.Create(t.Context(), registry.New(station)))
	expectStation(t, store, registry.New(station))
	expectError(t, create,
		store.Create(t.Context(), registry.New(stationLower)),
		registry.ErrStationExists)
}

// Two processes cannot both create a station.
func checkConcurrentCreate(t *testing.T, store registry.Store) {
	t.Helper()

	expectOneWinner(t, race(func(int) error {
		return store.Create(t.Context(), registry.New(station))
	}), registry.ErrStationExists)
}

// Every field survives, with the open changes.
func checkUpdate(t *testing.T, store registry.Store) {
	t.Helper()

	expectError(t, update, store.Update(t.Context(), station, keep),
		registry.ErrUnknownStation)

	// slot is a network profile of the station.
	const slot = "1"

	hash, err := ocppsecurity.HashBasicAuthPassword(password)
	expectOK(t, "HashBasicAuthPassword", err)
	expectOK(t, create, store.Create(t.Context(), registry.New(station)))

	want := registry.New(station).
		SetKey(hash).
		SetProfile(ocppsecurity.ProfileBasic).
		SetCertificateSubject(ocppsecurity.StationSubject{
			SerialNumber: "SN-0001", OrganizationName: "Example CPO",
		}).
		ProposeKey(call("change-0"), slot, hash).
		ProposeKey(call("change-1"), "", hash).
		ProposeKey(call("change-2"), "", hash).
		ProposeKey(call("change-5"), slot, ocppsecurity.KeyHash{}).
		ProposeProfile(call("change-3"), slot, ocppsecurity.ProfileTLSBasic)
	want.Subprotocol = engine.OCPP21
	want.NetworkKeys = []registry.NetworkKey{{Slot: "2", Key: hash}}
	want.ActiveSlot = "2"
	want = want.ProposeKey(call("change-4"), "", hash)

	expectOK(t, update, store.Update(t.Context(), stationLower,
		func(registry.Station) registry.Station { return want }))
	expectStation(t, store, want)
}

// No Update of a station runs during another one, so no change is lost.
func checkConcurrentUpdate(t *testing.T, store registry.Store) {
	t.Helper()

	expectOK(t, create, store.Create(t.Context(), registry.New(station)))

	for _, err := range race(func(int) error {
		return store.Update(t.Context(), station,
			func(current registry.Station) registry.Station {
				// The subprotocol serves as a counter here.
				current.Subprotocol += "x"

				return current
			},
		)
	}) {
		expectOK(t, update, err)
	}

	got, err := store.Station(t.Context(), station)
	expectOK(t, read, err)
	expectf(t, len(got.Subprotocol) == workers,
		"%d of %d updates kept", len(got.Subprotocol), workers)
}

func checkDeleteStation(t *testing.T, store registry.Store) {
	t.Helper()

	expectError(t, remove, store.Delete(t.Context(), station),
		registry.ErrUnknownStation)
	expectOK(t, create, store.Create(t.Context(), registry.New(station)))
	expectOK(t, remove, store.Delete(t.Context(), stationLower))

	_, err := store.Station(t.Context(), station)
	expectError(t, read, err, registry.ErrUnknownStation)
}

// Pages follow the identities in lower case.
func checkPages(t *testing.T, store registry.Store) {
	t.Helper()

	want := []string{"a", "b", "C"}

	for _, name := range slices.Backward(want) {
		expectOK(t, create, store.Create(t.Context(), registry.New(name)))
	}

	var got []string

	for _, after := range []string{"", "B"} {
		page, err := store.Stations(t.Context(), after, len("ab"))
		expectOK(t, "Stations", err)

		for _, one := range page {
			got = append(got, one.Identity)
		}
	}

	expectf(t, slices.Equal(got, want), "stations = %q, want %q", got, want)
}

// call returns the CALL with the message ID. The store must keep its Action.
func call(messageID string) registry.Call {
	return registry.Call{MessageID: messageID, Action: "SetVariables"}
}
