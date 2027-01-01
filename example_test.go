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

	var session ocppcore.Session

	session.Identity = "CS001"
	session.ConnectionId = "conn-1"
	session.Subprotocol = "ocpp1.6"

	// The frames come from the OCPP-J library of the version. The package
	// never reads them.
	session, err = session.Enqueue(
		ocppcore.Outgoing{
			MessageId: "19223201", Action: "Reset",
			Frame: `[2,"19223201","Reset",{"type":"Soft"}]`,
		},
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err = session.Enqueue(
		ocppcore.Outgoing{
			MessageId: "19223202", Action: "Reset",
			Frame: `[2,"19223202","Reset",{"type":"Hard"}]`,
		},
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
		ocppcore.Outgoing{
			MessageId: "csms-1", Action: "ClearCache",
			Frame: `[2,"csms-1","ClearCache",{}]`,
		},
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
		ocppcore.Outgoing{
			MessageId: "19223201", Action: "Reset",
			Frame: `[2,"19223201","Reset",{"type":"Soft"}]`,
		},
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

// The CALL waits behind another one until its caller gives up, so it may no
// longer go out. The caller hears it after the save: before that, another
// process can still send the CALL.
func ExampleSession_CancelLate() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err := ocppcore.Session{Identity: "CS001"}.Enqueue(
		ocppcore.Outgoing{
			MessageId: "19223201", Action: "Reset",
			Frame:    `[2,"19223201","Reset",{"type":"Soft"}]`,
			Deadline: now,
		},
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	session, late := session.CancelLate(now.Add(time.Second))
	session, sent := session.Flush(now.Add(time.Second))

	var store ocppcore.MemoryStore

	_, err = store.Save(context.Background(), session)
	if err != nil {
		fmt.Println(err)

		return
	}

	for _, call := range late {
		fmt.Println("not sent:", call.MessageId, call.Action)
	}

	fmt.Println("sent:", len(sent))
	// Output:
	// not sent: 19223201 Reset
	// sent: 0
}

// A CALL that gets no answer times out after ResponseTimeout.
func ExampleSession_Expire() {
	now, err := time.Parse(time.RFC3339, "2026-12-20T12:00:00Z")
	if err != nil {
		fmt.Println(err)

		return
	}

	session, err := ocppcore.Session{}.Enqueue(
		ocppcore.Outgoing{
			MessageId: "19223201", Action: "Reset",
			Frame: `[2,"19223201","Reset",{"type":"Soft"}]`,
		},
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

// Two processes load the same session. The second save finds that the session
// changed, so that process loads it again and repeats its work.
func ExampleSessionStore() {
	var (
		store   ocppcore.MemoryStore
		session ocppcore.Session
	)

	ctx := context.Background()
	session.Identity = "CS001"
	session.ConnectionId = "conn-1"

	first, err := store.Save(ctx, session)
	if err != nil {
		fmt.Println(err)

		return
	}

	second, err := store.Load(ctx, "cs001") // the case does not matter
	if err != nil {
		fmt.Println(err)

		return
	}

	_, err = store.Save(ctx, first)
	fmt.Println("first:", err)

	_, err = store.Save(ctx, second)
	fmt.Println("second must load again:", errors.Is(err, ocppcore.ErrConflict))
	// Output:
	// first: <nil>
	// second must load again: true
}

// The link delivers a CALL twice. The store knows the message ID from the
// first save, so the caller does not apply the CALL again.
func ExampleMemoryStore_Seen() {
	var (
		store   ocppcore.MemoryStore
		session ocppcore.Session
	)

	ctx := context.Background()
	session.Identity = "CS001"
	session.ConnectionId = "conn-1"

	key := ocppcore.MessageKey{
		Identity: "CS001", ConnectionId: "conn-1",
		Sender: ocppcore.StationToCSMS, MessageId: "19223201",
	}

	for range 2 {
		seen, err := store.Seen(ctx, key)
		if err != nil {
			fmt.Println(err)

			return
		}

		fmt.Println("seen:", seen)

		if seen {
			continue
		}

		session, err = store.Save(ctx, session, key)
		if err != nil {
			fmt.Println(err)

			return
		}
	}
	// Output:
	// seen: false
	// seen: true
}
