//go:build !unit && !integration

package engine_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evcorehq/ocpp16/dispatch"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
)

const (
	// first is the index of the first element of a list.
	first = 0

	stopID  = "stop-1"
	cacheID = "cache-1"
)

// A station of OCPP 2.0.1 and 2.1 that got its answer too late may send the
// CALL again with the same message ID (Part 4, section 4.1.4). OCPP 1.6 does
// not allow it (OCPP-J 1.6 section 4.1.4).
func TestEngine_Repeat(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		written, frames := rig.session.Flush(time.Now())
		written = written.Written(frames)

		session, err := rig.engine.Repeat(written, rig.read(t, version.boot))
		ok(t, err)

		want := oneChange
		if version.name == engine.OCPP16 {
			want = noChange
		}

		_, again := session.Flush(time.Now())
		if len(again) != want {
			t.Errorf("answers = %+v, want %d", again, want)
		}
	})
}

// The answer to a repeated CALL has the time of the repeat, because the station
// sets its clock by it: "The HeartbeatResponse message SHALL contain the
// current time of the CSMS" (G02.FR.03). The rest of the answer stays.
func TestEngine_Repeat_currentTime(t *testing.T) {
	t.Parallel()

	const old = "2020-01-01T00:00:00Z"

	for name, call := range map[string]string{
		engine.OCPP201: boot2, engine.OCPP21: `[2,"hb-1","Heartbeat",{}]`,
	} {
		rig := newRig(t, name)
		rig.receive(t, boot2)

		frame := string(rig.receive(t, call).Answer.Frame)
		sent := timeOf(t, frame)

		// The first answer is old.
		answer := &rig.session.Outbox[len(rig.session.Outbox)-oneChange]
		answer.Frame = strings.ReplaceAll(frame, sent, old)

		start := time.Now().Truncate(time.Second)
		session, err := rig.engine.Repeat(rig.session, rig.read(t, call))
		ok(t, err)

		again := session.Outbox[len(session.Outbox)-oneChange].Frame
		current := timeOf(t, again)

		repeated, err := time.Parse(time.RFC3339, current)
		ok(t, err)

		if repeated.Before(start) ||
			strings.ReplaceAll(again, current, sent) != frame {
			t.Errorf("%s: answer = %s, want the current time", name, again)
		}
	}
}

// timeOf returns the text of the currentTime in an answer.
func timeOf(t *testing.T, frame string) string {
	t.Helper()

	_, text, found := strings.Cut(frame, `"currentTime":"`)
	if !found {
		t.Fatalf(answerIs, frame)
	}

	text, _, _ = strings.Cut(text, `"`)

	return text
}

// An answer without a currentTime goes out again as it was: a CALLERROR and a
// StatusNotificationResponse.
func TestEngine_Repeat_sameAnswer(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)

	for _, call := range []string{
		`[2,"status-1","StatusNotification",{}]`,
		`[2,"status-2","StatusNotification",{"timestamp":` +
			`"2026-12-30T10:00:00Z","connectorStatus":"Available",` +
			`"evseId":1,"connectorId":1}]`,
	} {
		answer := rig.receive(t, call).Answer

		session, err := rig.engine.Repeat(rig.session, rig.read(t, call))
		ok(t, err)

		again := session.Outbox[len(session.Outbox)-oneChange].Frame
		if again != string(answer.Frame) {
			t.Errorf(answerIs, again)
		}
	}
}

func TestEngine_Repeat_unknownVersion(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	call := rig.read(t, boot2)
	rig.session.Subprotocol = "ocpp9"

	_, err := rig.engine.Repeat(rig.session, call)
	wantError(t, err, engine.ErrUnknownVersion)
}

// The registration status can change while a CALL of the CSMS waits. The
// station may then no longer get it (OCPP 1.6, section 4.2; OCPP 2.0.1 and 2.1,
// B02.FR.05).
func TestEngine_dropsQueuedCalls(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		stop := `[2,"stop-1","RequestStopTransaction",{"transactionId":"T1"}]`
		if version.name == engine.OCPP16 {
			stop = `[2,"stop-1","RemoteStopTransaction",{"transactionId":1}]`
		}

		// The first CALL is in flight, and the others wait behind it.
		ok(t, rig.send(t, clearCache))
		rig.queue(t, stop)
		rig.queue(t, strings.ReplaceAll(clearCache, messageID, cacheID))

		// Without a Decider the new status is Pending.
		rig.stopDeciding()

		step := rig.receive(t, version.boot)
		ok(t, step.Fault)
		wantDropped(t, step, stopID)

		// The CALL in flight and the ClearCache stay.
		calls := step.Session.Unanswered()
		kept := make([]string, noChange, len(calls))

		for _, call := range calls {
			kept = append(kept, call.MessageId)
		}

		if !slices.Equal(kept, []string{messageID, cacheID}) {
			t.Errorf("open CALLs = %q, want %q and %q", kept,
				messageID, cacheID)
		}
	})
}

// queue puts a CALL of the CSMS in the outbox, with stopID as its caller.
func (r *rig) queue(t *testing.T, frame string) {
	t.Helper()

	call := r.read(t, frame)
	call.Caller = stopID

	session, err := r.engine.Send(t.Context(), r.session, call)
	ok(t, err)

	r.session = session
}

// wantDropped checks that step dropped the CALL messageID and no other, because
// the station is not accepted.
func wantDropped(t *testing.T, step engine.Step, messageID string) {
	t.Helper()

	if len(step.Dropped) != oneChange {
		t.Fatalf("Dropped = %+v, want one CALL", step.Dropped)
	}

	dropped := step.Dropped[first]
	if dropped.Call.MessageId != messageID ||
		dropped.Call.Caller != messageID {
		t.Errorf("Dropped = %+v, want %q", dropped, messageID)
	}

	wantError(t, dropped.Err, engine.ErrNotAccepted)
}

// The CSMS triggers no BootNotification.req of a Charge Point that it accepted
// (OCPP 1.6 errata v4.0, item 3.40).
func TestEngine_Send_bootTriggered(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP16)
	rig.receive(t, boot16)

	err := rig.send(t, `[2,"1","TriggerMessage",`+
		`{"requestedMessage":"BootNotification"}]`)
	wantError(t, err, engine.ErrAlreadyAccepted)
	wantError(t, err, dispatch.ErrBootTriggered)

	if errors.Is(err, engine.ErrInvalidCall) {
		t.Errorf("error = %v, want no invalid CALL", err)
	}
}

// currentTime is the time of the answer, not the time when the message arrived
// (use case B01, G02, and OCPP 1.6 section 6.4).
func TestEngine_currentTime(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		start := time.Now().Truncate(time.Second)

		step, err := rig.engine.Receive(
			t.Context(), rig.session, rig.read(t, `[2,"2","Heartbeat",{}]`),
			start.Add(-time.Hour),
		)
		ok(t, err)

		_, text, _ := strings.Cut(string(step.Answer.Payload), `Time":"`)
		text, _, _ = strings.Cut(text, `"`)

		current, err := time.Parse(time.RFC3339, text)
		ok(t, err)

		if current.Before(start) {
			t.Errorf("currentTime = %s, want %s or later", current, start)
		}
	})
}

// A CALL that waits longer than the station does is still answered by the CSMS,
// so the repeat finds the answer in the outbox once.
func TestEngine_Repeat_waitingAnswer(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)

	session, err := rig.engine.Repeat(rig.session, rig.read(t, boot2))
	ok(t, err)

	var frames []ocppcore.Outgoing

	_, frames = session.Flush(time.Now())
	if len(frames) != oneChange {
		t.Errorf("answers = %+v, want one", frames)
	}
}

// The CSMS refuses a message with SecurityError for a reason that can pass: it
// has not accepted the station yet, or the serialNumber is wrong. So the Step
// does not name the message as taken, and the same message later is handled.
func TestEngine_Receive_afterSecurityError(t *testing.T) {
	t.Parallel()

	const event = `[2,"tx-1","TransactionEvent",{"eventType":"Started",` +
		`"timestamp":"2026-12-30T10:00:00Z","triggerReason":"CablePluggedIn",` +
		`"seqNo":0,"transactionInfo":{"transactionId":"T1"}}]`

	for _, version := range []string{engine.OCPP201, engine.OCPP21} {
		rig := newRig(t, version)
		deciding := rig.engine
		rig.stopDeciding()
		rig.receive(t, boot2)

		step := rig.receive(t, event)
		if step.Answer.ErrorCode != "SecurityError" || step.Taken != nil {
			t.Errorf("%s: answer %s, taken %v", version, step.Answer.Frame,
				step.Taken)
		}

		written, frames := rig.session.Flush(time.Now())
		rig.session = written.Written(frames)
		rig.engine = deciding
		rig.receive(t, boot2)

		answer := rig.receive(t, event).Answer
		if answer.Kind != engine.KindCallResult {
			t.Errorf(answerIs, answer.Frame)
		}
	}
}
