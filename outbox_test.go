//go:build !functional && !integration

package ocppcore_test

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
)

// An answer stays in the outbox until the caller reports that it wrote it.
// A process that stops between the save and the write loses no answer: the
// next Flush returns it again.
func TestFlushKeepsAnswerUntilWritten(t *testing.T) {
	t.Parallel()

	session := answer(
		t, receive(t, newSession(), messageIdA, start()), messageIdA,
	)

	session, sent := session.Flush(start())
	session, again := session.Flush(start())

	if want := []string{messageIdA}; !slices.Equal(idsOf(sent), want) ||
		!slices.Equal(idsOf(again), want) {
		t.Fatalf("Flush sent %v then %v, want %v twice",
			idsOf(sent), idsOf(again), want)
	}

	session = session.Written(again)
	if len(session.Outbox) != none {
		t.Errorf("Outbox after Written = %+v, want none", session.Outbox)
	}
}

// A CALL goes out once: a message ID must differ from all message IDs used
// before on the connection (OCPP-J 1.6 section 4.1.4).
func TestFlushSendsCallOnce(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())

	session, sent := session.Flush(start())
	if len(sent) != none || len(session.Outbox) != none {
		t.Errorf("second Flush sent %v, Outbox %v; want none",
			idsOf(sent), session.Outbox)
	}
}

// Written drops only the answers it is given: another answer and a queued
// CALL stay, in order, also when the CALL has the message ID of a written
// answer. Message IDs are unique per sender only (section 4.1.4).
func TestWrittenKeepsTheRest(t *testing.T) {
	t.Parallel()

	session := receive(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start())
	session = inFlight(t, session, messageIdC, start())
	session = answer(t, session, messageIdA)

	_, sent := session.Flush(start())

	session = enqueue(t, session, messageIdA)
	session = answer(t, session, messageIdB)

	before := slices.Clone(session.Outbox)
	got := session.Written(sent)

	want := slices.DeleteFunc(
		slices.Clone(before),
		func(out ocppcore.Outgoing) bool {
			return !out.Call && out.MessageId == messageIdA
		},
	)
	if len(want) != two || !slices.Equal(got.Outbox, want) {
		t.Errorf("Outbox = %+v, want the queued CALL and the answer %+v",
			got.Outbox, want)
	}

	if !slices.Equal(session.Outbox, before) {
		t.Errorf("Written changed its receiver: %+v", session.Outbox)
	}
}

// A station of OCPP 2.0.1 or 2.1 can send a CALL again with the same message
// ID, and then gets the same answer (Part 4 section 4.1.4).
func TestRepeat(t *testing.T) {
	t.Parallel()

	session := answer(
		t, receive(t, newSession(), messageIdA, start()), messageIdA,
	)

	// The answer still waits, so it goes out once.
	_, sent := session.Repeat(messageIdA).Flush(start())
	if len(sent) != one {
		t.Fatalf("Flush sent %v, want one answer", idsOf(sent))
	}

	written := session.Written(sent)
	repeated := written.Repeat(messageIdA)

	_, again := repeated.Flush(start())
	if !slices.Equal(again, sent) {
		t.Errorf("Flush sent %+v, want %+v again", again, sent)
	}

	if len(written.Outbox) != none {
		t.Errorf("Repeat changed its receiver: %+v", written.Outbox)
	}

	// Written twice, the answer is kept once.
	if got := repeated.Written(again); len(got.Sent) != one {
		t.Errorf("Sent = %+v, want one answer", got.Sent)
	}

	if got := written.Repeat(messageIdB); !reflect.DeepEqual(got, written) {
		t.Errorf("Repeat of an unknown CALL = %+v, want %+v", got, written)
	}
}

// The station sends a CALL again while the first answer still waits. It gets
// one answer, the newer one.
func TestAnswerReplacesWaitingAnswer(t *testing.T) {
	t.Parallel()

	session := answer(
		t, receive(t, newSession(), messageIdA, start()), messageIdA,
	)

	const newer = `[3,"19223201",{"status":"Accepted"}]`

	session, _, err := receive(t, session, messageIdA, start()).
		Answer(messageIdA, newer)
	wantNoError(t, err)

	_, sent := session.Flush(start())
	if len(sent) != one || sent[none].Frame != newer {
		t.Errorf("Flush sent %+v, want only %s", sent, newer)
	}
}

// A Session keeps the last answers only, so it does not grow.
func TestRepeatForgetsOldAnswers(t *testing.T) {
	t.Parallel()

	const (
		answers   = 18
		kept      = 16
		forgotten = "1"
		oldest    = "2"
	)

	session := newSession()

	for index := range answers {
		id := strconv.Itoa(index)
		session = answer(t, receive(t, session, id, start()), id)
		next, sent := session.Flush(start())
		session = next.Written(sent)
	}

	if got := idsOf(session.Sent); len(got) != kept || got[none] != oldest {
		t.Errorf("Sent = %v, want %d answers from %s on", got, kept, oldest)
	}

	for messageId, want := range map[string]int{forgotten: none, oldest: one} {
		_, sent := session.Repeat(messageId).Flush(start())
		if got := len(sent); got != want {
			t.Errorf("Repeat(%s) sent %d, want %d", messageId, got, want)
		}
	}
}

// Written of a CALL, or of nothing, changes nothing.
func TestWrittenIgnoresCalls(t *testing.T) {
	t.Parallel()

	session := enqueue(t, newSession(), messageIdA)

	for _, frames := range [][]ocppcore.Outgoing{nil, session.Outbox} {
		if got := session.Written(frames); !reflect.DeepEqual(got, session) {
			t.Errorf("Written(%v) = %+v, want %+v", frames, got, session)
		}
	}
}

// A canceled CALL never goes on the wire, and the next one takes its turn.
func TestCancelQueuedCall(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = enqueue(t, session, messageIdB)
	session = enqueue(t, session, messageIdC)
	before := slices.Clone(session.Outbox)

	got, err := session.Cancel(messageIdB)
	wantNoError(t, err)

	if !slices.Equal(session.Outbox, before) {
		t.Errorf("Cancel changed its receiver: %+v", session.Outbox)
	}

	got, _, err = got.Resolve(messageIdA)
	wantNoError(t, err)

	_, sent := got.Flush(start())
	if want := []string{messageIdC}; !slices.Equal(idsOf(sent), want) {
		t.Errorf("Flush sent %v, want %v", idsOf(sent), want)
	}
}

// Cancel refuses a CALL that is on the wire, because the station can still
// act on it, an unknown message ID, and the ID of an answer.
func TestCancelErrors(t *testing.T) {
	t.Parallel()

	session := inFlight(t, newSession(), messageIdA, start())
	session = receive(t, session, messageIdB, start())
	session = answer(t, session, messageIdB)

	for _, messageId := range []string{messageIdA, messageIdB, messageIdC, ""} {
		got, err := session.Cancel(messageId)
		wantError(t, err, ocppcore.ErrNoPendingCall)

		if !reflect.DeepEqual(got, session) {
			t.Errorf("Cancel(%q) = %+v, want %+v", messageId, got, session)
		}
	}
}

// enqueueUntil returns a new session with a CALL in the outbox of which the
// caller waits until deadline.
func enqueueUntil(
	t *testing.T,
	session ocppcore.Session,
	messageId string,
	deadline time.Time,
) ocppcore.Session {
	t.Helper()

	call := resetCall(messageId)
	call.Deadline = deadline

	next, err := session.Enqueue(call)
	wantNoError(t, err)

	return next
}

// A CALL of which the caller has gone never goes on the wire. The others keep
// their turn: every answer, a CALL in time, and a CALL without a deadline.
func TestCancelLate(t *testing.T) {
	t.Parallel()

	late := start().Add(time.Second)
	session := answer(t, receive(t, newSession(), messageIdA, start()),
		messageIdA)
	session = enqueueUntil(t, session, messageIdA, start())
	session = enqueueUntil(t, session, messageIdB, late)
	session = enqueueUntil(t, session, messageIdC, time.Time{})
	before := slices.Clone(session.Outbox)

	got, calls := session.CancelLate(late)

	wantCalls := []ocppcore.PendingCall{{
		MessageId: messageIdA, Action: actionReset, Caller: caller,
		SentAt: time.Time{}, Deadline: time.Time{},
	}}
	if !slices.Equal(calls, wantCalls) {
		t.Errorf("CancelLate = %+v, want %+v", calls, wantCalls)
	}

	want := slices.Delete(slices.Clone(before), one, two)
	if !slices.Equal(got.Outbox, want) {
		t.Errorf("Outbox = %+v, want %+v", got.Outbox, want)
	}

	if !slices.Equal(session.Outbox, before) {
		t.Errorf("CancelLate changed its receiver: %+v", session.Outbox)
	}
}

// A CALL is not late at its deadline.
func TestCancelLateInTime(t *testing.T) {
	t.Parallel()

	session := enqueueUntil(t, newSession(), messageIdA, start())

	got, calls := session.CancelLate(start())
	if calls != nil || !reflect.DeepEqual(got, session) {
		t.Errorf("CancelLate = %+v, %+v, want no change", got, calls)
	}
}
