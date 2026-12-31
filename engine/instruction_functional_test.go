//go:build !unit && !integration

package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore/engine"
)

const (
	triggerID   = "trigger-1"
	afterAnswer = "after the answer"

	trigger = `[2,"trigger-1","TriggerMessage",` +
		`{"requestedMessage":"Heartbeat"}]`
	triggered = `[3,"trigger-1",{"status":"Accepted"}]`
	refused   = `[3,"trigger-1",{"status":"Rejected"}]`

	callTimeout = 30 * time.Second
)

// beat sends a Heartbeat and checks the kind of the answer: a CALLRESULT, or
// the CALLERROR for a message that the station may not send.
func (r *rig) beat(t *testing.T, messageID string, want engine.Kind) {
	t.Helper()

	step := r.receive(t, `[2,"`+messageID+`","Heartbeat",{}]`)
	ok(t, step.Fault)

	if step.Answer.Kind != want {
		t.Errorf("Heartbeat %s: Answer = %s, want kind %d", messageID,
			step.Answer.Frame, want)
	}
}

// A pending station "SHALL first send the TriggerMessage response, before
// sending the requested message" (OCPP 1.6, section 5.17; F06.FR.04 of OCPP
// 2.0.1 and 2.1).
func TestEngine_trigger(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()
		rig.stopDeciding()

		rig.receive(t, version.boot)
		ok(t, rig.send(t, trigger))
		rig.beat(t, "before the answer", engine.KindCallError)

		rig.receive(t, triggered)
		rig.beat(t, afterAnswer, engine.KindCallResult)
		rig.beat(t, "a second time", engine.KindCallError)

		again := strings.ReplaceAll(trigger, triggerID, "trigger-2")

		ok(t, rig.send(t, again))
		rig.receive(t, strings.ReplaceAll(refused, triggerID, "trigger-2"))
		rig.beat(t, "after the refusal", engine.KindCallError)
	})
}

// An answer that breaks the schema accepts nothing (OCPP 1.6, section 4.2;
// B02.FR.09 of OCPP 2.0.1 and 2.1).
func TestEngine_triggerInvalidAnswer(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()
		rig.stopDeciding()

		rig.receive(t, version.boot)

		for _, payload := range []string{
			`{"STATUS":"Accepted"}`,
			`{"status":"Accepted","other":1}`,
		} {
			ok(t, rig.send(t, trigger))
			rig.receive(t, `[3,"trigger-1",`+payload+`]`)
			rig.beat(t, "after a wrong answer", engine.KindCallError)
		}
	})
}

// The station does not know that the CSMS stopped waiting for its answer.
func TestEngine_triggerAcceptedLate(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()
		rig.stopDeciding()

		rig.receive(t, version.boot)
		ok(t, rig.send(t, trigger))

		rig.timeout(t)
		rig.receive(t, triggered)
		rig.beat(t, "after the late answer", engine.KindCallResult)
	})
}

// timeout ends the longest wait of the session.
func (r *rig) timeout(t *testing.T) {
	t.Helper()

	r.session, _ = r.session.Expire(time.Now().Add(callTimeout))
	if !r.session.ToStation.IsZero() {
		t.Fatal("the CALL is still in flight")
	}
}

// The CSMS answered Pending after the trigger went out. The station may still
// send the message of the trigger (B02.FR.09).
func TestEngine_triggerBeforePending(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()
		rig.stopDeciding()

		ok(t, rig.send(t, trigger))
		rig.receive(t, version.boot)
		rig.receive(t, triggered)
		rig.beat(t, afterAnswer, engine.KindCallResult)
		rig.beat(t, "a second time", engine.KindCallError)
	})
}

// No answer can belong to a trigger that never went out, so none lets the
// station send the message.
func TestEngine_Discard_trigger(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()
		rig.stopDeciding()

		rig.receive(t, version.boot)
		ok(t, rig.send(t, trigger))
		rig.timeout(t)
		ok(t, rig.engine.Discard(t.Context(), station, triggerID))
		rig.receive(t, triggered)
		rig.beat(t, afterAnswer, engine.KindCallError)
	})
}
