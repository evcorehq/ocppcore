//go:build !functional && !integration

package ocppcore_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
)

const (
	identity        = "CS001"
	connectionOne   = "conn-1"
	connectionTwo   = "conn-2"
	connectionThree = "conn-3"
	messageIdA      = "19223201"
	messageIdB      = "19223202"
	messageIdC      = "19223203"
	actionReset     = "Reset"
	// caller waits for the answers to the CALLs of the CSMS.
	caller      = "caller-1"
	actionBoot  = "BootNotification"
	subprotocol = "ocpp1.6"

	// specCall and specResult are the example frames of OCPP-J 1.6
	// sections 4.2.1 and 4.2.2. The package keeps frames as text and never
	// reads them, so the tests reuse them for every frame.
	specCall = `[2,"19223201","BootNotification",` +
		`{"chargePointVendor":"VendorX",` +
		`"chargePointModel":"SingleSocketCharger"}]`
	specResult = `[3,"19223201",` +
		`{"status":"Accepted",` +
		`"currentTime":"2013-02-01T20:53:32.486Z",` +
		`"heartbeatInterval":300}]`

	// Counts of CALLs in the tests.
	none  = 0
	one   = 1
	two   = 2
	three = 3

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
		FromStation:  nil,
		Outbox:       nil,
		Sent:         nil,
		Revision:     none,
	}
}

// receive returns a new session with the station's CALL pending.
func receive(
	t *testing.T,
	session ocppcore.Session,
	messageId string,
	now time.Time,
) ocppcore.Session {
	t.Helper()

	next, err := session.Receive(messageId, actionBoot, now)
	if err != nil {
		t.Fatalf("Receive(%q) error = %v", messageId, err)
	}

	return next
}

// resetCall returns a CALL of the CSMS.
func resetCall(messageId string) ocppcore.Outgoing {
	return ocppcore.Outgoing{
		Call: false, MessageId: messageId, Action: actionReset,
		Frame: specCall, Caller: caller, Deadline: time.Time{},
	}
}

// enqueue returns a new session with a CALL of the CSMS in the outbox.
func enqueue(
	t *testing.T,
	session ocppcore.Session,
	messageId string,
) ocppcore.Session {
	t.Helper()

	next, err := session.Enqueue(resetCall(messageId))
	if err != nil {
		t.Fatalf("Enqueue(%q) error = %v", messageId, err)
	}

	return next
}

// answer returns a new session with the station's CALL answered.
func answer(
	t *testing.T,
	session ocppcore.Session,
	messageId string,
) ocppcore.Session {
	t.Helper()

	next, _, err := session.Answer(messageId, specResult)
	if err != nil {
		t.Fatalf("Answer(%q) error = %v", messageId, err)
	}

	return next
}

// inFlight returns a new session with one CALL of the CSMS on the wire,
// sent at now.
func inFlight(
	t *testing.T,
	session ocppcore.Session,
	messageId string,
	now time.Time,
) ocppcore.Session {
	t.Helper()

	session, sent := enqueue(t, session, messageId).Flush(now)
	if !slices.Equal(idsOf(sent), []string{messageId}) {
		t.Fatalf("Flush sent %+v, want the CALL %q", sent, messageId)
	}

	return session
}

// idsOf returns the message ID of each frame, in order.
func idsOf(frames []ocppcore.Outgoing) []string {
	ids := make([]string, len(frames))
	for index, frame := range frames {
		ids[index] = frame.MessageId
	}

	return ids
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

// idsOfCalls returns the message ID of each CALL, in order.
func idsOfCalls(calls []ocppcore.PendingCall) []string {
	ids := make([]string, len(calls))
	for index, call := range calls {
		ids[index] = call.MessageId
	}

	return ids
}
