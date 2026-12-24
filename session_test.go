//go:build !functional && !integration

package ocppcore_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
)

func TestReceiveRecordsPendingCall(t *testing.T) {
	t.Parallel()

	session := receive(t, newSession(), messageIdA, start())
	want := []ocppcore.PendingCall{{
		MessageId: messageIdA,
		Action:    actionBoot,
		SentAt:    start(),
		Deadline:  start().Add(ocppcore.ResponseTimeout),
	}}

	if !slices.Equal(session.FromStation, want) {
		t.Errorf("FromStation = %+v, want %+v", session.FromStation, want)
	}
}

// The station SHOULD NOT send a second CALL before the first is answered,
// but the spec gives the receiver no rule, so the CSMS takes both (OCPP-J
// 1.6 section 4.1.1).
func TestReceiveSecondCallWhilePending(t *testing.T) {
	t.Parallel()

	session := receive(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start().Add(time.Second))

	got := idsOfCalls(session.FromStation)
	if want := []string{messageIdA, messageIdB}; !slices.Equal(got, want) {
		t.Errorf("FromStation = %v, want %v, oldest first", got, want)
	}
}

// CALLs from both parties may cross (OCPP-J 1.6 section 4.1.1, NOTE).
func TestReceiveWhileCSMSCallInFlight(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdA, start())

	if session.ToStation.MessageId != messageIdA ||
		len(session.FromStation) != one {
		t.Errorf("session = %+v, want one CALL in each direction", session)
	}
}

func TestReceiveErrors(t *testing.T) {
	t.Parallel()

	session := receive(t, newSession(), messageIdA, start())
	tests := map[string]struct {
		messageId string
		want      error
	}{
		"empty message ID": {messageId: "", want: ocppcore.ErrEmptyMessageId},
		// OCPP-J 1.6 section 4.1.4.
		"message ID pending": {
			messageId: messageIdA,
			want:      ocppcore.ErrDuplicateMessageId,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := session.Receive(test.messageId, actionBoot, start())
			wantError(t, err, test.want)

			if !reflect.DeepEqual(got, session) {
				t.Error("Receive changed the session on error")
			}
		})
	}
}

// Receive never changes the slice of the session it was called on.
func TestReceiveKeepsReceiver(t *testing.T) {
	t.Parallel()

	base := receive(t, newSession(), messageIdA, start())
	base.FromStation = slices.Grow(base.FromStation, two)

	first := receive(t, base, messageIdB, start())
	second := receive(t, base, messageIdC, start())

	wantFirst := []string{messageIdA, messageIdB}
	wantSecond := []string{messageIdA, messageIdC}

	if !slices.Equal(idsOfCalls(first.FromStation), wantFirst) ||
		!slices.Equal(idsOfCalls(second.FromStation), wantSecond) {
		t.Errorf("Receive shares memory: %+v, %+v", first, second)
	}
}

// A CALLRESULT carries the message ID of the CALL it answers (OCPP-J 1.6
// section 4.2.2).
func TestAnswerQueuesFrame(t *testing.T) {
	t.Parallel()

	session := receive(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start())

	got, call, err := session.Answer(messageIdA, specResult)
	wantNoError(t, err)

	if call.MessageId != messageIdA || call.Action != actionBoot ||
		call.SentAt != start() {
		t.Errorf("call = %+v, want %q at %v", call, messageIdA, start())
	}

	if !slices.Equal(idsOfCalls(got.FromStation), []string{messageIdB}) {
		t.Errorf("FromStation = %+v, want only %q", got.FromStation, messageIdB)
	}

	want := []ocppcore.Outgoing{{
		Call:      false,
		MessageId: messageIdA,
		Action:    "",
		Frame:     specResult,
	}}
	if !slices.Equal(got.Outbox, want) {
		t.Errorf("Outbox = %+v, want %+v", got.Outbox, want)
	}

	if len(session.FromStation) != two {
		t.Error("Answer changed the receiver")
	}
}

func TestAnswerNoPendingCall(t *testing.T) {
	t.Parallel()

	session := receive(t, newSession(), messageIdA, start())
	session = answer(t, session, messageIdA)

	for _, messageId := range []string{messageIdA, messageIdB, ""} {
		got, call, err := session.Answer(messageId, specResult)
		wantError(t, err, ocppcore.ErrNoPendingCall)

		if !reflect.DeepEqual(got, session) || !call.IsZero() {
			t.Errorf("Answer(%q) = %+v, %+v; want s, zero",
				messageId, got, call)
		}
	}
}

// A CSMS CALL waits in the outbox until the CALL before it is answered or
// timed out (OCPP-J 1.6 section 4.1.1).
func TestEnqueueSecondCallWaits(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = enqueue(t, session, messageIdB)

	session, sent := session.Flush(start())
	if sent != nil {
		t.Fatalf("Flush sent %v while a CALL is in flight", idsOf(sent))
	}

	session, _, err := session.Resolve(messageIdA)
	wantNoError(t, err)

	later := start().Add(time.Second)

	session, sent = session.Flush(later)
	if got := idsOf(sent); !slices.Equal(got, []string{messageIdB}) {
		t.Errorf("Flush after Resolve sent %v, want [%s]", got, messageIdB)
	}

	if session.ToStation.MessageId != messageIdB ||
		session.ToStation.SentAt != later {
		t.Errorf("ToStation = %+v, want %q sent at %v",
			session.ToStation, messageIdB, later)
	}
}

// Queued CALLs go out one at a time, in the order they were queued.
func TestEnqueueKeepsOrder(t *testing.T) {
	t.Parallel()

	session := newSession()
	for _, messageId := range []string{messageIdA, messageIdB, messageIdC} {
		session = enqueue(t, session, messageId)
	}

	got := make([]string, three)

	for index := range got {
		var err error

		session, _ = session.Flush(start())
		got[index] = session.ToStation.MessageId

		session, _, err = session.Resolve(got[index])
		wantNoError(t, err)
	}

	want := []string{messageIdA, messageIdB, messageIdC}
	if !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}

func TestEnqueueErrors(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = enqueue(t, session, messageIdB)
	tests := map[string]struct {
		messageId string
		want      error
	}{
		"empty message ID": {messageId: "", want: ocppcore.ErrEmptyMessageId},
		// OCPP-J 1.6 section 4.1.4.
		"message ID in flight": {
			messageId: messageIdA,
			want:      ocppcore.ErrDuplicateMessageId,
		},
		"message ID queued": {
			messageId: messageIdB,
			want:      ocppcore.ErrDuplicateMessageId,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := session.Enqueue(test.messageId, actionReset, specCall)
			wantError(t, err, test.want)

			if !reflect.DeepEqual(got, session) {
				t.Error("Enqueue changed the session on error")
			}
		})
	}
}

// An answer added before a CSMS CALL reaches the wire before it, and an
// answer never waits behind a CALL that cannot go yet.
func TestFlushOrder(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start())
	session = receive(t, session, messageIdC, start())
	session = answer(t, session, messageIdB)
	session = enqueue(t, session, messageIdB)
	session = answer(t, session, messageIdC)

	session, sent := session.Flush(start())

	answers := []string{messageIdB, messageIdC}
	if got := idsOf(sent); !slices.Equal(got, answers) {
		t.Fatalf("Flush with a CALL in flight sent %v, want the answers %v",
			got, answers)
	}

	session = session.Written(sent)

	isCall := func(out ocppcore.Outgoing) bool { return out.Call }
	if len(session.Outbox) != one ||
		!slices.ContainsFunc(session.Outbox, isCall) {
		t.Fatalf("Outbox = %+v, want the queued CALL", session.Outbox)
	}

	session, _, err := session.Resolve(messageIdA)
	wantNoError(t, err)

	session = enqueue(t, session, messageIdC)
	session = receive(t, session, messageIdA, start())
	session = answer(t, session, messageIdA)

	_, sent = session.Flush(start())

	got := idsOf(sent)
	if want := []string{messageIdB, messageIdA}; !slices.Equal(got, want) {
		t.Errorf("Flush sent %v, want %v: the first CALL, then the answer",
			got, want)
	}
}

func TestFlushEmpty(t *testing.T) {
	t.Parallel()

	session, sent := newSession().Flush(start())
	if sent != nil || !reflect.DeepEqual(session, newSession()) {
		t.Errorf("Flush = %+v, %v; want the session, nil", session, sent)
	}
}

// Resolve ignores the deadline: dropping a late CALL is Expire's job.
func TestResolveLateAnswer(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())

	got, call, err := session.Resolve(messageIdA)
	wantNoError(t, err)

	if call.MessageId != messageIdA || !got.ToStation.IsZero() {
		t.Errorf("Resolve = %+v, %+v; want the CALL ended", got, call)
	}
}

func TestResolveErrors(t *testing.T) {
	t.Parallel()

	for name, session := range map[string]ocppcore.Session{
		"nothing in flight": newSession(),
		"other message ID":  inFlight(t, newSession(), messageIdB, start()),
	} {
		got, call, err := session.Resolve(messageIdA)
		wantError(t, err, ocppcore.ErrNoPendingCall)

		if !reflect.DeepEqual(got, session) || !call.IsZero() {
			t.Errorf("%s: Resolve = %+v, %+v; want s, zero", name, got, call)
		}
	}
}

func TestExpire(t *testing.T) {
	t.Parallel()

	later := start().Add(time.Second)
	session := inFlight(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start())
	session = receive(t, session, messageIdC, later)

	got, expired := session.Expire(start().Add(ocppcore.ResponseTimeout))

	want := []string{messageIdA, messageIdB}
	if got := idsOfCalls(expired); !slices.Equal(got, want) {
		t.Errorf("expired = %v, want %v (CSMSToStation first)", got, want)
	}

	if !got.ToStation.IsZero() ||
		!slices.Equal(idsOfCalls(got.FromStation), []string{messageIdC}) {
		t.Errorf("session = %+v, want only %q pending", got, messageIdC)
	}

	// The station's CALL that timed out gets no answer.
	_, _, err := got.Answer(messageIdB, specResult)
	wantError(t, err, ocppcore.ErrNoPendingCall)
}

func TestExpireNothing(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start())

	got, expired := session.Expire(start())
	if expired != nil || !reflect.DeepEqual(got, session) {
		t.Errorf("Expire = %+v, %+v; want the session, nil", got, expired)
	}
}

// After a CALL times out, the next queued CALL can go (OCPP-J 1.6 section
// 4.1.1: "responded to or have timed out").
func TestExpireReleasesQueue(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = enqueue(t, session, messageIdB)

	deadline := start().Add(ocppcore.ResponseTimeout)
	session, _ = session.Expire(deadline)

	_, sent := session.Flush(deadline)
	if got := idsOf(sent); !slices.Equal(got, []string{messageIdB}) {
		t.Errorf("Flush after Expire sent %v, want [%s]", got, messageIdB)
	}
}

func TestDeadline(t *testing.T) {
	t.Parallel()

	if _, ok := newSession().Deadline(); ok {
		t.Error("Deadline with nothing pending = true, want false")
	}

	session := receive(t, newSession(), messageIdA, start().Add(time.Second))
	session = inFlight(t, session, messageIdB, start().Add(two*time.Second))
	session = receive(t, session, messageIdC, start())

	got, ok := session.Deadline()
	if want := start().Add(ocppcore.ResponseTimeout); !ok || got != want {
		t.Errorf("Deadline = %v, %v; want %v, true", got, ok, want)
	}
}

func TestPendingCallTimedOut(t *testing.T) {
	t.Parallel()

	var zero ocppcore.PendingCall
	if zero.TimedOut(start().Add(time.Hour)) {
		t.Error("the zero PendingCall timed out")
	}

	call := ocppcore.PendingCall{
		MessageId: messageIdA,
		Action:    actionReset,
		SentAt:    start(),
		Deadline:  start().Add(time.Second),
	}

	if call.TimedOut(start()) {
		t.Error("TimedOut before the deadline = true, want false")
	}

	if !call.TimedOut(call.Deadline) {
		t.Error("TimedOut at the deadline = false, want true")
	}
}

// The station's configured timeout replaces ResponseTimeout in both
// directions (OCPP 1.6 errata v4.0 item 3.82, MessageTimeout).
func TestSessionTimeout(t *testing.T) {
	t.Parallel()

	const timeout = 2 * time.Minute

	session := newSession()
	session.Timeout = timeout
	session = inFlight(t, session, messageIdA, start())
	session = receive(t, session, messageIdB, start())

	want := start().Add(timeout)
	for _, call := range append(session.FromStation, session.ToStation) {
		if call.Deadline != want {
			t.Errorf("Deadline of %q = %v, want %v",
				call.MessageId, call.Deadline, want)
		}
	}

	_, expired := session.Expire(start().Add(ocppcore.ResponseTimeout))
	if expired != nil {
		t.Errorf("expired at ResponseTimeout = %+v, want nil", expired)
	}
}

func TestSessionNegativeTimeout(t *testing.T) {
	t.Parallel()

	session := newSession()
	session.Timeout = -time.Second
	session = inFlight(t, session, messageIdA, start())

	want := start().Add(ocppcore.ResponseTimeout)
	if session.ToStation.Deadline != want {
		t.Errorf("Deadline = %v, want %v", session.ToStation.Deadline, want)
	}
}

// Late messages of a replaced connection are dropped (engine ADR 0013).
func TestCheckConnection(t *testing.T) {
	t.Parallel()

	session := newerSession()

	wantNoError(t, session.CheckConnection(connectionTwo))
	wantError(t, session.CheckConnection(connectionOne),
		ocppcore.ErrStaleConnection)
}

// When the connection closes, the CALL in flight and the queued CALLs of
// the CSMS will never be answered.
func TestUnanswered(t *testing.T) {
	t.Parallel()

	if calls := newSession().Unanswered(); calls != nil {
		t.Errorf("Unanswered of an empty session = %+v, want nil", calls)
	}

	session := inFlight(t, newSession(), messageIdA, start())
	session = enqueue(t, session, messageIdB)
	session = receive(t, session, messageIdC, start())
	session = answer(t, session, messageIdC)

	want := []ocppcore.PendingCall{
		session.ToStation,
		{
			MessageId: messageIdB,
			Action:    actionReset,
			SentAt:    time.Time{},
			Deadline:  time.Time{},
		},
	}
	if got := session.Unanswered(); !slices.Equal(got, want) {
		t.Errorf("Unanswered = %+v, want %+v", got, want)
	}
}
