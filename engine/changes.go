package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

// errNoCertificateSubject reports a change to security profile 3 that can
// only lock the station out: no certificate would fit.
var errNoCertificateSubject = fmt.Errorf(
	"%w: security profile 3 needs the certificate subject of the station",
	ErrInvalidCall,
)

// changes keeps the changes of passwords and security profiles that the CSMS
// sends to the stations of every version, in the station registry.
type changes struct {
	stations registry.Store
}

// proposeKey opens a change of the password.
func (c changes) proposeKey(
	ctx context.Context,
	identity, messageID string,
	hash ocppsecurity.KeyHash,
) error {
	//nolint:wrapcheck // the store names its faults.
	return c.stations.Update(ctx, identity,
		func(station registry.Station) registry.Station {
			return station.ProposeKey(messageID, hash)
		},
	)
}

// proposeProfile opens a change of the security profile. It fails with
// errNoCertificateSubject when no certificate fits the station.
func (c changes) proposeProfile(
	ctx context.Context,
	identity, messageID string,
	profile ocppsecurity.Profile,
) error {
	var refused bool

	err := c.stations.Update(ctx, identity,
		func(station registry.Station) registry.Station {
			refused = !station.HasCertificateSubject() &&
				profile == ocppsecurity.ProfileTLSClientCertificate
			if refused {
				return station
			}

			return station.ProposeProfile(messageID, profile)
		},
	)
	if refused {
		return errors.Join(errNoCertificateSubject, err)
	}

	//nolint:wrapcheck // the store names its faults.
	return err
}

// raiseProfile is proposeProfile for a profile above the one of the station.
// It ignores another one: a network profile of OCPP 2.0.1 or 2.1 can hold the
// security profile that the station has.
func (c changes) raiseProfile(
	ctx context.Context,
	identity, messageID string,
	profile ocppsecurity.Profile,
) error {
	station, err := c.stations.Station(ctx, identity)
	if err != nil || profile <= station.SecurityProfile {
		//nolint:wrapcheck // the store names its faults.
		return err
	}

	return c.proposeProfile(ctx, identity, messageID, profile)
}

// accept ends a change that the station accepted.
func (c changes) accept(
	ctx context.Context,
	identity, messageID string,
) error {
	return c.settle(ctx, identity,
		func(station registry.Station) registry.Station {
			return station.Accept(messageID)
		},
	)
}

// discard ends a change that the station refused.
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
// profile 3 reports another serialNumber than the one of its certificate
// (OCPP 2.0.1 and 2.1, B01.FR.11). The certificate matched the subject in the
// registry when the station connected, so the subject tells its commonName.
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
