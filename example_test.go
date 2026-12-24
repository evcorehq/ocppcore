//go:build !functional && !integration

package ocppcore_test

import (
	"context"
	"errors"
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

// The process stops after it saved the session and before it wrote the
// answer. The next Flush returns the answer again, until Written drops it.
func ExampleSession_Written() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err := ocppcore.Session{}.Receive("19223201", "Heartbeat", now)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, _, err = session.Answer("19223201", `[3,"19223201",{}]`)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, _ = session.Flush(now) // saved, never written

	session, sent := session.Flush(now)
	for _, out := range sent {
		fmt.Println("sent again:", out.Frame)
	}

	session = session.Written(sent)
	fmt.Println("in the outbox:", len(session.Outbox))
	// Output:
	// sent again: [3,"19223201",{}]
	// in the outbox: 0
}

// The caller of a queued CALL gives up before the CALL is on the wire, so
// the station never sees it.
func ExampleSession_Cancel() {
	session, err := ocppcore.Session{}.Enqueue(
		"19223201", "Reset", `[2,"19223201","Reset",{"type":"Soft"}]`,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err = session.Cancel("19223201")
	fmt.Println(len(session.Outbox), err)

	// It is gone, so a second Cancel finds nothing.
	_, err = session.Cancel("19223201")
	fmt.Println(errors.Is(err, ocppcore.ErrNoPendingCall))
	// Output:
	// 0 <nil>
	// true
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

// A station connects again. The newest connection wins: the core saves the
// new session, closes the old connection and reports the CALLs of the old
// one as failed. A late message of the old connection is dropped.
func ExampleSession_CheckConnection() {
	ctx := context.Background()

	first, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	var store ocppcore.MemoryStore

	older, err := connect("CS001", "conn-1", first).Enqueue(
		"19223201", "Reset", `[2,"19223201","Reset",{"type":"Soft"}]`,
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	older, _ = older.Flush(first)

	err = store.Save(ctx, older)
	if err != nil {
		fmt.Println(err)

		return
	}

	// The same station connects again; the identity ignores case.
	newer := connect("cs001", "conn-2", first.Add(time.Minute))

	replaced, err := store.Load(ctx, newer.Identity)
	if err != nil {
		fmt.Println(err)

		return
	}

	err = store.Save(ctx, newer)
	if err != nil {
		fmt.Println(err)

		return
	}

	fmt.Println("close:", replaced.ConnectionId)

	for _, call := range replaced.Unanswered() {
		fmt.Println("failed:", call.MessageId, call.Action)
	}

	// A frame of the old connection arrives late.
	current, err := store.Load(ctx, "CS001")
	if err != nil {
		fmt.Println(err)

		return
	}

	err = current.CheckConnection("conn-1")
	fmt.Println(errors.Is(err, ocppcore.ErrStaleConnection))
	// Output:
	// close: conn-1
	// failed: 19223201 Reset
	// true
}

// connect returns the empty session of a new connection, accepted at now.
func connect(identity, connectionId string, now time.Time) ocppcore.Session {
	return ocppcore.Session{
		Identity:     identity,
		ConnectionId: connectionId,
		Subprotocol:  "ocpp1.6",
		ConnectedAt:  now,
		Timeout:      ocppcore.ResponseTimeout,
		ToStation:    ocppcore.PendingCall{},
		FromStation:  nil,
		Outbox:       nil,
	}
}
