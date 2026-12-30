//go:build !unit && !integration

package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore/engine"
)

const (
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
		rig.beat(t, "after the answer", engine.KindCallResult)
		rig.beat(t, "a second time", engine.KindCallError)

		again := strings.ReplaceAll(trigger, "trigger-1", "trigger-2")

		ok(t, rig.send(t, again))
		rig.receive(t, strings.ReplaceAll(refused, "trigger-1", "trigger-2"))
		rig.beat(t, "after the refusal", engine.KindCallError)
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

		// The longest wait of the session is over.
		rig.session, _ = rig.session.Expire(time.Now().Add(callTimeout))
		if !rig.session.ToStation.IsZero() {
			t.Fatal("the CALL is still in flight")
		}

		rig.receive(t, triggered)
		rig.beat(t, "after the late answer", engine.KindCallResult)
	})
}
