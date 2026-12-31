//go:build !unit && !integration

package engine_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/evcorehq/ocpp201j"
	"github.com/evcorehq/ocpp21j"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
)

// signed returns the signed message for a CALL or SEND of the version (Part 4,
// section 7.1).
func signed(t *testing.T, version, frame string) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ok(t, err)

	var message any

	if version == engine.OCPP201 {
		parsed, err := ocpp201j.Parse([]byte(frame))
		ok(t, err)

		call, isCall := parsed.(ocpp201j.Call)
		if !isCall {
			t.Fatalf("%s is no CALL", frame)
		}

		message, err = ocpp201j.Sign(
			call, ocpp201j.SignatureAlgorithmES256, key, nil,
		)
		ok(t, err)
	} else {
		parsed, err := ocpp21j.Parse([]byte(frame))
		ok(t, err)

		message, err = ocpp21j.Sign(
			parsed, ocpp21j.SignatureAlgorithmES256, key, nil,
		)
		ok(t, err)
	}

	text, err := json.Marshal(message)
	ok(t, err)

	return string(text)
}

// forEachSigned runs check for each version with signed messages.
func forEachSigned(
	t *testing.T,
	check func(t *testing.T, version protocol, rig rig),
) {
	t.Helper()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		if version.name != engine.OCPP16 {
			check(t, version, rig)
		}
	})
}

// "When a Charging Station or CSMS receives a signed message, it SHALL extract
// the encapsulated normal message. It SHALL process it normally" (Part 4,
// section 7.2). So the check of the serialNumber holds too (B01.FR.12).
func TestEngine_signedBoot(t *testing.T) {
	t.Parallel()

	forEachSigned(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		frame := signed(t, version.name, version.boot)

		message := rig.read(t, frame)
		if message.Action != "BootNotification" || !message.Known ||
			string(message.Frame) != frame {
			t.Errorf("message = %+v, want the normal one in %s", message, frame)
		}

		step := rig.receive(t, frame)
		if step.Fault != nil || step.Answer.Kind != engine.KindCallResult {
			t.Errorf(answerIs, step.Answer.Frame)
		}

		rig.certify(t, "SN-0002")
		wantError(t, rig.receive(t, frame).Fault, engine.ErrWrongSerialNumber)
	})
}

// A signed message that holds none gets FormatViolation.
func TestEngine_signedNothing(t *testing.T) {
	t.Parallel()

	forEachSigned(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		step := rig.receive(t, `[2,"1","Heartbeat-Signed",{}]`)
		if step.Answer.ErrorCode != "FormatViolation" {
			t.Errorf(answerIs, step.Answer.Frame)
		}

		wantError(t, rig.send(t, `[2,"2","ClearCache-Signed",{}]`),
			engine.ErrInvalidCall)
	})
}

// A password in a signed CALL opens the same change as in a normal one, and the
// signature goes on the wire.
func TestEngine_signedPassword(t *testing.T) {
	t.Parallel()

	forEachSigned(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		frame := signed(t, version.name,
			fmt.Sprintf(version.setKey, version.key))

		session, err := rig.engine.Send(
			t.Context(), rig.session, rig.read(t, frame),
		)
		ok(t, err)

		if !slices.ContainsFunc(session.Outbox,
			func(out ocppcore.Outgoing) bool { return out.Frame == frame },
		) {
			t.Errorf("outbox = %+v, want %s", session.Outbox, frame)
		}

		ok(t, rig.send(t, frame))
		rig.wantPasswords(t, oldPassword, newPassword)
		ok(t, rig.receive(t, version.keyAccepted).Fault)
		rig.wantPasswords(t, newPassword)
	})
}
