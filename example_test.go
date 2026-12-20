//go:build !functional && !integration

package ocppcore_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/evcorehq/ocppcore"
)

// The CSMS sends a CALL, may not send a second one while the first is
// pending, and ends it when the CALLRESULT arrives.
func ExampleSession_Begin() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session := ocppcore.Session{
		Identity:     "CS001",
		ConnectionId: "conn-1",
		Subprotocol:  "ocpp1.6",
		ConnectedAt:  now,
		Timeout:      ocppcore.ResponseTimeout,
		ToStation:    ocppcore.PendingCall{},
		FromStation:  ocppcore.PendingCall{},
	}

	session, err = session.Begin(
		ocppcore.CSMSToStation, "19223201", "Reset", now,
	)
	fmt.Println(err)

	_, err = session.Begin(ocppcore.CSMSToStation, "19223202", "Reset", now)
	fmt.Println(errors.Is(err, ocppcore.ErrCallInFlight))

	// The CALLRESULT carries the same message ID and no Action.
	_, call, err := session.Resolve(ocppcore.CSMSToStation, "19223201")
	fmt.Println(call.Action, err)
	// Output:
	// <nil>
	// true
	// Reset <nil>
}

// A CALL that gets no answer times out after ResponseTimeout.
func ExampleSession_Expire() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err := ocppcore.Session{}.Begin(
		ocppcore.CSMSToStation, "19223201", "Reset", now,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, expired := session.Expire(now.Add(ocppcore.ResponseTimeout))
	for _, call := range expired {
		fmt.Println("timed out:", call.MessageId, call.Action)
	}

	_, pending := session.Pending(ocppcore.CSMSToStation)
	fmt.Println("pending:", pending)
	// Output:
	// timed out: 19223201 Reset
	// pending: false
}
