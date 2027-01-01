//go:build !unit && !integration

package engine_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/evcorehq/ocpp16/chargepoint"
	dispatch16 "github.com/evcorehq/ocpp16/dispatch"
	memstore16 "github.com/evcorehq/ocpp16/memstore"
	chargingstation201 "github.com/evcorehq/ocpp201/chargingstation"
	memstore201 "github.com/evcorehq/ocpp201/memstore"
	store201 "github.com/evcorehq/ocpp201/store"
	"github.com/evcorehq/ocpp201j"
	chargingstation21 "github.com/evcorehq/ocpp21/chargingstation"
	memstore21 "github.com/evcorehq/ocpp21/memstore"
	store21 "github.com/evcorehq/ocpp21/store"
	"github.com/evcorehq/ocpp21j"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/internal/accepting"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

const (
	station    = "CS001"
	connection = "conn-1"
	messageID  = "19223201"
	// noReadableID is the message ID of a CALLERROR when the one of the CALL
	// cannot be read.
	noReadableID = "-1"
	serial       = "SN-0001"

	oldPassword = "0123456789ABCDEF"
	newPassword = "FEDCBA9876543210"
	// newKey is newPassword as an AuthorizationKey of OCPP 1.6.
	newKey = "46454443424139383736353433323130"

	boot16 = `[2,"19223201","BootNotification",{"chargePointVendor":"V",` +
		`"chargePointModel":"M"}]`
	boot2 = `[2,"19223201","BootNotification",{"reason":"PowerUp",` +
		`"chargingStation":{"model":"M","vendorName":"V",` +
		`"serialNumber":"SN-0001"}}]`

	setKey16 = `[2,"19223201","ChangeConfiguration",` +
		`{"key":"AuthorizationKey","value":%q}]`
	setKey2 = `[2,"19223201","SetVariables",{"setVariableData":[{` +
		`"component":{"name":"SecurityCtrlr"},"variable":` +
		`{"name":"BasicAuthPassword"},"attributeValue":%q}]}]`
	keySet2 = `[3,"19223201",{"setVariableResult":[{"component":` +
		`{"name":"SecurityCtrlr"},"variable":{"name":"BasicAuthPassword"},` +
		`"attributeStatus":%q}]}]`

	setProfile16 = `[2,"19223201","ChangeConfiguration",` +
		`{"key":"SecurityProfile","value":"%d"}]`
	setProfile2 = `[2,"19223201","SetNetworkProfile",` +
		`{"configurationSlot":1,"connectionData":{%s` +
		`"ocppTransport":"JSON","ocppCsmsUrl":"wss://csms.example",` +
		`"messageTimeout":30,"securityProfile":%%d,` +
		`"ocppInterface":"Wired0"}}]`

	clearCache = `[2,"19223201","ClearCache",{}]`
	cleared    = `[3,"19223201",{"status":"Accepted"}]`
	accepted   = "Accepted"

	none = 0
	one  = 1

	answerIs = "Answer = %s"
)

var errStore = errors.New("store is down")

// protocol is what the versions write in another way.
type protocol struct {
	name, boot               string
	setKey, key, keyAccepted string
	keyRejected, setProfile  string
}

func protocols() []protocol {
	return []protocol{
		{
			name: engine.OCPP16, boot: boot16,
			setKey: setKey16, key: newKey,
			keyAccepted: cleared,
			keyRejected: `[3,"19223201",{"status":"Rejected"}]`,
			setProfile:  setProfile16,
		},
		{
			name: engine.OCPP201, boot: boot2,
			setKey: setKey2, key: newPassword,
			keyAccepted: fmt.Sprintf(keySet2, accepted),
			keyRejected: fmt.Sprintf(keySet2, "Rejected"),
			setProfile: fmt.Sprintf(
				setProfile2, `"ocppVersion":"OCPP20",`,
			),
		},
		{
			name: engine.OCPP21, boot: boot2,
			setKey: setKey2, key: newPassword,
			keyAccepted: fmt.Sprintf(keySet2, accepted),
			keyRejected: fmt.Sprintf(keySet2, "Rejected"),
			setProfile:  fmt.Sprintf(setProfile2, ""),
		},
	}
}

// forEach runs check for each OCPP version, with an Engine that accepts
// every station.
func forEach(
	t *testing.T,
	check func(t *testing.T, version protocol, rig rig),
) {
	t.Helper()

	for _, version := range protocols() {
		t.Run(version.name, func(t *testing.T) {
			t.Parallel()

			check(t, version, newRig(t, version.name))
		})
	}
}

// rig is one station with an Engine whose stores are in memory.
type rig struct {
	engine   *engine.Engine
	stations *registry.Memory
	session  ocppcore.Session
}

func memoryConfig(stations registry.Store) engine.Config {
	return engine.Config{
		Stations:   stations,
		Store16:    memstore16.New(),
		Store201:   memstore201.New(),
		Store21:    memstore21.New(),
		Decider16:  accepting.Decider16{Decider: nil},
		Decider201: accepting.Decider201{Decider: nil},
		Decider21:  accepting.Decider21{Decider: nil},
	}
}

func newRig(t *testing.T, subprotocol string) rig {
	t.Helper()

	stations := new(registry.Memory)
	ok(t, stations.Create(
		t.Context(), registry.New(station).SetKey(hash(t, oldPassword)),
	))

	var session ocppcore.Session

	session.Identity = station
	session.ConnectionId = connection
	session.Subprotocol = subprotocol

	return rig{
		engine: engine.New(memoryConfig(stations)), stations: stations,
		session: session,
	}
}

// stopDeciding gives the Engine new stores and no Decider. The station then
// gets the status Pending for its next BootNotification.
func (r *rig) stopDeciding() {
	config := memoryConfig(r.stations)
	config.Decider16 = nil
	config.Decider201, config.Decider21 = nil, nil
	r.engine = engine.New(config)
}

func ok(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()

	if !errors.Is(got, want) {
		t.Errorf("error = %v, want %v", got, want)
	}
}

func hash(t *testing.T, password string) ocppsecurity.KeyHash {
	t.Helper()

	made, err := ocppsecurity.HashBasicAuthPassword(password)
	ok(t, err)

	return made
}

func (r *rig) read(t *testing.T, frame string) engine.Message {
	t.Helper()

	message, err := r.engine.Read(r.session.Subprotocol, []byte(frame))
	ok(t, err)

	return message
}

// receive handles a frame of the station and keeps the session.
func (r *rig) receive(t *testing.T, frame string) engine.Step {
	t.Helper()

	step, err := r.engine.Receive(
		t.Context(), r.session, r.read(t, frame), time.Now(),
	)
	ok(t, err)

	r.session = step.Session

	return step
}

// send sends a CALL of the CSMS and puts it on the wire.
func (r *rig) send(t *testing.T, frame string) error {
	t.Helper()

	session, err := r.engine.Send(t.Context(), r.session, r.read(t, frame))
	if err == nil {
		r.session, _ = session.Flush(time.Now())
	}

	return err //nolint:wrapcheck // the test compares it.
}

// admits reports whether the station may connect with password.
func (r *rig) admits(t *testing.T, password string) bool {
	t.Helper()

	current, err := r.stations.Station(t.Context(), station)
	ok(t, err)

	matches := func(key ocppsecurity.KeyHash) bool {
		return key.CheckBasic(basic(password), station) == nil
	}

	return matches(current.Key) || slices.ContainsFunc(current.KeyChanges,
		func(change registry.KeyChange) bool { return matches(change.Key) },
	)
}

// basic returns the HTTP Authorization header of the station.
func basic(password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString(
		[]byte(station+":"+password),
	)
}

// wantPasswords checks that the station can connect with want, out of the old
// and the new password.
func (r *rig) wantPasswords(t *testing.T, want ...string) {
	t.Helper()

	var got []string

	for _, password := range []string{oldPassword, newPassword} {
		if r.admits(t, password) {
			got = append(got, password)
		}
	}

	if !slices.Equal(got, want) {
		t.Errorf("passwords = %q, want %q", got, want)
	}
}

func TestEngine_versions(t *testing.T) {
	t.Parallel()

	got := engine.New(memoryConfig(nil)).Subprotocols()

	want := []string{engine.OCPP16, engine.OCPP201, engine.OCPP21}
	if !slices.Equal(got, want) {
		t.Errorf("Subprotocols = %q, want %q", got, want)
	}

	var none engine.Config

	empty := engine.New(none)
	if empty.Allows(engine.OCPP16, station) {
		t.Error("Allows = true for a version without a store")
	}

	var (
		session ocppcore.Session
		message engine.Message
	)

	_, readErr := empty.Read(engine.OCPP16, []byte(boot16))
	_, receiveErr := empty.Receive(t.Context(), session, message, time.Now())
	_, sendErr := empty.Send(t.Context(), session, message)

	for _, err := range []error{readErr, receiveErr, sendErr} {
		wantError(t, err, engine.ErrUnknownVersion)
	}
}

// OCPP 2.x allows no colon in an identity (Part 4, section 3.1.1).
func TestEngine_Allows(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		if !rig.engine.Allows(version.name, station) {
			t.Errorf("Allows(%q) = false", station)
		}

		want := version.name == engine.OCPP16
		if got := rig.engine.Allows(version.name, "a:b"); got != want {
			t.Errorf("Allows(a:b) = %t, want %t", got, want)
		}
	})
}

func TestEngine_Read_call(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		message := rig.read(t, version.boot)
		if message.Kind != engine.KindCall || message.ID != messageID ||
			message.Action != "BootNotification" || !message.Known {
			t.Errorf("Read = %+v", message)
		}
	})
}

// A CALL of the station gets its answer, which waits in the outbox.
func TestEngine_Receive_call(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		step := rig.receive(t, version.boot)
		ok(t, step.Fault)

		if !strings.Contains(string(step.Answer.Payload), accepted) {
			t.Errorf(answerIs, step.Answer.Frame)
		}

		_, ready := step.Session.Flush(time.Now())

		wantFrames := []ocppcore.Outgoing{{
			Call: false, MessageId: messageID, Action: "",
			Frame: string(step.Answer.Frame), Caller: "",
			Deadline: time.Time{},
		}}
		if !slices.Equal(ready, wantFrames) {
			t.Errorf("Flush = %+v, want the answer", ready)
		}

		want := ocppcore.MessageKey{
			Identity: station, ConnectionId: connection,
			Sender: ocppcore.StationToCSMS, MessageId: messageID,
		}
		if !slices.Equal(step.Taken, []ocppcore.MessageKey{want}) {
			t.Errorf("Taken = %+v, want %+v", step.Taken, want)
		}
	})
}

// A CALL that the version does not define gets a CALLERROR.
func TestEngine_Receive_unknownAction(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)
		message := rig.read(t, `[2,"2","Teleport",{}]`)

		if message.Known {
			t.Error("Known = true for Teleport")
		}

		step := rig.receive(t, `[2,"2","Teleport",{}]`)
		if step.Answer.Kind != engine.KindCallError ||
			step.Answer.ErrorCode != "NotImplemented" ||
			step.Answer.ErrorDescription == "" || step.Fault != nil {
			t.Errorf("Answer = %+v, %v", step.Answer, step.Fault)
		}
	})
}

// The same message ID twice while the first CALL is pending changes nothing.
func TestEngine_Receive_twice(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		session, err := rig.session.Receive(
			messageID, "Heartbeat", time.Now(),
		)
		ok(t, err)

		_, err = rig.engine.Receive(
			t.Context(), session, rig.read(t, version.boot), time.Now(),
		)
		wantError(t, err, ocppcore.ErrDuplicateMessageId)
	})
}

func TestEngine_Read_ignored(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		_, err := rig.engine.Read(version.name, []byte(`[9,"1",{}]`))
		wantError(t, err, engine.ErrIgnored)
	})
}

// wantMalformed checks that frame is refused with reply.
func (r *rig) wantMalformed(t *testing.T, frame, reply string) {
	t.Helper()

	_, err := r.engine.Read(r.session.Subprotocol, []byte(frame))

	fault, isMalformed := errors.AsType[*engine.MalformedError](err)
	if !isMalformed {
		t.Fatalf("Read(%s) = %v, want a MalformedError", frame, err)
	}

	if got := string(fault.Reply); got != reply {
		t.Errorf("%s: reply to %s = %s, want %s",
			r.session.Subprotocol, frame, got, reply)
	}

	if !strings.Contains(err.Error(), fault.Unwrap().Error()) {
		t.Errorf("%q does not name its cause", err)
	}
}

func TestEngine_Read_malformed(t *testing.T) {
	t.Parallel()

	const (
		badCall    = `[2,"19223201","Heartbeat"]`
		noID       = `[2]`
		badResult  = `[3,"19223201"]`
		badError   = `[4,"19223201"]`
		notJSON    = `{`
		emptyID    = `[2,"","Heartbeat",{}]`
		noResultID = `[3,"",{}]`
		// badPayload is a CALL of which only the Payload is wrong.
		badPayload = `[2,"19223201","Heartbeat",[]]`
		// halfPair has a Payload with one half of a surrogate pair.
		halfPair = `[2,"19223201","DataTransfer",{"vendorId":"\ud83d"}]`
	)

	rpc := func(id string) string {
		return `[4,"` + id + `","RpcFrameworkError","",{}]`
	}

	// OCPP-J 1.6 section 4.2.3; OCPP 2.0.1 and 2.1 Part 4, section 4.3.
	formation := `[4,"19223201","FormationViolation","",{}]`
	format := `[4,"19223201","FormatViolation","",{}]`

	for version, replies := range map[string]map[string]string{
		engine.OCPP16: {
			badCall: formation, badPayload: formation, halfPair: formation,
			noID: "", badResult: "", badError: "", notJSON: "",
			emptyID: "", noResultID: "",
		},
		engine.OCPP201: {
			badCall: rpc(messageID), noID: rpc(noReadableID),
			badPayload: format, halfPair: format,
			emptyID:    rpc(noReadableID),
			noResultID: "",
			badResult:  "", badError: "", notJSON: "",
		},
		engine.OCPP21: {
			badCall: rpc(messageID), noID: rpc(noReadableID),
			badPayload: format, halfPair: format,
			emptyID:    rpc(noReadableID),
			noResultID: "",
			badResult:  `[5,"19223201","RpcFrameworkError","",{}]`,
			badError:   "", notJSON: "",
		},
	} {
		rig := newRig(t, version)

		for frame, want := range replies {
			rig.wantMalformed(t, frame, want)
		}
	}
}

// A malformed answer names the CALL of the CSMS that gets no other answer.
func TestEngine_Read_malformedAnswer(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		for frame, want := range map[string]string{
			`[3,"19223201"]`:                   messageID,
			`[3,"19223201",{"data":"\ud83d"}]`: messageID,
			`[4,"19223201"]`:                   messageID,
			`[2,"19223201","Heartbeat"]`:       "",
			`[3]`:                              "",
			`{`:                                "",
		} {
			_, err := rig.engine.Read(version.name, []byte(frame))

			fault, isMalformed := errors.AsType[*engine.MalformedError](err)
			if !isMalformed || fault.AnswerTo != want {
				t.Errorf("Read(%s) = %+v, want AnswerTo %q", frame, fault, want)
			}
		}
	})
}

// An answer ends the CALL of the CSMS that has its message ID, and no other.
func TestEngine_Receive_answer(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)
		ok(t, rig.send(t, clearCache))

		late := rig.receive(t, `[3,"other",{"status":"Accepted"}]`)
		if !late.Answered.IsZero() || late.Session.ToStation.IsZero() {
			t.Errorf("an unknown answer ended %+v", late.Answered)
		}

		step := rig.receive(t, cleared)
		if step.Answered.Action != "ClearCache" || step.Refusal != nil ||
			step.Fault != nil {
			t.Errorf("Step = %+v", step)
		}
	})
}

// Both passwords work until the station answers (use case A01).
func TestEngine_password(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		change := fmt.Sprintf(version.setKey, version.key)

		ok(t, rig.send(t, change))
		rig.wantPasswords(t, oldPassword, newPassword)
		ok(t, rig.receive(t, version.keyRejected).Fault)
		rig.wantPasswords(t, oldPassword)

		ok(t, rig.send(t, change))
		ok(t, rig.receive(t, version.keyAccepted).Fault)
		rig.wantPasswords(t, newPassword)
	})
}

// "When a Charging Station or CSMS responds to this SetVariablesRequest with
// status Accepted" the old password is no longer right (A01.FR.03), also when
// the CSMS no longer waits for the answer.
func TestEngine_passwordAnsweredLate(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		change := fmt.Sprintf(version.setKey, version.key)

		ok(t, rig.send(t, change))
		rig.timeout(t)
		ok(t, rig.receive(t, version.keyRejected).Fault)
		rig.wantPasswords(t, oldPassword)

		ok(t, rig.send(t, change))
		rig.timeout(t)
		ok(t, rig.receive(t, version.keyAccepted).Fault)
		rig.wantPasswords(t, newPassword)
	})
}

// A password that never went out to the station opens nothing for good.
func TestEngine_Discard(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)
		ok(t, rig.send(t, fmt.Sprintf(version.setKey, version.key)))
		rig.wantPasswords(t, oldPassword, newPassword)

		ok(t, rig.engine.Discard(t.Context(), station, "other"))
		rig.wantPasswords(t, oldPassword, newPassword)

		ok(t, rig.engine.Discard(t.Context(), station, messageID))
		rig.wantPasswords(t, oldPassword)

		ok(t, rig.engine.Discard(t.Context(), "CS002", messageID))
	})
}

// A change of the profile stays open until the station connects with it. No
// station gets profile 3 before the CSMS knows its certificate.
func TestEngine_securityProfile(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		err := rig.send(t, fmt.Sprintf(
			version.setProfile, ocppsecurity.ProfileTLSClientCertificate,
		))
		wantError(t, err, engine.ErrInvalidCall)

		ok(t, rig.send(t, fmt.Sprintf(
			version.setProfile, ocppsecurity.ProfileTLSBasic,
		)))
		ok(t, rig.receive(t, cleared).Fault)

		current, err := rig.stations.Station(t.Context(), station)
		ok(t, err)

		if len(current.ProfileChanges) != one ||
			current.SecurityProfile != ocppsecurity.ProfileNone {
			t.Errorf("station = %+v, want an open change", current)
		}
	})
}

// A CALL with the security profile that the station has opens no change: a
// network profile of OCPP 2.0.1 and 2.1 can hold it. A CALL with a lower one
// does not go out, because the station could not connect with it (A05.FR.07,
// and A05.FR.09 of OCPP 1.6).
func TestEngine_noHigherSecurityProfile(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		ok(t, rig.stations.Update(t.Context(), station,
			func(current registry.Station) registry.Station {
				return current.SetProfile(ocppsecurity.ProfileTLSBasic)
			}))
		rig.receive(t, version.boot)

		err := rig.send(t, fmt.Sprintf(
			version.setProfile, ocppsecurity.ProfileTLSBasic,
		))
		ok(t, err)
		rig.receive(t, cleared)

		wantError(t, rig.send(t, fmt.Sprintf(
			version.setProfile, ocppsecurity.ProfileBasic,
		)), engine.ErrInvalidCall)

		current, err := rig.stations.Station(t.Context(), station)
		ok(t, err)

		if len(current.ProfileChanges) != none {
			t.Errorf("changes = %+v, want none", current.ProfileChanges)
		}
	})
}

// The station of OCPP 2.1 rejects the SecurityProfile of one network profile.
func TestEngine_rejectedSecurityProfile(t *testing.T) {
	t.Parallel()

	const variable = `"component":{"name":"NetworkConfiguration",` +
		`"instance":"1"},"variable":{"name":"SecurityProfile"}`

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)
	ok(t, rig.send(t, `[2,"19223201","SetVariables",{"setVariableData":[{`+
		variable+`,"attributeValue":"2"}]}]`))
	rig.wantProfileChanges(t, one)

	rig.receive(t, `[3,"19223201",{"setVariableResult":[{`+
		variable+`,"attributeStatus":"Rejected"}]}]`)
	rig.wantProfileChanges(t, none)
}

func (r *rig) wantProfileChanges(t *testing.T, want int) {
	t.Helper()

	current, err := r.stations.Station(t.Context(), station)
	ok(t, err)

	if len(current.ProfileChanges) != want {
		t.Errorf("changes = %+v, want %d", current.ProfileChanges, want)
	}
}

// A network profile of OCPP 2.1 can hold a new password too. When Send refuses
// its security profile, the password does not stay open.
func TestEngine_refusedProfileOpensNoPassword(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)

	call := fmt.Sprintf(
		setProfile2, `"basicAuthPassword":"`+newPassword+`",`,
	)
	err := rig.send(t, fmt.Sprintf(
		call, ocppsecurity.ProfileTLSClientCertificate,
	))
	wantError(t, err, engine.ErrInvalidCall)
	rig.wantPasswords(t, oldPassword)
}

// The caller of Read can use its buffer again.
func TestEngine_Read_copiesFrame(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		buffer := []byte(clearCache)
		message, err := rig.engine.Read(version.name, buffer)
		ok(t, err)
		clear(buffer)

		if string(message.Frame) != clearCache {
			t.Errorf("Frame = %q, want %q", message.Frame, clearCache)
		}
	})
}

// A CALL that Send refuses changes no session.
func TestEngine_Send_refuses(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)
		before := len(rig.session.Outbox)

		wantError(t, rig.send(t, fmt.Sprintf(version.setKey, "short")),
			engine.ErrInvalidCall)
		wantError(t, rig.send(t, cleared), engine.ErrNotCall)

		// A Reset needs its type, and the CSMS sends no Heartbeat.
		for _, frame := range []string{
			`[2,"1","Reset",{}]`, `[2,"1","Heartbeat",{}]`,
		} {
			wantError(t, rig.send(t, frame), engine.ErrInvalidCall)
		}

		ok(t, rig.send(t, clearCache))
		wantError(t, rig.send(t, clearCache), ocppcore.ErrDuplicateMessageId)

		if len(rig.session.Outbox) != before {
			t.Errorf("Outbox = %+v", rig.session.Outbox)
		}
	})
}

// The CSMS of OCPP 2.0.1 and 2.1 must say which profiles to clear (K10.FR.02).
// In OCPP 1.6 an empty request clears them all (section 5.5, errata v4.0).
func TestEngine_Send_clearChargingProfile(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		err := rig.send(t, `[2,"19223202","ClearChargingProfile",{}]`)
		if version.name == engine.OCPP16 {
			ok(t, err)
		} else {
			wantError(t, err, engine.ErrInvalidCall)
		}
	})
}

// "TxProfile SHALL only be set at Charge Point ConnectorId >0." (OCPP 1.6,
// section 3.13.1).
func TestEngine_Send_chargingProfile16(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP16)
	rig.receive(t, boot16)

	wantError(t, rig.send(t, `[2,"1","SetChargingProfile",{"connectorId":0,`+
		`"csChargingProfiles":{"chargingProfileId":1,"stackLevel":0,`+
		`"chargingProfilePurpose":"TxProfile","transactionId":1,`+
		`"chargingProfileKind":"Relative","chargingSchedule":{`+
		`"chargingRateUnit":"A","chargingSchedulePeriod":`+
		`[{"startPeriod":0,"limit":16}]}}}]`), engine.ErrInvalidCall)
}

// A SetNetworkProfile without a password takes the one of the slot away: the
// station uses the password of SecurityCtrlr there (B09.FR.01, B09.FR.16).
func TestEngine_slotWithoutPassword(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)

	for _, field := range []string{
		`"basicAuthPassword":"` + newPassword + `",`, "",
	} {
		ok(t, rig.send(t, fmt.Sprintf(
			fmt.Sprintf(setProfile2, field), ocppsecurity.ProfileBasic,
		)))
		rig.receive(t, cleared)
	}

	rig.connect(t, basic(oldPassword), nil)
	rig.connect(t, basic(newPassword), registry.ErrRefused)
}

// connect checks a connection request, and saves the station that it gives.
func (r *rig) connect(t *testing.T, authorization string, want error) {
	t.Helper()

	known, err := r.stations.Station(t.Context(), station)
	ok(t, err)

	admitted, err := known.SetProfile(ocppsecurity.ProfileBasic).Admit(
		registry.Request{
			Identity: station, Authorization: authorization,
			Certificate: nil, TLS: false,
		},
	)
	wantError(t, err, want)

	if err == nil {
		ok(t, r.stations.Update(t.Context(), station,
			func(registry.Station) registry.Station { return admitted },
		))
	}
}

// The station can have stored any of the passwords that it did not answer
// (A01.FR.03). So the CSMS sends no more of them, and ends none.
func TestEngine_Send_tooManyPasswords(t *testing.T) {
	t.Parallel()

	const (
		limit = 4
		tried = limit + 1
	)

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		for attempt := range limit {
			ok(t, rig.sendPassword(t, version, attempt))
		}

		before := rig.session.Outbox
		wantError(t, rig.sendPassword(t, version, limit),
			engine.ErrTooManyPasswords)

		if !slices.Equal(rig.session.Outbox, before) {
			t.Errorf("Outbox = %+v, want %+v", rig.session.Outbox, before)
		}

		if got := rig.countAdmitted(t, tried); got != limit {
			t.Errorf("the station can use %d passwords, want %d", got, limit)
		}
	})
}

// countAdmitted returns how many of the first numbered passwords the station
// can connect with.
func (r *rig) countAdmitted(t *testing.T, attempts int) int {
	t.Helper()

	var admitted int

	for attempt := range attempts {
		if r.admits(t, numbered(attempt)) {
			admitted++
		}
	}

	return admitted
}

// numbered returns a password for each attempt.
func numbered(attempt int) string {
	return fmt.Sprintf("password-%07d", attempt)
}

// sendPassword sends the numbered password in a CALL of its own.
func (r *rig) sendPassword(
	t *testing.T,
	version protocol,
	attempt int,
) error {
	t.Helper()

	password := numbered(attempt)
	if version.name == engine.OCPP16 {
		password = hex.EncodeToString([]byte(password))
	}

	return r.send(t, strings.ReplaceAll(
		fmt.Sprintf(version.setKey, password),
		"19223201", "change-"+strconv.Itoa(attempt),
	))
}

// Who waits for an answer is known when the answer comes, and until when the
// caller waits stays with the CALL.
func TestEngine_Send_keepsCaller(t *testing.T) {
	t.Parallel()

	const caller = "instance-1"

	deadline := time.Now().Add(time.Minute)

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		call, err := rig.engine.Read(version.name, []byte(clearCache))
		ok(t, err)

		call.Caller, call.Deadline = caller, deadline

		sent, err := rig.engine.Send(t.Context(), rig.session, call)
		ok(t, err)

		_, late := sent.CancelLate(deadline.Add(time.Second))
		if len(late) != len(sent.Outbox) {
			t.Errorf("CancelLate = %+v, want the CALL", late)
		}

		sent, _ = sent.Flush(time.Now())

		answer, err := rig.engine.Read(version.name, []byte(cleared))
		ok(t, err)

		step, err := rig.engine.Receive(t.Context(), sent, answer, time.Now())
		ok(t, err)

		if step.Answered.Caller != caller {
			t.Errorf("Caller = %q, want %q", step.Answered.Caller, caller)
		}
	})
}

// The CSMS may not send every CALL to a station that it has not accepted
// (OCPP 1.6, section 4.2; OCPP 2.0.1 and 2.1, B02.FR.05).
func TestEngine_Send_notAccepted(t *testing.T) {
	t.Parallel()

	for _, version := range protocols() {
		rig := newRig(t, version.name)
		rig.stopDeciding()
		rig.receive(t, version.boot)

		stop := `[2,"1","RequestStopTransaction",{"transactionId":"T1"}]`
		if version.name == engine.OCPP16 {
			stop = `[2,"1","RemoteStopTransaction",{"transactionId":1}]`
		}

		wantError(t, rig.send(t, stop), engine.ErrNotAccepted)
	}
}

// A station that left the registry has no credentials to change.
func TestEngine_unknownStation(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)

		change := fmt.Sprintf(version.setKey, version.key)

		ok(t, rig.send(t, change))
		ok(t, rig.stations.Delete(t.Context(), station))
		ok(t, rig.receive(t, version.keyAccepted).Fault)
		wantError(t, rig.send(t, change), registry.ErrUnknownStation)
		wantError(t, rig.send(t, fmt.Sprintf(
			version.setProfile, ocppsecurity.ProfileTLSBasic,
		)),
			registry.ErrUnknownStation)
	})
}

// certify puts the station in security profile 3 with a certificate for the
// serial number.
func (r *rig) certify(t *testing.T, serialNumber string) {
	t.Helper()

	ok(t, r.stations.Update(t.Context(), station,
		func(current registry.Station) registry.Station {
			return current.
				SetProfile(ocppsecurity.ProfileTLSClientCertificate).
				SetCertificateSubject(ocppsecurity.StationSubject{
					SerialNumber: serialNumber, OrganizationName: "CPO",
				})
		},
	))
}

// In security profile 3 a serialNumber must be the one of the certificate (OCPP
// 2.0.1 and 2.1, B01.FR.11 and B01.FR.12). A station may send none: the field
// is optional.
func TestEngine_serialNumber(t *testing.T) {
	t.Parallel()

	for _, version := range []string{engine.OCPP201, engine.OCPP21} {
		rig := newRig(t, version)

		rig.certify(t, serial)
		ok(t, rig.receive(t, boot2).Fault)

		rig.certify(t, "SN-0002")

		step := rig.receive(t, boot2)
		wantError(t, step.Fault, engine.ErrWrongSerialNumber)

		if step.Answer.ErrorCode != "SecurityError" {
			t.Errorf(answerIs, step.Answer.Frame)
		}

		wantError(t, rig.receive(t, strings.ReplaceAll(
			boot2, serial, "",
		)).Fault, engine.ErrWrongSerialNumber)

		step = rig.receive(t, strings.ReplaceAll(
			boot2, `,"serialNumber":"SN-0001"`, "",
		))
		if step.Fault != nil || step.Answer.Kind != engine.KindCallResult {
			t.Errorf(answerIs, step.Answer.Frame)
		}

		ok(t, rig.stations.Delete(t.Context(), station))

		_, err := rig.engine.Receive(
			t.Context(), rig.session, rig.read(t, boot2), time.Now(),
		)
		wantError(t, err, registry.ErrUnknownStation)
	}
}

// A malformed payload gets the CALLERROR of the version, also in a
// BootNotification.
func TestEngine_badPayload(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, _ protocol, rig rig) {
		t.Helper()

		step := rig.receive(t, `[2,"1","BootNotification",{}]`)
		if step.Answer.Kind != engine.KindCallError || step.Fault != nil {
			t.Errorf("Answer = %s, %v", step.Answer.Frame, step.Fault)
		}
	})
}

// A message belongs to the version that read it.
func TestEngine_otherVersion(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		other := engine.OCPP16
		if version.name == other {
			other = engine.OCPP21
		}

		read := func(frame string) engine.Message {
			message, err := rig.engine.Read(other, []byte(frame))
			ok(t, err)

			return message
		}

		inFlight, err := rig.session.Enqueue(ocppcore.Outgoing{
			Call: true, MessageId: messageID, Action: "Reset", Frame: "",
			Caller: "", Deadline: time.Time{},
		})
		ok(t, err)

		inFlight, _ = inFlight.Flush(time.Now())

		var none engine.Message

		send := none
		send.Kind = engine.KindSend

		for _, message := range []engine.Message{
			none, send, read(clearCache), read(cleared),
		} {
			_, err := rig.engine.Receive(
				t.Context(), inFlight, message, time.Now(),
			)
			wantError(t, err, engine.ErrNotRead)
		}

		_, err = rig.engine.Send(t.Context(), rig.session, read(clearCache))
		wantError(t, err, engine.ErrNotRead)
	})
}

// The station gets no answer of a SEND, also when the CSMS drops it (OCPP 2.1
// Part 4, section 4.2.4).
func TestEngine_send21(t *testing.T) {
	t.Parallel()

	const stream = `[6,"%s","NotifyPeriodicEventStream",{"id":1,"pending":0,` +
		`"basetime":"2026-12-25T10:00:00Z","data":[{"t":0,"v":"1"}]}]`

	rig := newRig(t, engine.OCPP21)

	rig.receive(t, boot2)

	other := rig.receive(t, `[6,"s1","Heartbeat",{}]`)
	wantError(t, other.Fault, engine.ErrDropped)

	broken := rig.receive(t, `[6,"s2","NotifyPeriodicEventStream",{}]`)
	wantError(t, broken.Fault, engine.ErrDropped)

	for _, frame := range []string{
		fmt.Sprintf(stream, "s3"),
		signed(t, engine.OCPP21, fmt.Sprintf(stream, "s4")),
	} {
		step := rig.receive(t, frame)
		ok(t, step.Fault)

		if step.Taken == nil || step.Answer.Frame != nil {
			t.Errorf("Step = %+v, want a key and no answer", step)
		}
	}
}

// A CALLRESULT that breaks the spec gets a CALLRESULTERROR (OCPP 2.1 Part 2,
// Generic Requirements, FR.06). A CALLRESULTERROR gets nothing.
func TestEngine_resultError21(t *testing.T) {
	t.Parallel()

	rig := newRig(t, engine.OCPP21)
	rig.receive(t, boot2)
	ok(t, rig.send(t, clearCache))

	step := rig.receive(t, `[3,"19223201",{}]`)
	if !strings.HasPrefix(string(step.Refusal),
		`[5,"19223201","OccurrenceConstraintViolation",`) ||
		step.Answered.Action != "ClearCache" {
		t.Errorf("Refusal = %s, Answered = %+v", step.Refusal, step.Answered)
	}

	refused := rig.receive(t, `[5,"1","GenericError","`+oldPassword+`",{}]`)
	wantError(t, refused.Fault, engine.ErrResultRefused)

	if strings.Contains(refused.Fault.Error(), oldPassword) {
		t.Errorf("the fault quotes the station: %v", refused.Fault)
	}

	ok(t, rig.send(t, clearCache))

	failed := rig.receive(t, `[4,"19223201","GenericError","no",{}]`)
	if failed.Refusal != nil || failed.Answered.IsZero() {
		t.Errorf("Step = %+v", failed)
	}
}

// downStore16, downStore201 and downStore21 cannot load a station.
type downStore16 struct{ dispatch16.Store }

func (downStore16) ChargePoint(
	context.Context, chargepoint.Identity,
) (chargepoint.ChargePoint, error) {
	var none chargepoint.ChargePoint

	return none, errStore
}

type downStore201 struct{ store201.Store }

func (downStore201) ChargingStation(
	context.Context, ocpp201j.ChargingStationIdentity,
) (chargingstation201.ChargingStation, error) {
	var none chargingstation201.ChargingStation

	return none, errStore
}

type downStore21 struct{ store21.Store }

func (downStore21) ChargingStation(
	context.Context, ocpp21j.ChargingStationIdentity,
) (chargingstation21.ChargingStation, error) {
	var none chargingstation21.ChargingStation

	return none, errStore
}

// downStations cannot store a change.
type downStations struct{ registry.Store }

func (downStations) Update(
	context.Context, string, func(registry.Station) registry.Station,
) error {
	return errStore
}

// A fault of the store reaches the caller. The station gets a CALLERROR.
func TestEngine_storeFails(t *testing.T) {
	t.Parallel()

	for _, version := range protocols() {
		rig := newRig(t, version.name)
		config := memoryConfig(rig.stations)
		config.Store16 = downStore16{Store: nil}
		config.Store201 = downStore201{Store: nil}
		config.Store21 = downStore21{Store: nil}
		rig.engine = engine.New(config)

		step := rig.receive(t, version.boot)
		wantError(t, step.Fault, errStore)

		// In OCPP 2.x the station may send the CALL again with the same
		// message ID.
		taken := version.name == engine.OCPP16
		if step.Answer.ErrorCode != "InternalError" ||
			(step.Taken != nil) != taken {
			t.Errorf(answerIs, step.Answer.Frame)
		}

		wantError(t, rig.send(t, clearCache), errStore)
	}

	rig := newRig(t, engine.OCPP21)
	config := memoryConfig(rig.stations)
	config.Store21 = downStore21{Store: nil}

	_, err := engine.New(config).Receive(t.Context(), rig.session,
		rig.read(t, `[6,"s1","NotifyPeriodicEventStream",{}]`), time.Now())
	wantError(t, err, errStore)
}

func TestEngine_registryFails(t *testing.T) {
	t.Parallel()

	forEach(t, func(t *testing.T, version protocol, rig rig) {
		t.Helper()

		rig.receive(t, version.boot)
		ok(t, rig.send(t, fmt.Sprintf(version.setKey, version.key)))

		down := engine.New(memoryConfig(downStations{Store: rig.stations}))

		_, err := down.Receive(t.Context(), rig.session,
			rig.read(t, version.keyAccepted), time.Now())
		wantError(t, err, errStore)
	})
}

// OCPP 2.x cannot name a station with a colon.
func TestEngine_badIdentity(t *testing.T) {
	t.Parallel()

	for _, version := range protocols() {
		if version.name == engine.OCPP16 {
			continue
		}

		rig := newRig(t, version.name)
		rig.session.Identity = "a:b"

		_, err := rig.engine.Receive(t.Context(), rig.session,
			rig.read(t, version.boot), time.Now())

		want := ocpp201j.ErrInvalidChargingStationIdentity
		if version.name == engine.OCPP21 {
			want = ocpp21j.ErrInvalidChargingStationIdentity
		}

		wantError(t, err, want)
	}
}
