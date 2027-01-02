package registry

import (
	"crypto/x509"
	"slices"
	"sync"

	"github.com/evcorehq/ocppsecurity"
)

// maxChanges bounds the open changes of each kind for one slot.
//
// At the limit, the station takes no new password: it can have stored any of
// the open ones, and would be locked out without it. A security profile stays
// open after its answer, until the station connects with it. So the oldest
// change goes whose profile a later one also has: there are 3 profiles above 0.
const maxChanges = 4

const (
	// first is the index of the first change of a list.
	first = 0
	// next is the distance to the change after another one.
	next = 1
)

// Station is one station that may connect. Its methods return the station
// as it is after the change and leave the receiver as it was. The store
// keeps the result: see [Store.Update].
type Station struct {
	// Identity is the station identity from the WebSocket URL path
	// (OCPP-J section 3.1.1), as the Administration API got it.
	//
	// The registry compares identities without regard to case: "CS001"
	// and "cs001" are one station. In OCPP 2.0.1 and 2.1 the identity is
	// an identifierString, which is case-insensitive (Part 2, primitive
	// datatypes). OCPP 1.6 states no case rule, so 1.6 follows the same
	// rule: one registry serves every version, and a station keeps its
	// identity when it moves from 1.6 to 2.x.
	Identity string
	// Subprotocol is the WebSocket subprotocol of the station's last
	// connection, for example "ocpp1.6", "ocpp2.0.1" or "ocpp2.1". Empty:
	// the station has not connected yet.
	Subprotocol string
	// Key is the hash of the station's password. The zero hash means that
	// the station has none, and matches no password.
	Key ocppsecurity.KeyHash
	// NetworkKeys holds the passwords of the network profiles of the station,
	// at most one for each slot. A network profile without one uses Key
	// (OCPP 2.1, B09.FR.16 and B09.FR.18).
	NetworkKeys []NetworkKey
	// ActiveSlot is the slot of the password that the station connected with
	// last. Empty: it used Key, no password, or a password that more than one
	// slot has.
	ActiveSlot string
	// KeyChanges holds the changes of the password that were sent to the
	// station and are still open, oldest first.
	KeyChanges []KeyChange
	// ProfileChanges holds the changes of the security profile that were
	// sent to the station, and that it has not connected with yet, oldest
	// first.
	ProfileChanges []ProfileChange
	// SecurityProfile is the security profile that the station must
	// connect with (OCPP 1.6 Security Whitepaper, A00.FR.002).
	SecurityProfile ocppsecurity.Profile
	// CertificateSubject is what the certificate of the station must hold in
	// security profile 3 (A00.FR.404 and A00.FR.405). The zero subject
	// matches no certificate.
	CertificateSubject ocppsecurity.StationSubject
}

// NetworkKey is the password of one network profile (OCPP 2.1, use case B09).
type NetworkKey struct {
	// Slot is the configurationSlot of the network profile, for example "1".
	Slot string
	// Key is the hash of the password.
	Key ocppsecurity.KeyHash
}

// KeyChange is a new password on its way to the station, or the end of the
// password of a network profile.
type KeyChange struct {
	// MessageID is the message ID of the CALL that carries the password.
	MessageID string
	// Action is the Action of that CALL, such as SetVariables. Empty: an older
	// version of ocppcore stored the change.
	Action string
	// Slot is the configurationSlot of the network profile that gets the
	// password. Empty: the password is for the whole station.
	Slot string
	// ActiveSlot is the [Station.ActiveSlot] when the change was sent. The
	// station clears the password of that network profile when it takes a
	// password for the whole station (OCPP 2.1, B09.FR.27).
	ActiveSlot string
	// Key is the hash of the new password. The zero hash means that the
	// network profile has no password any more.
	Key ocppsecurity.KeyHash
}

// ProfileChange is a new security profile on its way to the station.
type ProfileChange struct {
	// MessageID is the message ID of the CALL that carries the profile.
	MessageID string
	// Action is the Action of that CALL, as in [KeyChange].
	Action string
	// Slot is the configurationSlot of the network profile that gets the
	// security profile, or empty.
	Slot string
	// Profile is the new profile.
	Profile ocppsecurity.Profile
}

// Request is what a connection request of a station shows.
type Request struct {
	// Identity is the station identity in the URL of the request.
	Identity string
	// Authorization is the HTTP Authorization header, or empty.
	Authorization string
	// Certificate is the client certificate of the TLS connection, or nil.
	// The gateway has already verified its chain (A00.FR.403).
	Certificate *x509.Certificate
	// TLS reports whether the connection is over TLS.
	TLS bool
}

// New returns a station with security profile 0 and no password.
func New(identity string) Station {
	return Station{
		Identity:           identity,
		Subprotocol:        "",
		Key:                noKey,
		NetworkKeys:        nil,
		ActiveSlot:         "",
		KeyChanges:         nil,
		ProfileChanges:     nil,
		SecurityProfile:    ocppsecurity.ProfileNone,
		CertificateSubject: noSubject,
	}
}

// noKey is the hash of a station without a password.
var noKey ocppsecurity.KeyHash //nolint:gochecknoglobals // a zero value

// noSubject is the certificate subject of a station that has none.
//
//nolint:gochecknoglobals // a zero value
var noSubject ocppsecurity.StationSubject

// HasKey reports whether the station has a password.
func (s Station) HasKey() bool {
	return s.Key != noKey
}

// HasCertificateSubject reports whether the station has a certificate
// subject. Without one it cannot connect with security profile 3.
func (s Station) HasCertificateSubject() bool {
	return s.CertificateSubject != noSubject
}

// Equal reports whether s and other are the same in every field.
func (s Station) Equal(other Station) bool {
	return s.Identity == other.Identity &&
		s.Subprotocol == other.Subprotocol &&
		s.Key == other.Key &&
		s.ActiveSlot == other.ActiveSlot &&
		s.SecurityProfile == other.SecurityProfile &&
		s.CertificateSubject == other.CertificateSubject &&
		slices.Equal(s.NetworkKeys, other.NetworkKeys) &&
		slices.Equal(s.KeyChanges, other.KeyChanges) &&
		slices.Equal(s.ProfileChanges, other.ProfileChanges)
}

// Admit checks a connection request. It returns [ErrRefused] when the
// request does not match the security profile of the station (OCPP 1.6
// Security Whitepaper, A00.FR.002), its password (A00.FR.207), or the
// subject that its client certificate must hold (A00.FR.404 and A00.FR.405).
//
// A station with an open change may use the old value or the new one. When it
// uses the new one, the returned station no longer has the old one: a station
// that connected with a higher profile can never go back (OCPP 1.6 A05.FR.09;
// OCPP 2.0.1 and 2.1 A05.FR.07). A later change stays open, because its CALL
// can still reach the station.
//
// A password of a network profile is right next to the one of the station and
// those of the other network profiles, because the station can go from one
// network profile to another (OCPP 2.1, B09.FR.18 and B10.FR.03).
//
// An open change to a lower profile does not count. ProposeProfile opens none,
// but a database of ocppcore v0.2.0 or earlier can hold one.
//
// Profile 0 asks for nothing.
func (s Station) Admit(request Request) (Station, error) {
	// A password check takes long on purpose, so do it once for all profiles.
	withPassword := sync.OnceValues(func() (Station, bool) {
		return s.checkPassword(request)
	})

	// The new profile comes first: a request can match both profile 0 and
	// a new one.
	for index, change := range slices.Backward(s.ProfileChanges) {
		if change.Profile <= s.SecurityProfile {
			continue
		}

		admitted, ok := s.connect(change.Profile, request, withPassword)
		if ok {
			return admitted.applyProfile(index), nil
		}
	}

	admitted, ok := s.connect(s.SecurityProfile, request, withPassword)
	if !ok {
		return s, ErrRefused
	}

	return admitted, nil
}

// SetKey gives the station a password as its only one. It ends every open
// change of a password, and the passwords of the network profiles.
func (s Station) SetKey(key ocppsecurity.KeyHash) Station {
	s.Key = key
	s.NetworkKeys = nil
	s.ActiveSlot = ""
	s.KeyChanges = nil

	return s
}

// SetProfile gives the station a security profile, and ends every open
// change of it.
func (s Station) SetProfile(profile ocppsecurity.Profile) Station {
	s.SecurityProfile = profile
	s.ProfileChanges = nil

	return s
}

// SetCertificateSubject gives the station the subject that its client
// certificate must hold.
func (s Station) SetCertificateSubject(
	subject ocppsecurity.StationSubject,
) Station {
	s.CertificateSubject = subject

	return s
}

// ProposeKey opens a change of a password, sent in call. The slot
// names the network profile that gets the password. It is empty for the
// password of the whole station. A change with the same message ID and slot is
// the same one, so the new one takes its place.
//
// The zero hash takes the password of the slot away: the station uses the one
// of the whole station there from now on (OCPP 2.1, B09.FR.16). The change ends
// when the station accepts it. ProposeKey opens no such change for a slot
// without a password.
//
// ProposeKey opens no change when [Station.CanProposeKey] returns false.
func (s Station) ProposeKey(
	call Call,
	slot string,
	key ocppsecurity.KeyHash,
) Station {
	if key == noKey && !s.hasSlotKey(slot) ||
		!s.CanProposeKey(call.MessageID, slot) {
		return s
	}

	s.KeyChanges = putChange(s.KeyChanges, KeyChange{
		MessageID: call.MessageID, Action: call.Action,
		Slot: slot, ActiveSlot: s.ActiveSlot, Key: key,
	}, func(open KeyChange) bool {
		return open.MessageID == call.MessageID && open.Slot == slot
	})

	return s
}

// CanProposeKey reports whether [Station.ProposeKey] can open a change for the
// slot. It returns false when the slot has 4 open changes of other CALLs. The
// station can have stored the password of any of them, also when its answer got
// lost (A01.FR.03), so none of them may go for a new one.
//
// The changes end when the station connects with one of them, when it refuses
// them, and with [Station.SetKey]. A change that the station accepts ends the
// older ones.
func (s Station) CanProposeKey(messageID, slot string) bool {
	others := without(s.KeyChanges, func(open KeyChange) bool {
		return open.Slot != slot || open.MessageID == messageID
	})

	return len(others) < maxChanges
}

// ProposeProfile opens a change of the security profile, sent in call. The slot
// names the network profile that gets it, or is empty. A change with the same
// message ID and slot is the same one, so the new one takes its place.
//
// It opens no change to the profile that the station has, or to a lower one: a
// station never goes back to a lower profile (OCPP 1.6 A05.FR.09; OCPP 2.0.1
// and 2.1 A05.FR.07), so the registry must not let it connect with one.
func (s Station) ProposeProfile(
	call Call,
	slot string,
	profile ocppsecurity.Profile,
) Station {
	if profile <= s.SecurityProfile {
		return s
	}

	s.ProfileChanges = withoutOldest(putChange(s.ProfileChanges, ProfileChange{
		MessageID: call.MessageID, Action: call.Action,
		Slot: slot, Profile: profile,
	}, func(open ProfileChange) bool {
		return open.MessageID == call.MessageID && open.Slot == slot
	}), slot)

	return s
}

// Accept applies the changes of a password that the CALL messageID carried,
// after the station accepted the CALL. Accept changes nothing when it carried
// none.
//
// When the CALL carried the password of the whole station, Accept applies only
// that one, as [Station.AcceptKey] does. Such a CALL has one answer for each
// password (OCPP 2.1, SetVariables), and the station can have refused the other
// ones: "the CSMS SHALL keep accepting the old credentials" (A01.FR.04).
func (s Station) Accept(messageID string) Station {
	var slots []string

	for _, change := range s.KeyChanges {
		if change.MessageID == messageID {
			slots = append(slots, change.Slot)
		}
	}

	if slices.Contains(slots, "") {
		return s.AcceptKey(messageID, "")
	}

	for _, slot := range slots {
		s = s.AcceptKey(messageID, slot)
	}

	return s
}

// AcceptKey applies the change of the password of one slot that the CALL
// messageID carried, after the station accepted it. The older changes of the
// slot end: the station has stored the new password in their place. The later
// ones stay open: the station has not answered them.
//
// The slot is empty for the password of the whole station. The old password is
// then no longer right (A01.FR.03). Neither is the one of the network profile
// that the station used when it got the CALL: the station clears it (OCPP 2.1,
// B09.FR.27).
//
// A new password of a network profile stays open until the station connects
// with it. The station uses it only with that profile (OCPP 2.1, B09.FR.18),
// and it goes back to the old profile when it cannot use the new one (OCPP 1.6
// A05.FR.08). But a password that the CALL takes away is over: the station has
// stored the profile without it (OCPP 2.1, B09.FR.01).
func (s Station) AcceptKey(messageID, slot string) Station {
	index := slices.IndexFunc(s.KeyChanges, func(open KeyChange) bool {
		return open.MessageID == messageID && open.Slot == slot
	})
	if index < first {
		return s
	}

	if slot == "" || s.KeyChanges[index].Key == noKey {
		return s.applyKey(index)
	}

	s.KeyChanges = slices.Concat(
		without(s.KeyChanges[:index], func(older KeyChange) bool {
			return older.Slot == slot
		}),
		s.KeyChanges[index:],
	)

	return s
}

// Discard ends every change that the CALL messageID carried, after the station
// refused it. The old values stay (A01.FR.04).
func (s Station) Discard(messageID string) Station {
	s.KeyChanges = without(s.KeyChanges, func(change KeyChange) bool {
		return change.MessageID == messageID
	})
	s.ProfileChanges = without(
		s.ProfileChanges,
		func(change ProfileChange) bool {
			return change.MessageID == messageID
		},
	)

	return s
}

// DiscardKey is [Station.Discard] for the password of one slot. One CALL can
// carry several changes, and the station answers each of them (OCPP 2.1,
// SetVariables).
func (s Station) DiscardKey(messageID, slot string) Station {
	s.KeyChanges = without(s.KeyChanges, func(change KeyChange) bool {
		return change.MessageID == messageID && change.Slot == slot
	})

	return s
}

// DiscardProfile is [Station.DiscardKey] for a security profile.
func (s Station) DiscardProfile(messageID, slot string) Station {
	s.ProfileChanges = without(
		s.ProfileChanges,
		func(change ProfileChange) bool {
			return change.MessageID == messageID && change.Slot == slot
		},
	)

	return s
}

// applyKey makes the password of the change at index the only one of its slot.
// The changes before it are over: the station handles the CALLs in order. The
// later ones stay open. A password of the whole station also ends the one of
// the network profile that the station used then (B09.FR.27). But it does not
// end a password that the station stored in that network profile after it.
func (s Station) applyKey(index int) Station {
	applied := s.KeyChanges[index]
	ended := func(slot string) bool {
		return slot == applied.Slot ||
			applied.Slot == "" && slot == applied.ActiveSlot
	}

	s.NetworkKeys = without(s.NetworkKeys, func(key NetworkKey) bool {
		return ended(key.Slot)
	})
	older := without(s.KeyChanges[:index], func(change KeyChange) bool {
		return ended(change.Slot)
	})

	for place := range older {
		if older[place].ActiveSlot == applied.Slot {
			older[place].ActiveSlot = ""
		}
	}

	s.KeyChanges = slices.Concat(
		older,
		s.KeyChanges[index+next:],
	)

	switch {
	case applied.Slot == "":
		s.Key = applied.Key
	case applied.Key != noKey:
		s.NetworkKeys = append(
			s.NetworkKeys, NetworkKey{Slot: applied.Slot, Key: applied.Key},
		)
	default:
	}

	return s
}

// hasSlotKey reports whether the network profile in slot has a password, or can
// get one from an open change.
func (s Station) hasSlotKey(slot string) bool {
	return slot != "" && (slices.ContainsFunc(
		s.NetworkKeys, func(key NetworkKey) bool { return key.Slot == slot },
	) || slices.ContainsFunc(
		s.KeyChanges, func(change KeyChange) bool {
			return change.Slot == slot
		},
	))
}

// applyProfile makes the security profile of the change at index the only one.
// Every change to a profile that is not higher is over: the station can never
// go back (OCPP 1.6 A05.FR.09; OCPP 2.0.1 and 2.1 A05.FR.07). A change to a
// higher profile stays open, because the station can still go to the network
// profile that holds it (OCPP 2.0.1 and 2.1, B10.FR.03).
func (s Station) applyProfile(index int) Station {
	applied := s.ProfileChanges[index]
	notHigher := func(change ProfileChange) bool {
		return change.Profile <= applied.Profile
	}

	s.ProfileChanges = without(s.ProfileChanges, notHigher)
	s.SecurityProfile = applied.Profile

	return s
}

// connect checks request against profile. It returns the station with the
// password that request holds. withPassword is checkPassword of request.
func (s Station) connect(
	profile ocppsecurity.Profile,
	request Request,
	withPassword func() (Station, bool),
) (Station, bool) {
	switch {
	case profile == ocppsecurity.ProfileNone:
		s.ActiveSlot = ""

		return s, true
	case profile.UsesTLS() != request.TLS:
		return s, false
	case !profile.UsesAuthorizationKey():
		err := s.CertificateSubject.CheckCertificate(request.Certificate)
		s.ActiveSlot = ""

		return s, err == nil
	default:
		return withPassword()
	}
}

// checkPassword returns the station with the password of request in use. The
// password of the last connection comes first, because it is the likely one.
// The passwords that a station surely has come before the open changes: a match
// with both does not show that the station got the change.
func (s Station) checkPassword(request Request) (Station, bool) {
	matches := func(key ocppsecurity.KeyHash) bool {
		return key.CheckBasic(request.Authorization, request.Identity) == nil
	}

	active, others := s.splitNetworkKeys()

	if slot, ok := findKey(active, matches); ok {
		return s.use(slot, matches), true
	}

	if matches(s.Key) {
		return s.use("", matches), true
	}

	if slot, ok := findKey(others, matches); ok {
		return s.use(slot, matches), true
	}

	return s.useChange(matches)
}

// useChange returns the station after it connected with the password of an open
// change, which it applies. When changes of two slots have the same password,
// nobody can tell which one the station got: both stay open, with the old
// passwords, and the station has no active slot.
//
// The CSMS can also send one password for a slot twice, and the station can
// have got only the first one. Both end then. But when the station used another
// network profile for each, nobody can tell whose password it cleared
// (B09.FR.27), so none of them ends.
func (s Station) useChange(
	matches func(ocppsecurity.KeyHash) bool,
) (Station, bool) {
	found := without(s.KeyChanges, func(change KeyChange) bool {
		return !matches(change.Key)
	})
	if len(found) == first {
		return s, false
	}

	last := found[len(found)-next]

	if slices.ContainsFunc(found, func(change KeyChange) bool {
		return change.Slot != last.Slot
	}) {
		s.ActiveSlot = ""

		return s, true
	}

	index := slices.Index(s.KeyChanges, last)

	if slices.ContainsFunc(found, func(change KeyChange) bool {
		return change.ActiveSlot != last.ActiveSlot
	}) {
		s.KeyChanges = slices.Clone(s.KeyChanges)
		s.KeyChanges[index].ActiveSlot = ""
	}

	return s.applyKey(index).use(last.Slot, matches), true
}

// use returns the station after it connected with the password of slot. When
// another slot has the same password, nobody can tell which one the station
// used. A wrong guess would end a password that the station still has, so the
// station then has no active slot.
func (s Station) use(
	slot string,
	matches func(ocppsecurity.KeyHash) bool,
) Station {
	s.ActiveSlot = slot
	if slot == "" {
		return s
	}

	_, others := s.splitNetworkKeys()
	for _, change := range s.KeyChanges {
		if change.Slot != slot {
			others = append(
				others, NetworkKey{Slot: change.Slot, Key: change.Key},
			)
		}
	}

	if _, ok := findKey(others, matches); ok {
		s.ActiveSlot = ""
	}

	return s
}

// splitNetworkKeys returns the password of the active slot and the others.
//
//nolint:revive // the comment names the results.
func (s Station) splitNetworkKeys() ([]NetworkKey, []NetworkKey) {
	isActive := func(key NetworkKey) bool { return key.Slot == s.ActiveSlot }

	return without(s.NetworkKeys, func(key NetworkKey) bool {
		return !isActive(key)
	}), without(s.NetworkKeys, isActive)
}

// findKey returns the slot of the first password that matches.
func findKey(
	keys []NetworkKey,
	matches func(ocppsecurity.KeyHash) bool,
) (string, bool) {
	for _, key := range keys {
		if matches(key.Key) {
			return key.Slot, true
		}
	}

	return "", false
}

// without returns a new list without the elements that ended names.
func without[E any](list []E, ended func(E) bool) []E {
	return slices.DeleteFunc(slices.Clone(list), ended)
}

// clone returns a station that shares no list with s.
func (s Station) clone() Station {
	s.NetworkKeys = slices.Clone(s.NetworkKeys)
	s.KeyChanges = slices.Clone(s.KeyChanges)
	s.ProfileChanges = slices.Clone(s.ProfileChanges)

	return s
}

// putChange returns a new list with added in the place of the change that same
// finds, so that the order stays the one of the CALLs. Without such a change,
// added goes at the end.
func putChange[C any](changes []C, added C, same func(C) bool) []C {
	changes = slices.Clone(changes)

	index := slices.IndexFunc(changes, same)
	if index >= first {
		changes[index] = added

		return changes
	}

	return append(changes, added)
}

// withoutOldest returns the changes without the oldest one of slot whose
// profile a later one also has, when the slot has more than maxChanges. The
// station can then still connect with that profile (OCPP 2.0.1 and 2.1,
// B10.FR.03).
func withoutOldest(changes []ProfileChange, slot string) []ProfileChange {
	ofSlot := without(changes, func(open ProfileChange) bool {
		return open.Slot != slot
	})

	if len(ofSlot) <= maxChanges {
		return changes
	}

	for index, open := range ofSlot {
		sameProfile := func(later ProfileChange) bool {
			return later.Profile == open.Profile
		}
		if slices.ContainsFunc(ofSlot[index+next:], sameProfile) {
			return without(changes, func(other ProfileChange) bool {
				return other == open
			})
		}
	}

	return changes
}
