//go:build !unit && !integration

package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

const (
	slotPassword = "SLOT-1-PASSWORD-A"

	setBoth = `[2,"both","SetVariables",{"setVariableData":[` +
		`{"component":{"name":"SecurityCtrlr"},"variable":` +
		`{"name":"BasicAuthPassword"},"attributeValue":"WHOLE-STATION-PASS"},` +
		`{"component":{"name":"NetworkConfiguration","instance":"1"},` +
		`"variable":{"name":"BasicAuthPassword"},` +
		`"attributeValue":"SLOT-1-PASSWORD-B"}]}]`
	bothSet = `[3,"both",{"setVariableResult":[` +
		`{"component":{"name":"SecurityCtrlr"},"variable":` +
		`{"name":"BasicAuthPassword"},"attributeStatus":"Accepted"},` +
		`{"component":{"name":"NetworkConfiguration","instance":"1"},` +
		`"variable":{"name":"BasicAuthPassword"},"attributeStatus":%q}]}]`

	setSlot = `[2,%q,"SetVariables",{"setVariableData":[` +
		`{"component":{"name":"NetworkConfiguration","instance":"1"},` +
		`"variable":{"name":"BasicAuthPassword"},"attributeValue":%q}]}]`
	slotSet = `[3,%q,{"setVariableResult":[` +
		`{"component":{"name":"NetworkConfiguration","instance":"1"},` +
		`"variable":{"name":"BasicAuthPassword"},` +
		`"attributeStatus":"Accepted"}]}]`
)

// A station that refuses a new password of a network profile keeps the one that
// it accepted before: "the CSMS SHALL keep accepting the old credentials"
// (A01.FR.04, B09.FR.18). The password of SecurityCtrlr in the same CALL does
// not change that.
func TestEngine_refusedSlotKeepsItsPassword(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"Rejected", "RebootRequired"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()

			rig := newRig(t, engine.OCPP21)
			rig.receive(t, boot2)
			ok(t, rig.send(t, fmt.Sprintf(fmt.Sprintf(
				setProfile2, `"basicAuthPassword":"`+slotPassword+`",`,
			), ocppsecurity.ProfileBasic)))
			rig.receive(t, cleared)

			ok(t, rig.send(t, setBoth))
			rig.receive(t, fmt.Sprintf(bothSet, status))

			rig.connect(t, basic(slotPassword), nil)
		})
	}
}

// The same when the station connects with its new password before its answer
// comes. The change of that password is then gone.
func TestEngine_refusedSlotAfterConnect(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)
	ok(t, rig.send(t, fmt.Sprintf(setSlot, "slot", slotPassword)))
	rig.receive(t, fmt.Sprintf(slotSet, "slot"))

	ok(t, rig.send(t, setBoth))
	rig.connect(t, basic("WHOLE-STATION-PASS"), nil)
	rig.receive(t, fmt.Sprintf(bothSet, "RebootRequired"))

	rig.connect(t, basic(slotPassword), nil)
}

// The same when an older version stored the change, without its Action.
func TestEngine_refusedSlotWithoutAction(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)
	ok(t, rig.send(t, fmt.Sprintf(setSlot, "first", slotPassword)))
	rig.timeout(t)
	ok(t, rig.send(t, setBoth))
	ok(t, rig.stations.Update(t.Context(), station,
		func(stored registry.Station) registry.Station {
			for index := range stored.KeyChanges {
				stored.KeyChanges[index].Action = ""
			}

			return stored
		},
	))

	rig.connect(t, basic("WHOLE-STATION-PASS"), nil)
	rig.receive(t, fmt.Sprintf(bothSet, "NotSupportedAttributeType"))

	rig.connect(t, basic(slotPassword), nil)
}

// Passwords that the station accepted do not use up the limit of the ones that
// wait for its answer.
func TestEngine_acceptedSlotPasswordsEndOlder(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)

	const changes = 5
	for attempt := range changes {
		change := fmt.Sprintf("change-%d", attempt)

		err := rig.send(t, fmt.Sprintf(setSlot, change, numbered(attempt)))
		if err != nil {
			t.Fatalf("after %d accepted passwords: %v", attempt, err)
		}

		rig.receive(t, fmt.Sprintf(slotSet, change))
	}
}

// And the network profile without a password can still be changed.
func TestEngine_acceptedSlotPasswordsFreeProfile(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)

	const changes = 4
	for attempt := range changes {
		change := fmt.Sprintf("change-%d", attempt)
		ok(t, rig.send(t, fmt.Sprintf(setSlot, change, numbered(attempt))))
		rig.receive(t, fmt.Sprintf(slotSet, change))
	}

	err := rig.send(t, strings.ReplaceAll(fmt.Sprintf(
		fmt.Sprintf(setProfile2, ""), ocppsecurity.ProfileBasic,
	), messageID, "profile"))
	if err != nil {
		t.Errorf("SetNetworkProfile: %v", err)
	}
}

// A late answer with the payload of another Action tells nothing about the
// password (A01.FR.03 and A01.FR.04), so the change stays open.
func TestEngine_lateAnswerOfOtherAction(t *testing.T) {
	t.Parallel()

	const (
		refusedCall = `[3,"19223201",{"status":"Rejected"}]`
		refusedSlot = `[3,"19223201",{"setVariableResult":[` +
			`{"component":{"name":"NetworkConfiguration","instance":"1"},` +
			`"variable":{"name":"BasicAuthPassword"},` +
			`"attributeStatus":"Rejected"}]}]`
	)

	variable := fmt.Sprintf(setSlot, messageID, slotPassword)
	profile := fmt.Sprintf(fmt.Sprintf(
		setProfile2, `"basicAuthPassword":"`+slotPassword+`",`,
	), ocppsecurity.ProfileBasic)

	for name, test := range map[string]struct {
		call, answer string
		open         int
	}{
		"SetVariables":                  {variable, refusedSlot, none},
		"SetVariables, other form":      {variable, refusedCall, one},
		"SetNetworkProfile":             {profile, refusedCall, none},
		"SetNetworkProfile, other form": {profile, refusedSlot, one},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rig := newRig(t, engine.OCPP21)
			rig.receive(t, boot2)
			ok(t, rig.send(t, test.call))
			rig.timeout(t)
			rig.receive(t, test.answer)
			rig.wantKeyChanges(t, test.open)
		})
	}
}

// The same for the security profile of a SetNetworkProfile of OCPP 2.0.1.
func TestEngine_lateProfileAnswerOfOtherAction(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP201)
	rig.receive(t, boot2)
	ok(t, rig.send(t, fmt.Sprintf(
		fmt.Sprintf(setProfile2, `"ocppVersion":"OCPP20",`),
		ocppsecurity.ProfileTLSBasic,
	)))
	rig.timeout(t)
	rig.receive(t, fmt.Sprintf(keySet2, "Rejected"))
	rig.wantProfileChanges(t, one)
}

// A change that an older version stored has no Action. Its answer tells the
// Action then, and still ends it.
func TestEngine_lateAnswerWithoutAction(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)
	ok(t, rig.send(t, fmt.Sprintf(setSlot, messageID, slotPassword)))
	rig.timeout(t)

	ok(t, rig.stations.Update(t.Context(), station,
		func(known registry.Station) registry.Station {
			known.KeyChanges[none].Action = ""

			return known
		},
	))

	rig.receive(t, `[3,"19223201",{"status":"Rejected"}]`)
	rig.wantKeyChanges(t, none)
}

// wantKeyChanges checks how many changes of a password are open.
func (r *rig) wantKeyChanges(t *testing.T, want int) {
	t.Helper()

	known, err := r.stations.Station(t.Context(), station)
	ok(t, err)

	if len(known.KeyChanges) != want {
		t.Errorf("open passwords = %+v, want %d", known.KeyChanges, want)
	}
}

// A CALL that breaks two rules names both on one line: a user of the engine
// shows the first line to the CSMS.
func TestEngine_Send_namesEveryRule(t *testing.T) {
	t.Parallel()

	for _, version := range []string{engine.OCPP201, engine.OCPP21} {
		rig := newRig(t, version)
		rig.receive(t, boot2)

		err := rig.send(t, `[2,"19223201","SetChargingProfile",{"evseId":1,`+
			`"chargingProfile":{"id":1,"stackLevel":0,`+
			`"chargingProfilePurpose":"ChargingStationMaxProfile",`+
			`"chargingProfileKind":"Relative","chargingSchedule":[{"id":1,`+
			`"chargingRateUnit":"A","chargingSchedulePeriod":`+
			`[{"startPeriod":0,"limit":16}]}]}}]`)
		wantError(t, err, engine.ErrInvalidCall)

		text := err.Error()
		if strings.Contains(text, "\n") ||
			!strings.Contains(text, "K04.FR.03") ||
			!strings.Contains(text, "K01.FR.38") {
			t.Errorf("%s: %q, want both rules on one line", version, text)
		}
	}
}
