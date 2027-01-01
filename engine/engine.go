package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	decider16 "github.com/evcorehq/ocpp16/decider"
	dispatch16 "github.com/evcorehq/ocpp16/dispatch"
	decider201 "github.com/evcorehq/ocpp201/decider"
	store201 "github.com/evcorehq/ocpp201/store"
	decider21 "github.com/evcorehq/ocpp21/decider"
	store21 "github.com/evcorehq/ocpp21/store"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/registry"
)

// The WebSocket subprotocols of the OCPP versions (OCPP-J section 3.1.2).
const (
	// OCPP16 is the subprotocol of OCPP 1.6.
	OCPP16 = "ocpp1.6"
	// OCPP201 is the subprotocol of OCPP 2.0.1.
	OCPP201 = "ocpp2.0.1"
	// OCPP21 is the subprotocol of OCPP 2.1.
	OCPP21 = "ocpp2.1"
)

// Error formats of the package.
const (
	wrapEngine = "engine: %w"
	wrapBoth   = "%w: %w"
	wrapAction = "engine: %s: %w"
)

// The parts of a CALLERROR or CALLRESULTERROR that the CSMS sends (OCPP-J
// section 4.2.3).
const (
	noDescription     = ""
	noDetails         = "{}"
	wrongSerialNumber = "The serialNumber is not the one of the certificate"
	// unreadableID is the message ID of the CALLERROR for a CALL whose
	// message ID cannot be read.
	unreadableID = "-1"
	// internalError is the errorCode for a fault of the CSMS.
	internalError = "InternalError"
	// securityError is the errorCode for a station that is not accepted.
	securityError = "SecurityError"
)

const (
	// currentTime is the field of a response with the time of the CSMS.
	currentTime = "currentTime"
	// payloadField is the Field of an error about the Payload of a frame.
	payloadField = "Payload"
	// bootNotification is the Action that sets the registration status.
	bootNotification = "BootNotification"
	// unknownAction is the Action of a CALL that the session does not know any
	// more.
	unknownAction = ""
	// wholeStation is the slot of a password or security profile that belongs
	// to no network profile. Only OCPP 2.1 has a password for each network
	// profile.
	wholeStation = ""
)

// Config holds what an [Engine] needs. The Engine serves each version that
// has a store.
type Config struct {
	// Stations keeps the password and the security profile of each station.
	Stations registry.Store
	// Store16 keeps what the Charge Points of OCPP 1.6 report.
	Store16 dispatch16.Store
	// Store201 keeps what the Charging Stations of OCPP 2.0.1 report.
	Store201 store201.Store
	// Store21 keeps what the Charging Stations of OCPP 2.1 report.
	Store21 store21.Store
	// Decider16 gives the business answers for OCPP 1.6. When it is nil,
	// every business answer is the fallback of the spec. The same holds for
	// Decider201 and Decider21.
	Decider16 decider16.Decider
	// Decider201 gives the business answers for OCPP 2.0.1.
	Decider201 decider201.Decider
	// Decider21 gives the business answers for OCPP 2.1.
	Decider21 decider21.Decider
}

// Engine applies the rules of the OCPP versions to one message at a time. It
// holds no state: that is in the stores of its [Config] and in the
// [ocppcore.Session] that the caller passes. It is safe for concurrent use
// when the stores and the Deciders are. Use [New], which costs little.
type Engine struct {
	versions map[string]version
	changes  changes
}

// version is one OCPP version. Each method gets messages that its own read
// returned.
type version interface {
	// allows reports whether the version allows the station identity.
	allows(identity string) bool
	// read parses a frame. It returns ErrIgnored or a *MalformedError for a
	// frame that is no message.
	read(frame []byte) (Message, error)
	// unreadable returns the CALLERROR for a CALL whose message ID cannot be
	// read, or nil when the version has none.
	unreadable() ([]byte, error)
	// answer handles a CALL of the station. The frame is nil when there is no
	// answer.
	answer(
		ctx context.Context,
		identity string,
		call Message,
		receivedAt time.Time,
	) ([]byte, error)
	// take handles a SEND of the station. It returns ErrDropped for one that
	// the spec does not allow.
	take(
		ctx context.Context,
		identity string,
		send Message,
		receivedAt time.Time,
	) error
	// allowed checks whether the station may get a CALL of the CSMS now.
	allowed(ctx context.Context, identity string, call Message) error
	// opens notes what a CALL of the CSMS changes.
	opens(ctx context.Context, identity string, call Message) error
	// discard ends the instruction to send a message that a CALL of the CSMS
	// gave, when the CALL never went out.
	discard(ctx context.Context, identity, messageID string) error
	// answered notes what the answer to a CALL of the CSMS changes. The call
	// has only its message ID when the session does not know it any more.
	answered(
		ctx context.Context,
		identity string,
		call ocppcore.PendingCall,
		answer Message,
	) error
	// refuse returns the CALLRESULTERROR for a CALLRESULT that breaks the
	// spec, or nil.
	refuse(action string, result Message) ([]byte, error)
}

// repeater is a version in which a station may send a CALL again with the same
// message ID: "The message ID for a retried message (e.g. when no response was
// received within timeout) MAY be identical to the message ID of the original
// message" (OCPP 2.0.1 and 2.1 Part 4, section 4.1.4).
type repeater interface {
	version
	// result returns the frame of the CALLRESULT for a CALL of the station.
	result(messageID string, payload json.RawMessage) ([]byte, error)
}

// New returns an Engine with the given Config.
func New(config Config) *Engine {
	stations := changes{stations: config.Stations}
	versions := make(map[string]version)

	if config.Store16 != nil {
		versions[OCPP16] = newVersion16(config, stations)
	}

	if config.Store201 != nil {
		versions[OCPP201] = newVersion201(config, stations)
	}

	if config.Store21 != nil {
		versions[OCPP21] = newVersion21(config, stations)
	}

	return &Engine{versions: versions, changes: stations}
}

// Subprotocols returns the WebSocket subprotocols of the versions that the
// Engine serves, oldest version first.
func (e *Engine) Subprotocols() []string {
	return slices.Sorted(maps.Keys(e.versions))
}

// Allows reports whether the version of subprotocol allows identity as the
// identity of a station (OCPP-J section 3.1.1). It is false for a version
// that the Engine does not serve.
func (e *Engine) Allows(subprotocol, identity string) bool {
	served, ok := e.versions[subprotocol]

	return ok && served.allows(identity)
}

// Read parses one text frame of a connection with the given subprotocol. The
// frame can come from the station, or be a CALL of the CSMS for
// [Engine.Send].
//
// It returns [ErrIgnored] for a frame that the spec tells to ignore, and a
// [*MalformedError], with the frame that answers it, for one that is not a
// valid OCPP-J message.
func (e *Engine) Read(subprotocol string, frame []byte) (Message, error) {
	served, err := e.version(subprotocol)
	if err != nil {
		return Message{}, err
	}

	// The Message keeps the frame, and the caller may use its buffer again.
	message, err := served.read(slices.Clone(frame))
	if err != nil {
		return Message{}, err
	}

	if message.ID == "" {
		return Message{}, refuseEmptyID(served, message)
	}

	return message, nil
}

// Receive handles one message that the station sent, received at receivedAt,
// and returns what it changes:
//
//   - A CALL gets its CALLRESULT or CALLERROR, which goes in the outbox.
//   - A CALLRESULT or CALLERROR ends the CALL of the CSMS that it answers. An
//     answer to no CALL in flight, such as a late one, ends none (OCPP-J
//     section 4.1.4). It still tells what the station did: a late answer ends a
//     change of the password or the security profile (A01.FR.03 and A01.FR.04),
//     and lets a pending station send the message of a trigger that it accepts.
//     An answer to a CALL that is still in the outbox changes nothing.
//   - A SEND of OCPP 2.1 goes to its handler, and gets no answer.
//   - A CALLRESULTERROR of OCPP 2.1 gives a Step with the Fault
//     [ErrResultRefused]. The Fault leaves out the errorDescription, because
//     it can quote a secret value.
//
// Call [ocppcore.Session.Expire] first, so that an answer that came too late
// ends no CALL. For a CALL or SEND that [ocppcore.SessionStore.Seen] knows,
// call [Engine.Repeat] in place of Receive: it was handled before.
//
// An error means that the station gets no answer. The caller saves nothing and
// may try again.
//
// The stores of the versions save what the message says before the caller
// saves the Session. So when that save fails, also with
// [ocppcore.ErrConflict], the message is handled again. A StartTransaction of
// OCPP 1.6 then gets the answer of the transaction that it started. Let one
// process at a time handle the messages of a station.
func (e *Engine) Receive(
	ctx context.Context,
	session ocppcore.Session,
	message Message,
	receivedAt time.Time,
) (Step, error) {
	served, err := e.version(session.Subprotocol)
	if err != nil {
		return Step{}, err
	}

	switch message.Kind {
	case KindCall:
		return receiveCall(ctx, served, session, message, receivedAt)
	case KindSend:
		return receiveSend(ctx, served, session, message, receivedAt)
	case KindCallResult, KindCallError:
		return receiveAnswer(ctx, served, session, message)
	case KindCallResultError:
		return unchanged(session, fmt.Errorf(
			"%w: message ID %q: %s", ErrResultRefused,
			message.ID, message.ErrorCode,
		)), nil
	case noKind:
		fallthrough
	default:
		return Step{}, ErrNotRead
	}
}

// Repeat handles a CALL or SEND that [ocppcore.SessionStore.Seen] knows, and
// returns the new session. It changes nothing in the stores of the versions.
//
// A station of OCPP 2.0.1 or 2.1 that got no answer in time may send its CALL
// again with the same message ID (Part 4, section 4.1.4). Repeat puts the
// answer that the CSMS gave in the outbox again, as long as the session has it.
// The currentTime in it is the time of the repeat: a station sets its clock by
// it (use case G02).
// A station of OCPP 1.6 needs a new message ID for each CALL (OCPP-J 1.6
// section 4.1.4), so there the repeat comes from the link and gets no second
// answer.
func (e *Engine) Repeat(
	session ocppcore.Session,
	message Message,
) (ocppcore.Session, error) {
	served, err := e.version(session.Subprotocol)
	if err != nil {
		return session, err
	}

	repeats, ok := served.(repeater)
	if !ok || message.Kind != KindCall {
		return session, nil
	}

	return withCurrentTime(repeats, session.Repeat(message.ID), message.ID)
}

// withCurrentTime puts the current time in the answer to the CALL messageID
// that waits in the outbox: "This contains the CSMS's current time"
// (BootNotificationResponse), and "The HeartbeatResponse message SHALL contain
// the current time of the CSMS" (G02.FR.03). An answer without a currentTime
// stays as it is.
func withCurrentTime(
	served repeater,
	session ocppcore.Session,
	messageID string,
) (ocppcore.Session, error) {
	session.Outbox = slices.Clone(session.Outbox)

	for index, out := range session.Outbox {
		if out.Call || out.MessageId != messageID {
			continue
		}

		frame, err := refreshed(served, out.Frame)
		if err != nil {
			return session, fmt.Errorf("engine: repeat the answer: %w", err)
		}

		session.Outbox[index].Frame = frame
	}

	return session, nil
}

// refreshed returns the frame of an answer with the current time.
func refreshed(served repeater, frame string) (string, error) {
	answer, err := served.read([]byte(frame))
	if err != nil || answer.Kind != KindCallResult {
		return frame, err
	}

	var fields map[string]json.RawMessage

	err = json.Unmarshal(answer.Payload, &fields)
	if err != nil {
		return "", fmt.Errorf(wrapEngine, err)
	}

	if _, ok := fields[currentTime]; !ok {
		return frame, nil
	}

	fields[currentTime], err = json.Marshal(
		time.Now().UTC().Truncate(time.Millisecond),
	)
	if err != nil {
		return "", fmt.Errorf(wrapEngine, err)
	}

	payload, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf(wrapEngine, err)
	}

	text, err := served.result(answer.ID, payload)

	return string(text), err
}

// Send puts a CALL of the CSMS in the outbox of session, and returns the new
// session. The CALL goes out at a later [ocppcore.Session.Flush], once no
// other CALL of the CSMS is in flight.
//
// Before that, Send applies the rules that the spec gives to the CSMS. It
// returns an error that wraps [ErrInvalidCall] for a CALL that the spec does
// not allow, [ErrNotAccepted] for one that the station must not get yet,
// [ErrAlreadyAccepted] for one that it must not get any more,
// [ErrTooManyPasswords] for a new password when too many others wait for the
// answer of the station, and [registry.ErrUnknownStation] for a change of the
// credentials of a station that is not in the registry. It also opens a change
// of the password or of the security profile, so that the station can connect
// with the old value and the new one until it answers.
//
// The change opens before the caller saves the Session: when the station got
// the CALL and the registry did not know the new password, the station could
// not connect again. So a change is open for a CALL that never goes out, for
// example because [ocppcore.Session.Cancel] or [ocppcore.Session.CancelLate]
// took it back. Call [Engine.Discard] for such a CALL. Otherwise the CSMS goes
// on taking a password that the station never got.
//
// Give each CALL a message ID that no other CALL to the station has, also not
// one on an earlier connection. The registry tells the changes apart by it.
func (e *Engine) Send(
	ctx context.Context,
	session ocppcore.Session,
	call Message,
) (ocppcore.Session, error) {
	served, err := e.version(session.Subprotocol)
	if err != nil {
		return session, err
	}

	if call.Kind != KindCall {
		return session, ErrNotCall
	}

	// A CALL that the session refuses must open no change.
	queued, err := session.Enqueue(ocppcore.Outgoing{
		Call: true, MessageId: call.ID, Action: call.Action,
		Frame: string(call.Frame), Caller: call.Caller,
		Deadline: call.Deadline,
	})
	if err != nil {
		return session, fmt.Errorf(wrapAction, call.Action, err)
	}

	err = served.allowed(ctx, session.Identity, call)
	if err != nil {
		return session, fmt.Errorf(wrapAction, call.Action, err)
	}

	err = served.opens(ctx, session.Identity, call)
	if err != nil {
		err = errors.Join(err, e.discardUnsent(ctx, session.Identity, call.ID))

		return session, fmt.Errorf(wrapAction, call.Action, err)
	}

	return queued, nil
}

// Discard ends what [Engine.Send] opened for the CALL messageID: a change of
// the password or of the security profile, or the permission for a pending
// station to send the message of a trigger. Call it for each CALL that never
// went out: the save of the Session failed, [ocppcore.Session.Cancel] or
// [ocppcore.Session.CancelLate] took the CALL back, it is in [Step.Dropped], or
// it was queued when the connection closed. For another CALL it does nothing.
//
// Call it only after the Session without the CALL is saved, and never for a
// CALL that went out without an answer: the station may have the new password.
// It changes the station in the stores of the versions, so call it while no
// message of the station is handled.
func (e *Engine) Discard(
	ctx context.Context,
	identity, messageID string,
) error {
	err := e.changes.discard(ctx, identity, messageID)

	for _, served := range e.versions {
		err = errors.Join(err, served.discard(ctx, identity, messageID))
	}

	return err
}

// discardTimeout is how long Send waits for the stores to take back what it
// opened.
const discardTimeout = 5 * time.Second

// discardUnsent is [Engine.Discard] for a CALL of which Send failed halfway. It
// runs also when ctx is over, which can be why Send failed.
func (e *Engine) discardUnsent(
	ctx context.Context,
	identity, messageID string,
) error {
	ctx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx), discardTimeout,
	)
	defer cancel()

	return e.Discard(ctx, identity, messageID)
}

// refuseEmptyID returns the error for a message with an empty message ID, which
// tells no message from another. The station gets the same answer as for a
// message ID that cannot be read.
func refuseEmptyID(served version, message Message) error {
	fault := &MalformedError{
		Err: ocppcore.ErrEmptyMessageId, Reply: nil, AnswerTo: "",
	}

	if message.Kind == KindCall {
		reply, err := served.unreadable()
		fault.Err = errors.Join(fault.Err, err)
		fault.Reply = reply
	}

	return fault
}

// version returns the version of subprotocol, or ErrUnknownVersion.
//
//nolint:ireturn // each version has its own type.
func (e *Engine) version(subprotocol string) (version, error) {
	served, ok := e.versions[subprotocol]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownVersion, subprotocol)
	}

	return served, nil
}

// receiveCall answers a CALL of the station.
func receiveCall(
	ctx context.Context,
	served version,
	session ocppcore.Session,
	call Message,
	receivedAt time.Time,
) (Step, error) {
	session, err := session.Receive(call.ID, call.Action, receivedAt)
	if err != nil {
		return Step{}, fmt.Errorf(wrapAction, call.Action, err)
	}

	frame, fault := served.answer(ctx, session.Identity, call, receivedAt)
	if frame == nil {
		return Step{}, fault
	}

	answer, err := served.read(frame)
	if err != nil {
		return Step{}, errors.Join(fault, err)
	}

	session, _, err = session.Answer(call.ID, string(frame))
	if err != nil {
		return Step{}, errors.Join(
			fault, fmt.Errorf(wrapAction, call.Action, err),
		)
	}

	step := unchanged(session, fault)
	step.Answer = answer

	_, repeats := served.(repeater)
	if !repeats || !isPassing(answer) {
		step.Taken = []ocppcore.MessageKey{taken(session, call)}
	}

	if call.Action == bootNotification {
		step = dropRefused(ctx, served, step)
	}

	return step, nil
}

// isPassing reports whether answer refuses a CALL for a reason that can pass: a
// fault of the CSMS, or a station that the CSMS has not accepted yet. The
// station may then send the same message again, and the CSMS handles it
// (E13.FR.02; Part 4, section 4.1.4).
func isPassing(answer Message) bool {
	return answer.ErrorCode == internalError ||
		answer.ErrorCode == securityError
}

// dropRefused checks the queued CALLs of the CSMS again after the answer to a
// BootNotification, because the registration status decides what a station may
// get. A CALL of which the check fails goes too: it could break the spec.
func dropRefused(ctx context.Context, served version, step Step) Step {
	for _, call := range step.Session.Outbox {
		if !call.Call {
			continue
		}

		message, err := served.read([]byte(call.Frame))
		if err == nil {
			err = served.allowed(ctx, step.Session.Identity, message)
		}

		if err != nil {
			step = drop(step, call, err)
		}
	}

	return step
}

// drop takes a queued CALL of the CSMS out of the session of step.
func drop(step Step, call ocppcore.Outgoing, reason error) Step {
	session, err := step.Session.Cancel(call.MessageId)
	step.Session = session
	step.Dropped = append(step.Dropped, DroppedCall{
		Err: fmt.Errorf(wrapAction, call.Action, errors.Join(reason, err)),
		Call: ocppcore.PendingCall{
			MessageId: call.MessageId, Action: call.Action,
			Caller: call.Caller,
			SentAt: time.Time{}, Deadline: time.Time{},
		},
	})

	return step
}

// receiveSend takes a SEND of the station.
func receiveSend(
	ctx context.Context,
	served version,
	session ocppcore.Session,
	send Message,
	receivedAt time.Time,
) (Step, error) {
	err := served.take(ctx, session.Identity, send, receivedAt)
	if err != nil && !errors.Is(err, ErrDropped) {
		return Step{}, err
	}

	step := unchanged(session, err)
	step.Taken = []ocppcore.MessageKey{taken(session, send)}

	return step, nil
}

// receiveAnswer ends the CALL of the CSMS that answer belongs to.
func receiveAnswer(
	ctx context.Context,
	served version,
	session ocppcore.Session,
	answer Message,
) (Step, error) {
	session, call, err := session.Resolve(answer.ID)
	if errors.Is(err, ocppcore.ErrNoPendingCall) {
		if isQueued(session, answer.ID) {
			return unchanged(session, nil), nil
		}

		// No CALL waits for it (OCPP-J section 4.1.4). It can still accept a
		// trigger or a password whose CALL timed out.
		late := ocppcore.PendingCall{
			MessageId: answer.ID, Action: unknownAction, Caller: "",
			SentAt: time.Time{}, Deadline: time.Time{},
		}

		err = served.answered(ctx, session.Identity, late, answer)
		if err != nil {
			return Step{}, fmt.Errorf(wrapEngine, err)
		}

		return unchanged(session, nil), nil
	}

	if err != nil {
		return Step{}, fmt.Errorf(wrapEngine, err)
	}

	err = served.answered(ctx, session.Identity, call, answer)
	if err != nil {
		return Step{}, fmt.Errorf(wrapAction, call.Action, err)
	}

	refusal, err := served.refuse(call.Action, answer)
	step := unchanged(session, err)
	step.Answered = call
	step.Refusal = refusal

	return step, nil
}

// isQueued reports whether the CALL messageID of the CSMS waits in the outbox.
// The station never got it, so it cannot have answered it.
func isQueued(session ocppcore.Session, messageID string) bool {
	return slices.ContainsFunc(
		session.Outbox, func(out ocppcore.Outgoing) bool {
			return out.Call && out.MessageId == messageID
		},
	)
}

// unchanged returns the Step that only moves the session, with a fault.
func unchanged(session ocppcore.Session, fault error) Step {
	return Step{
		Session: session, Fault: fault,
		Answer: Message{}, Answered: ocppcore.PendingCall{},
		Refusal: nil, Taken: nil, Dropped: nil,
	}
}

// taken names a message that the station sent.
func taken(
	session ocppcore.Session,
	message Message,
) ocppcore.MessageKey {
	return ocppcore.MessageKey{
		Identity:     session.Identity,
		ConnectionId: session.ConnectionId,
		Sender:       ocppcore.StationToCSMS,
		MessageId:    message.ID,
	}
}
