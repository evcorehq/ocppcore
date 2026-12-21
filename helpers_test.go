//go:build !functional && !integration

package ocppcore_test

import (
	"errors"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
)

const (
	identity        = "CS001"
	connectionOne   = "conn-1"
	connectionTwo   = "conn-2"
	messageIdA      = "19223201"
	messageIdB      = "19223202"
	actionReset     = "Reset"
	actionHeartbeat = "Heartbeat"
	subprotocol     = "ocpp1.6"

	toStation   = ocppcore.CSMSToStation
	fromStation = ocppcore.StationToCSMS

	// Directions that are not one of the constants.
	zeroDirection    ocppcore.Direction = 0
	unknownDirection ocppcore.Direction = 3
)

// start is the moment every test session connects.
func start() time.Time {
	at, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		panic(err)
	}

	return at
}

func newSession() ocppcore.Session {
	return ocppcore.Session{
		Identity:     identity,
		ConnectionId: connectionOne,
		Subprotocol:  subprotocol,
		ConnectedAt:  start(),
		Timeout:      ocppcore.ResponseTimeout,
		ToStation:    ocppcore.PendingCall{},
		FromStation:  ocppcore.PendingCall{},
	}
}

// begin returns a new session with one CALL pending in the direction.
func begin(
	t *testing.T,
	session ocppcore.Session,
	direction ocppcore.Direction,
	messageId string,
	now time.Time,
) ocppcore.Session {
	t.Helper()

	next, err := session.Begin(direction, messageId, actionReset, now)
	if err != nil {
		t.Fatalf("Begin(%v, %q) error = %v", direction, messageId, err)
	}

	return next
}

func wantError(t *testing.T, got, want error) {
	t.Helper()

	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func wantNoError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
}
