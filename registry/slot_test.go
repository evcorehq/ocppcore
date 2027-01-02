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
	lastText   = "35353535353535353535353535353535"
)

// twoSlots returns a station with a password of its own and one for each of
// two network profiles. It connected with the one of the second slot.
func twoSlots(t *testing.T, own, one, two password) Station {
	t.Helper()

	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(call(firstChange), firstSlot, one.hash).
		ProposeKey(call(secondChange), secondSlot, two.hash)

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
		ProposeKey(call(thirdChange), firstSlot, next.hash)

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
		ProposeKey(call(firstChange), firstSlot, one.hash)
	station := open.Accept(firstChange)

	if !station.Equal(open) {
		t.Errorf("station = %+v, want %+v", station, open)
	}
}

// A station that accepts a new password for a network profile no longer has the
// one that it stored there before. So changes that it accepts do not use up the
// limit, also when it never connects with that network profile.
func TestStation_AcceptReplacesNetworkKey(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(call(firstChange), secondSlot, one.hash).
		ProposeKey(call(secondChange), "", one.hash)

	for change := range maxChanges + oneChange {
		id := strconv.Itoa(change)
		if !station.CanProposeKey(id, firstSlot) {
			t.Fatalf("change %s: open changes = %+v", id, station.KeyChanges)
		}

		station = station.ProposeKey(call(id), firstSlot, one.hash).Accept(id)
	}

	const open = 3
	if len(station.KeyChanges) != open {
		t.Errorf("open changes = %+v, want %d", station.KeyChanges, open)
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
		ProposeKey(call(thirdChange), "", next.hash).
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
	station := twoSlots(t, own, one, two).
		ProposeKey(call(thirdChange), "", next.hash)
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
		ProposeKey(call(firstChange), firstSlot, one.hash).
		ProposeKey(call(firstChange), secondSlot, two.hash).
		ProposeProfile(
			call(firstChange), firstSlot, ocppsecurity.ProfileTLSBasic,
		).
		ProposeProfile(
			call(firstChange), secondSlot, ocppsecurity.ProfileTLSBasic,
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

// A SetNetworkProfile without a password takes the password of the slot away
// (OCPP 2.1, B09.FR.01 and B09.FR.16). The old one ends when the station
// accepts the CALL. A connection with the password of the whole station proves
// nothing: it can come through another network profile, before the station gets
// the CALL.
func TestStation_EndNetworkKey(t *testing.T) {
	t.Parallel()

	const thirdChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	station := twoSlots(t, own, one, two).
		ProposeKey(call(thirdChange), firstSlot, noKey)

	admit(t, station, plain(one.header))
	admit(t, admit(t, station.Discard(thirdChange), plain(own.header)),
		plain(one.header))

	station = admit(t, station, plain(own.header))
	admit(t, station, plain(one.header))

	station = station.Accept(thirdChange)
	refuse(t, station, plain(one.header))
	admit(t, station, plain(own.header))
	admit(t, station, plain(two.header))
}

// A slot without a password loses none, so there is no change to keep.
func TestStation_EndNoNetworkKey(t *testing.T) {
	t.Parallel()

	station := onProfile(ocppsecurity.ProfileBasic, newPassword(t, oldText))

	for _, slot := range []string{"", firstSlot} {
		if !station.ProposeKey(call(firstChange), slot, noKey).Equal(station) {
			t.Errorf("slot %q: got a change, want none", slot)
		}
	}
}

// Two network profiles have the same password, and nobody can tell which one
// the station uses. So a new password of the station ends neither: a station
// that kept it must connect (OCPP 2.1, B09.FR.18 and B09.FR.27).
func TestStation_SamePasswordInTwoSlots(t *testing.T) {
	t.Parallel()

	const thirdChange, fourthChange = "change-3", "change-4"

	own, shared := newPassword(t, oldText), newPassword(t, newText)
	next, replaced := newPassword(t, nextText), newPassword(t, otherText)

	station := admit(t, twoSlots(t, own, shared, shared), plain(shared.header))
	station = station.ProposeKey(call(thirdChange), "", next.hash).
		Accept(thirdChange)
	station = admit(t, station, plain(next.header)).
		ProposeKey(call(fourthChange), firstSlot, replaced.hash)
	station = admit(t, station, plain(replaced.header))

	admit(t, station, plain(shared.header))
}

// The new password of a slot, or of the whole station, is also the one of
// another slot. A station that connects with it does not show that it got the
// change, so the old password stays right (OCPP 2.1, B09.FR.16 and B09.FR.18).
func TestStation_NewPasswordOfOtherSlot(t *testing.T) {
	t.Parallel()

	const thirdChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	base := admit(t, twoSlots(t, own, one, two), plain(own.header))

	for slot, old := range map[string]password{"": own, secondSlot: two} {
		station := base.ProposeKey(call(thirdChange), slot, one.hash)
		station = admit(t, station, plain(one.header))
		admit(t, station, plain(old.header))
	}
}

// Two open changes have the same password. Nobody can tell which one the
// station got, so both stay open.
func TestStation_SameNewPassword(t *testing.T) {
	t.Parallel()

	const thirdChange, fourthChange = "change-3", "change-4"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two, shared := newPassword(t, otherText), newPassword(t, nextText)

	for _, slot := range []string{"", firstSlot} {
		station := twoSlots(t, own, one, two).
			ProposeKey(call(thirdChange), slot, shared.hash).
			ProposeKey(call(fourthChange), secondSlot, shared.hash)

		station = admit(t, station, plain(shared.header))
		if station.ActiveSlot != "" {
			t.Errorf("active slot = %q, want none", station.ActiveSlot)
		}

		for _, old := range []password{own, one, two} {
			admit(t, station, plain(old.header))
		}
	}
}

// A new password that was sent twice for one slot counts as one.
func TestStation_NewPasswordSentTwice(t *testing.T) {
	t.Parallel()

	const thirdChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(call(firstChange), firstSlot, one.hash).
		ProposeKey(call(thirdChange), firstSlot, one.hash)

	station = admit(t, station, plain(one.header))
	if len(station.KeyChanges) != none || station.ActiveSlot != firstSlot {
		t.Errorf("station = %+v, want no open change and slot 1", station)
	}
}

// A station of OCPP 2.0.1 can go to each network profile that it has
// (B10.FR.03). More changes than the limit do not end the only one to a
// security profile.
func TestStation_ProfileOfManyNetworkProfiles(t *testing.T) {
	t.Parallel()

	station := onProfile(ocppsecurity.ProfileBasic, newPassword(t, oldText)).
		SetCertificateSubject(subject()).
		ProposeProfile(
			call(firstChange), "", ocppsecurity.ProfileTLSClientCertificate,
		)

	for change := range maxChanges + maxChanges {
		station = station.ProposeProfile(
			call(strconv.Itoa(change)), "", ocppsecurity.ProfileTLSBasic,
		)
	}

	if len(station.ProfileChanges) != maxChanges {
		t.Errorf("open changes = %d, want %d",
			len(station.ProfileChanges), maxChanges)
	}

	admit(t, station, withCertificate(t, subject().SerialNumber))
}

// A station that uses the new password of one slot keeps the open change of
// another slot.
func TestStation_KeyOfOtherSlotStaysOpen(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(call(firstChange), firstSlot, one.hash).
		ProposeKey(call(secondChange), secondSlot, two.hash)

	admit(t, admit(t, station, plain(two.header)), plain(one.header))
}

// The station connected with the lower of two open profiles. The higher one of
// another network profile stays open: the station can still go there.
func TestStation_HigherProfileOfOtherSlot(t *testing.T) {
	t.Parallel()

	own := newPassword(t, oldText)

	// A change of OCPP 2.0.1 names no slot.
	for _, slots := range [][]string{{firstSlot, secondSlot}, {"", ""}} {
		station := onProfile(ocppsecurity.ProfileBasic, own).
			SetCertificateSubject(subject()).
			ProposeProfile(
				call(firstChange), slots[first],
				ocppsecurity.ProfileTLSClientCertificate,
			).
			ProposeProfile(
				call(secondChange), slots[next], ocppsecurity.ProfileTLSBasic,
			)

		station = admit(t, station, overTLS(own.header))
		if len(station.ProfileChanges) != oneChange {
			t.Errorf("open profiles = %+v, want one", station.ProfileChanges)
		}

		admit(t, station, withCertificate(t, subject().SerialNumber))
	}
}

// Many open changes of one slot do not push out the change of another.
func TestStation_ChangeLimitOfSlot(t *testing.T) {
	t.Parallel()

	hash := newPassword(t, oldText).hash
	station := New(identity).ProposeKey(call(firstChange), firstSlot, hash)

	for change := range maxChanges + maxChanges {
		station = station.ProposeKey(
			call(strconv.Itoa(change)), secondSlot, hash,
		)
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

// A connection that shows no password tells nothing about the slot in use. So
// a new password of the station must not end the one of a slot that the station
// used before: the station clears only the one of its active network profile
// (OCPP 2.1, B09.FR.27), and can go back to the other one (B09.FR.18).
func TestStation_Admit_withoutPassword(t *testing.T) {
	t.Parallel()

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)

	for profile, request := range map[ocppsecurity.Profile]Request{
		ocppsecurity.ProfileNone: plain(one.header),
		ocppsecurity.ProfileTLSClientCertificate: withCertificate(
			t, subject().SerialNumber,
		),
	} {
		// The station used slot 2, and then connects through slot 1.
		station := admit(t, twoSlots(t, own, one, two).
			SetCertificateSubject(subject()).
			SetProfile(profile), request)

		if station.ActiveSlot != "" {
			t.Errorf("profile %d: active slot %q, want none", profile,
				station.ActiveSlot)
		}

		station = station.ProposeKey(call("change-3"), "", own.hash).
			Accept("change-3").
			SetProfile(ocppsecurity.ProfileBasic)

		_, err := station.Admit(plain(two.header))
		if err != nil {
			t.Errorf("profile %d: the password of slot 2: %v", profile, err)
		}
	}
}

// One CALL changes the password of the station and the one of a slot. The
// station accepts each on its own, so the answer for one says nothing about the
// other (A01.FR.04).
func TestStation_AcceptKey_ofOneSlot(t *testing.T) {
	t.Parallel()

	const lastChange = "change-3"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	station := onProfile(ocppsecurity.ProfileBasic, own).
		ProposeKey(call(firstChange), firstSlot, one.hash).
		ProposeKey(call(secondChange), "", own.hash).
		ProposeKey(call(secondChange), firstSlot, two.hash).
		ProposeKey(call(lastChange), firstSlot, own.hash)

	// The older password of the slot stays.
	got := station.Accept(secondChange)
	if len(got.KeyChanges) != maxChanges-next {
		t.Errorf("after Accept: %+v", got.KeyChanges)
	}

	// The older one ends, the other slot and the later one stay.
	got = station.AcceptKey(secondChange, firstSlot)
	if len(got.KeyChanges) != maxChanges-next ||
		got.KeyChanges[first].MessageID != secondChange {
		t.Errorf("after AcceptKey: %+v", got.KeyChanges)
	}

	if !station.AcceptKey(lastChange, secondSlot).Equal(station) {
		t.Error("a slot that the CALL did not change has an effect")
	}
}

// The password of a slot is newer than the one of the whole station, which the
// station also took but did not answer. It cleared the older password of that
// slot (OCPP 2.1, B09.FR.27), and then stored the newer one (B09.FR.18). So the
// newer one stays right after the station connects with each of them. Both can
// be in one CALL.
func TestStation_NewerPasswordOfActiveSlot(t *testing.T) {
	t.Parallel()

	const thirdChange, fourthChange = "change-3", "change-4"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	next, newer := newPassword(t, nextText), newPassword(t, lastText)

	for _, change := range []string{thirdChange, fourthChange} {
		station := twoSlots(t, own, one, two).
			ProposeKey(call(thirdChange), "", next.hash).
			ProposeKey(call(change), secondSlot, newer.hash)

		station = admit(t, station, plain(newer.header))
		station = admit(t, station, plain(next.header))

		admit(t, station, plain(newer.header))
		refuse(t, station, plain(two.header))
		refuse(t, station, plain(own.header))
	}
}

// The CSMS sends one password for the whole station twice, because the first
// answer got lost. The station got only the first CALL, and used another
// network profile then. So it did not clear the password of the network profile
// that it used at the second CALL (OCPP 2.1, B09.FR.27), and can go back to it
// (B09.FR.18).
func TestStation_PasswordSentTwiceFromTwoSlots(t *testing.T) {
	t.Parallel()

	const thirdChange, fourthChange = "change-3", "change-4"

	own, one := newPassword(t, oldText), newPassword(t, newText)
	two := newPassword(t, otherText)
	next := newPassword(t, nextText)

	station := admit(t, twoSlots(t, own, one, two), plain(own.header)).
		ProposeKey(call(thirdChange), "", next.hash)
	station = admit(t, station, plain(two.header)).
		ProposeKey(call(fourthChange), "", next.hash)
	station = admit(t, station, plain(next.header))

	admit(t, station, plain(two.header))
	refuse(t, station, plain(own.header))
}
