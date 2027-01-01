//go:build !unit && !integration

package engine_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

// No station can answer a CALL that still waits in the outbox. Such an answer
// changes nothing, and the CALL goes out later.
func TestEngine_answerBeforeCall(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, each protocol, rig rig) {
		t.Helper()

		rig.receive(t, each.boot)
		rig.queue(t, fmt.Sprintf(each.setKey, each.key))

		step := rig.receive(t, each.keyAccepted)
		ok(t, step.Fault)
		rig.wantPasswords(t, oldPassword, newPassword)

		rig.session, _ = rig.session.Flush(time.Now())
		rig.receive(t, each.keyAccepted)
		rig.wantPasswords(t, newPassword)
	})
}

// The answer to a SetVariables that has no setVariableResult breaks the schema.
// It tells nothing about the password, also when it comes after the timeout. So
// the old one stays right (A01.FR.03), and the new one may be in use.
func TestEngine_invalidPasswordAnswerLate(t *testing.T) {
	t.Parallel()

	for _, version := range []string{engine.OCPP201, engine.OCPP21} {
		for _, status := range []string{accepted, "Rejected"} {
			t.Run(version+" "+status, func(t *testing.T) {
				t.Parallel()

				rig := newRig(t, version)
				rig.receive(t, boot2)
				ok(t, rig.send(t, fmt.Sprintf(setKey2, newPassword)))
				rig.timeout(t)

				rig.receive(t, `[3,"19223201",{"status":"`+status+`"}]`)
				rig.wantPasswords(t, oldPassword, newPassword)
			})
		}
	}
}

// halfStations is a registry whose second Update fails.
type halfStations struct {
	registry.Store

	updates *int
}

func (h halfStations) Update(
	ctx context.Context,
	identity string,
	change func(registry.Station) registry.Station,
) error {
	const failing = 2

	*h.updates++
	if *h.updates == failing {
		return errStore
	}

	//nolint:wrapcheck // The test compares the error.
	return h.Store.Update(ctx, identity, change)
}

// Another process can have sent the same CALL, so Send leaves its password open
// when the registry fails. The caller ends it once it knows that the CALL does
// not go out.
func TestEngine_Send_failsHalfway(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.engine = engine.New(memoryConfig(
		halfStations{Store: rig.stations, updates: new(int)},
	))
	rig.receive(t, boot2)

	err := rig.send(t, fmt.Sprintf(
		fmt.Sprintf(setProfile2, `"basicAuthPassword":"`+newPassword+`",`),
		ocppsecurity.ProfileTLSBasic,
	))
	wantError(t, err, errStore)
	rig.wantPasswords(t, oldPassword, newPassword)

	ok(t, rig.engine.Discard(t.Context(), station, messageID))
	rig.wantPasswords(t, oldPassword)
}
