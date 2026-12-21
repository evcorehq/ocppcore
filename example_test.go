//go:build !functional && !integration

package ocppcore_test

import (
	"fmt"
	"time"

	"github.com/evcorehq/ocppcore"
)

// The CSMS queues two CALLs. Only the first goes on the wire; the second
// waits until the station answers the first (OCPP-J 1.6 section 4.1.1).
func ExampleSession_Flush() {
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
		FromStation:  nil,
		Outbox:       nil,
	}

	// The frames come from the OCPP-J library of the version. The package
	// never reads them.
	session, err = session.Enqueue(
		"19223201", "Reset", `[2,"19223201","Reset",{"type":"Soft"}]`,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err = session.Enqueue(
		"19223202", "Reset", `[2,"19223202","Reset",{"type":"Hard"}]`,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, sent := session.Flush(now)
	for _, out := range sent {
		fmt.Println("sent:", out.Frame)
	}

	fmt.Println("queued:", len(session.Outbox))

	// The CALLRESULT carries the same message ID and no Action.
	session, call, err := session.Resolve("19223201")
	fmt.Println("answered:", call.Action, err)

	_, sent = session.Flush(now)
	for _, out := range sent {
		fmt.Println("sent:", out.Frame)
	}
	// Output:
	// sent: [2,"19223201","Reset",{"type":"Soft"}]
	// queued: 1
	// answered: Reset <nil>
	// sent: [2,"19223202","Reset",{"type":"Hard"}]
}

// The station sends a CALL. The CSMS answers it, and the answer goes out
// before the CALL that the CSMS queues after it.
func ExampleSession_Answer() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err := ocppcore.Session{}.Receive(
		"19223201", "BootNotification", now,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, call, err := session.Answer("19223201", `[3,"19223201",{}]`)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err = session.Enqueue(
		"csms-1", "ClearCache", `[2,"csms-1","ClearCache",{}]`,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	_, sent := session.Flush(now)

	fmt.Println("answered:", call.Action)

	for _, out := range sent {
		fmt.Println(out.Frame)
	}
	// Output:
	// answered: BootNotification
	// [3,"19223201",{}]
	// [2,"csms-1","ClearCache",{}]
}

// A CALL that gets no answer times out after ResponseTimeout.
func ExampleSession_Expire() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err := ocppcore.Session{}.Enqueue(
		"19223201", "Reset", `[2,"19223201","Reset",{"type":"Soft"}]`,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, _ = session.Flush(now)

	deadline, _ := session.Deadline()
	session, expired := session.Expire(deadline)

	for _, call := range expired {
		fmt.Println("timed out:", call.MessageId, call.Action)
	}

	fmt.Println("in flight:", !session.ToStation.IsZero())
	// Output:
	// timed out: 19223201 Reset
	// in flight: false
}
