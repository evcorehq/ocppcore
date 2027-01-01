package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

// errNoCertificateSubject reports a change to security profile 3 that can
// only lock the station out: no certificate would fit.
var errNoCertificateSubject = fmt.Errorf(
	"%w: security profile 3 needs the certificate subject of the station",
	ErrInvalidCall,
)

// errLowerProfile reports a change to a lower security profile. The registry
// would refuse the station that connects with it: "the CSMS SHALL NOT allow the
// Charging Station to connect with a lower security profile anymore" (A05.FR.07
// of OCPP 2.0.1 and 2.1, A05.FR.09 of OCPP 1.6).
var errLowerProfile = fmt.Errorf(
	"%w: the security profile is lower than the one of the station",
	ErrInvalidCall,
)

// noChange is the index of a change that is not in a list.
const noChange = -1

// changes keeps the changes of passwords and security profiles that the CSMS
// sends to the stations of every version, in the station registry.
type changes struct {
	stations registry.Store
}

// proposeKey opens a change of the password of slot, or of the station when
// slot is empty. It fails with ErrTooManyPasswords when the station has too
// many open changes.
func (c changes) proposeKey(
	ctx context.Context,
	identity string,
	call registry.Call,
	slot string,
	hash ocppsecurity.KeyHash,
) error {
	var refused error

	err := c.stations.Update(ctx, identity,
		func(station registry.Station) registry.Station {
			refused = nil
			if !station.CanProposeKey(call.MessageID, slot) {
				refused = ErrTooManyPasswords

				return station
			}

			return station.ProposeKey(call, slot, hash)
		},
	)

	return errors.Join(refused, err)
}

// proposeProfile opens a change to a higher security profile. The profile that
// the station has opens none: a network profile of OCPP 2.0.1 or 2.1 can hold
// it. It fails with errLowerProfile for a lower profile, and with
// errNoCertificateSubject when no certificate fits the station. It then also
// ends every other change that the same CALL opened.
func (c changes) proposeProfile(
	ctx context.Context,
	identity string,
	call registry.Call,
	slot string,
	profile ocppsecurity.Profile,
) error {
	var refused error

	err := c.stations.Update(ctx, identity,
		func(station registry.Station) registry.Station {
			refused = checkProfile(station, profile)
			if refused != nil {
				return station.Discard(call.MessageID)
			}

			return station.ProposeProfile(call, slot, profile)
		},
	)
	if refused != nil {
		return errors.Join(refused, err)
	}

	//nolint:wrapcheck // the store names its faults.
	return err
}

// checkProfile returns the reason why the station can never connect with
// profile, or nil.
func checkProfile(
	station registry.Station,
	profile ocppsecurity.Profile,
) error {
	switch {
	case profile < station.SecurityProfile:
		return errLowerProfile
	case profile > station.SecurityProfile &&
		profile == ocppsecurity.ProfileTLSClientCertificate &&
		!station.HasCertificateSubject():
		return errNoCertificateSubject
	default:
		return nil
	}
}

// credentialActions returns the Actions that change a credential in OCPP 2.0.1
// and 2.1.
func credentialActions() []string {
	return []string{setVariables, setNetworkProfile}
}

// answerable returns the Actions of OCPP 2.0.1 or 2.1 that the CALL can have:
// its own, or the one that the open change knows when the session does not know
// the CALL any more. An answer in the form of another Action is a wrong one,
// and ends nothing.
//
// A change of an older version of ocppcore has no Action. Its answer tells
// which one it was, because the types of the two differ.
func (c changes) answerable(
	ctx context.Context,
	identity string,
	call ocppcore.PendingCall,
) ([]string, error) {
	if call.Action != unknownAction {
		return []string{call.Action}, nil
	}

	station, err := c.stations.Station(ctx, identity)
	if errors.Is(err, registry.ErrUnknownStation) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	action := actionOf(station, call.MessageId)
	if action == unknownAction {
		return credentialActions(), nil
	}

	return []string{action}, nil
}

// actionOf returns the Action of the CALL messageID that opened a change, or
// unknownAction. A SetNetworkProfile never changes the password of the whole
// station, so a CALL that did is a SetVariables.
func actionOf(station registry.Station, messageID string) string {
	key := slices.IndexFunc(
		station.KeyChanges, func(change registry.KeyChange) bool {
			return change.MessageID == messageID &&
				(change.Action != unknownAction || change.Slot == wholeStation)
		},
	)
	if key != noChange {
		return cmp.Or(station.KeyChanges[key].Action, setVariables)
	}

	for _, change := range station.ProfileChanges {
		if change.MessageID == messageID {
			return change.Action
		}
	}

	return unknownAction
}

// accept ends a change that the station accepted. action is the one of the
// answer: a stored change can have none. A SetVariablesResponse has a
// result for each password, so this is the one of the whole station only. Its
// change can be gone: the station can connect with the password before its
// answer comes.
func (c changes) accept(
	ctx context.Context,
	identity, messageID, action string,
) error {
	return c.settle(ctx, identity,
		func(station registry.Station) registry.Station {
			if action == setVariables {
				return station.AcceptKey(messageID, wholeStation)
			}

			return station.Accept(messageID)
		},
	)
}

// acceptKey ends the older changes of the password of slot, after the station
// accepted this one.
func (c changes) acceptKey(
	ctx context.Context,
	identity, messageID, slot string,
) error {
	return c.settle(ctx, identity,
		func(station registry.Station) registry.Station {
			return station.AcceptKey(messageID, slot)
		},
	)
}

// discard ends every change of a CALL that the station refused.
func (c changes) discard(
	ctx context.Context,
	identity, messageID string,
) error {
	return c.settle(ctx, identity,
		func(station registry.Station) registry.Station {
			return station.Discard(messageID)
		},
	)
}

// discardKey ends the change of the password of slot that the station refused.
func (c changes) discardKey(
	ctx context.Context,
	identity, messageID, slot string,
) error {
	return c.settle(ctx, identity,
		func(station registry.Station) registry.Station {
			return station.DiscardKey(messageID, slot)
		},
	)
}

// discardProfile is discardKey for the security profile.
func (c changes) discardProfile(
	ctx context.Context,
	identity, messageID, slot string,
) error {
	return c.settle(ctx, identity,
		func(station registry.Station) registry.Station {
			return station.DiscardProfile(messageID, slot)
		},
	)
}

// settle ends a change. A station that was removed has none.
func (c changes) settle(
	ctx context.Context,
	identity string,
	change func(registry.Station) registry.Station,
) error {
	err := c.stations.Update(ctx, identity, change)
	if errors.Is(err, registry.ErrUnknownStation) {
		return nil
	}

	//nolint:wrapcheck // the store names its faults.
	return err
}

// checkSerialNumber returns ErrWrongSerialNumber when a station in security
// profile 3 reports another serialNumber than the one in its certificate (OCPP
// 2.0.1 and 2.1, B01.FR.11 and B01.FR.12). The certificate matched the subject
// in the registry when the station connected, so the subject tells its
// commonName.
func (c changes) checkSerialNumber(
	ctx context.Context,
	identity, serialNumber string,
) error {
	station, err := c.stations.Station(ctx, identity)
	if err != nil {
		return fmt.Errorf("engine: serial number: %w", err)
	}

	if station.SecurityProfile == ocppsecurity.ProfileTLSClientCertificate &&
		serialNumber != station.CertificateSubject.SerialNumber {
		return ErrWrongSerialNumber
	}

	return nil
}
