//go:build !functional && !integration

package registry

import (
	"strconv"
	"testing"

	"github.com/evcorehq/ocppsecurity"
)

// Slots of the network profiles.
const (
	firstSlot  = "1"
	secondSlot = "2"
	oneChange  = 1
	nextText   = "34343434343434343434343434343434"
)

// twoSlots returns a station with a password of its own and one for each of
// two network profiles. It connected with the one of the second slot.
func twoSlots(t *testing.T, own, one, two password) Station {
	t.Helper()

	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(firstChange, firstSlot, one.hash).
		ProposeKey(secondChange, secondSlot, two.hash)

	return admit(t, admit(t, station, plain(one.header)), plain(two.header))
}

// The station uses the password of the network profile that it connects with,
// and it can go back to another network profile (OCPP 2.1, B09.FR.18).
func TestStation_NetworkKeys(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	station := twoSlots(t, own, one, two)

	if len(station.KeyChanges) != none || station.ActiveSlot != secondSlot {
		t.Errorf("station = %+v, want no open change and slot 2", station)
	}

	for _, key := range []password{one, own, two, own} {
		station = admit(t, station, plain(key.header))
	}

	if station.ActiveSlot != "" {
		t.Errorf("active slot = %q, want none", station.ActiveSlot)
	}
}

// A new password of a network profile replaces the one of that profile only.
func TestStation_ReplaceNetworkKey(t *testing.T) {
	t.Parallel()

	const thirdChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	next := newPassword(t, nextText)
	station := twoSlots(t, own, one, two).
		ProposeKey(thirdChange, firstSlot, next.hash)

	// The station has not used the new password yet.
	admit(t, station, plain(one.header))

	station = admit(t, station, plain(next.header))
	refuse(t, station, plain(one.header))
	admit(t, station, plain(two.header))
	admit(t, station, plain(own.header))
}

// Accepted says that the station stored the password of a network profile, not
// that it uses it (B09.FR.18).
func TestStation_AcceptNetworkKey(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	open := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(firstChange, firstSlot, one.hash)
	station := open.Accept(firstChange)

	if !station.Equal(open) {
		t.Errorf("station = %+v, want %+v", station, open)
	}
}

// A new password of the station clears the one of the network profile that it
// uses (B09.FR.27), and no other.
func TestStation_AcceptClearsActiveNetworkKey(t *testing.T) {
	t.Parallel()

	const thirdChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	next := newPassword(t, nextText)
	station := twoSlots(t, own, one, two).
		ProposeKey(thirdChange, "", next.hash).
		Accept(thirdChange)

	refuse(t, station, plain(two.header))
	refuse(t, station, plain(own.header))
	admit(t, station, plain(one.header))
	admit(t, station, plain(next.header))
}

// The station clears the password of the network profile that it used when it
// got the CALL, also when it uses another one by now.
func TestStation_AcceptAfterOtherSlot(t *testing.T) {
	t.Parallel()

	const thirdChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	next := newPassword(t, nextText)
	station := twoSlots(t, own, one, two).ProposeKey(thirdChange, "", next.hash)
	station = admit(t, station, plain(one.header)).Accept(thirdChange)

	refuse(t, station, plain(two.header))
	admit(t, station, plain(one.header))
}

// One CALL can carry a password for several slots, and the station answers
// each of them.
func TestStation_DiscardSlot(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(firstChange, firstSlot, one.hash).
		ProposeKey(firstChange, secondSlot, two.hash).
		ProposeProfile(
			firstChange, firstSlot, ocppsecurity.ProfileTLSBasic,
		).
		ProposeProfile(
			firstChange, secondSlot, ocppsecurity.ProfileTLSBasic,
		).
		DiscardKey(firstChange, firstSlot).
		DiscardProfile(firstChange, secondSlot)

	refuse(t, station, plain(one.header))
	admit(t, station, plain(two.header))

	if len(station.ProfileChanges) != oneChange {
		t.Errorf("open profiles = %+v, want one", station.ProfileChanges)
	}

	admit(t, station, overTLS(two.header))

	if !station.Discard(firstChange).
		Equal(onProfile(ocppsecurity.ProfileBasic, own)) {
		t.Error("Discard left a change of the CALL open")
	}
}

// The station connected with the lower of two open profiles. The higher one of
// another network profile stays open: the station can still go there.
func TestStation_HigherProfileOfOtherSlot(t *testing.T) {
	t.Parallel()

	own := newPassword(t, oldText)
	station := onProfile(ocppsecurity.ProfileBasic, own).
		SetCertificateSubject(subject()).
		ProposeProfile(
			firstChange, firstSlot,
			ocppsecurity.ProfileTLSClientCertificate,
		).
		ProposeProfile(
			secondChange, secondSlot, ocppsecurity.ProfileTLSBasic,
		)

	station = admit(t, station, overTLS(own.header))
	if len(station.ProfileChanges) != oneChange {
		t.Errorf("open profiles = %+v, want one", station.ProfileChanges)
	}

	admit(t, station, withCertificate(t, subject().SerialNumber))
}

// Many open changes of one slot do not push out the change of another.
func TestStation_ChangeLimitOfSlot(t *testing.T) {
	t.Parallel()

	hash := newPassword(t, oldText).hash
	station := New(identity).ProposeKey(firstChange, firstSlot, hash)

	for change := range maxChanges + maxChanges {
		station = station.ProposeKey(strconv.Itoa(change), secondSlot, hash)
	}

	if len(station.KeyChanges) != maxChanges+oneChange ||
		station.KeyChanges[first].Slot != firstSlot {
		t.Errorf("open changes = %+v, want slot 1 first and %d of slot 2",
			station.KeyChanges, maxChanges)
	}
}

// A password by hand is the only one.
func TestStation_SetKeyEndsNetworkKeys(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	station := twoSlots(t, own, one, two).SetKey(own.hash)

	if !station.Equal(onProfile(ocppsecurity.ProfileBasic, own)) {
		t.Errorf("station = %+v, want only its own password", station)
	}
}
