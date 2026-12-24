//go:build !functional && !integration

package ocppcore_test

import (
	"reflect"
	"slices"
	"testing"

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
