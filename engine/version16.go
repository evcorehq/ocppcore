package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/evcorehq/ocpp16/chargepoint"
	"github.com/evcorehq/ocpp16/credentials"
	"github.com/evcorehq/ocpp16/decider"
	"github.com/evcorehq/ocpp16/dispatch"
	"github.com/evcorehq/ocpp16/outbound"
	"github.com/evcorehq/ocpp16j"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

// version16 is OCPP 1.6.
type version16 struct {
	store   dispatch.Store
	decider decider.Decider
	changes changes
}

var _ version = version16{
	store: nil, decider: nil, changes: changes{stations: nil},
}

func newVersion16(config Config, stations changes) version16 {
	return version16{
		store: config.Store16, decider: config.Decider16, changes: stations,
	}
}

// allows implements version. OCPP-J 1.6 section 3.1.1 limits only how the
// identity is written in the URL.
func (version16) allows(string) bool {
	return true
}

// read implements version.
func (version16) read(frame []byte) (Message, error) {
	parsed, err := ocpp16j.Parse(frame)

	switch {
	case errors.Is(err, ocpp16j.ErrUnsupportedMessageType):
		return Message{}, ErrIgnored
	case err != nil:
		reply, replyErr := refuseFrame16(err)

		return Message{}, &MalformedError{
			Err: errors.Join(err, replyErr), Reply: reply,
			AnswerTo: answerTo16(err),
		}
	default:
		return message16(parsed, frame), nil
	}
}

// unreadable implements version. OCPP 1.6 has no message ID for this case.
func (version16) unreadable() ([]byte, error) {
	return nil, nil
}

func message16(parsed ocpp16j.Message, frame []byte) Message {
	message := Message{
		parsed: parsed, ID: parsed.UniqueId().String(), Action: "",
		ErrorCode: "", ErrorDescription: "", Payload: nil, Frame: frame,
		Caller: "", Deadline: time.Time{}, Kind: noKind, Known: false,
	}

	switch parsed := parsed.(type) {
	case ocpp16j.Call:
		message.Kind = KindCall
		message.Action = parsed.Action().String()
		message.Known = parsed.Action().IsValid()
		message.Payload = parsed.Payload()
	case ocpp16j.CallResult:
		message.Kind = KindCallResult
		message.Payload = parsed.Payload()
	case ocpp16j.CallError:
		message.Kind = KindCallError
		message.ErrorCode = parsed.ErrorCode().String()
		message.ErrorDescription = parsed.ErrorDescription()
		message.Payload = parsed.ErrorDetails()
	default:
	}

	return message
}

// dispatcher returns the Dispatcher for a message received at receivedAt.
func (v version16) dispatcher(receivedAt time.Time) *dispatch.Dispatcher {
	return dispatch.New(dispatch.Config{
		Store: v.store, Decider: v.decider,
		Now: nil, ReceivedAt: receivedAt,
	})
}

// answer implements version.
func (v version16) answer(
	ctx context.Context,
	identity string,
	call Message,
	receivedAt time.Time,
) ([]byte, error) {
	request, ok := call.parsed.(ocpp16j.Call)
	if !ok {
		return nil, ErrNotRead
	}

	answer, fault := v.dispatcher(receivedAt).HandleCall(
		ctx, chargepoint.Identity(identity), request,
	)
	reply, err := encode16(answer)

	return reply, errors.Join(fault, err)
}

// take implements version. OCPP 1.6 has no SEND, so read returns none.
func (version16) take(
	context.Context, string, Message, time.Time,
) error {
	return ErrNotRead
}

// allowed implements version.
func (v version16) allowed(
	ctx context.Context,
	identity string,
	call Message,
) error {
	request, ok := call.parsed.(ocpp16j.Call)
	if !ok {
		return ErrNotRead
	}

	err := outbound.CheckCall(request)
	if err != nil {
		return fmt.Errorf(wrapBoth, ErrInvalidCall, err)
	}

	err = v.dispatcher(time.Time{}).Sending(
		ctx, chargepoint.Identity(identity), request,
	)

	switch {
	case errors.Is(err, dispatch.ErrNotAccepted):
		return fmt.Errorf(wrapBoth, ErrNotAccepted, err)
	case errors.Is(err, dispatch.ErrBootTriggered):
		return fmt.Errorf(wrapBoth, ErrAlreadyAccepted, err)
	default:
		//nolint:wrapcheck // the Dispatcher names its faults.
		return err
	}
}

// opens implements version.
func (v version16) opens(
	ctx context.Context,
	identity string,
	call Message,
) error {
	request, ok := call.parsed.(ocpp16j.Call)
	if !ok {
		return ErrNotRead
	}

	err := credentials.Sending(credentials16(v))(
		ctx, chargepoint.Identity(identity), request,
	)
	if errors.Is(err, credentials.ErrInvalidValue) {
		return fmt.Errorf(wrapBoth, ErrInvalidCall, err)
	}

	return err
}

// discard implements version.
func (v version16) discard(
	ctx context.Context,
	identity, messageID string,
) error {
	//nolint:wrapcheck // the Dispatcher names its faults.
	return v.dispatcher(time.Time{}).Discard(
		ctx, chargepoint.Identity(identity), messageID,
	)
}

// answered implements version.
func (v version16) answered(
	ctx context.Context,
	identity string,
	call ocppcore.PendingCall,
	answer Message,
) error {
	message, ok := answer.parsed.(ocpp16j.Message)
	if !ok {
		return ErrNotRead
	}

	action := ocpp16j.Action(call.Action)
	if call.Action == unknownAction {
		// Only the CALL with a new password has a change to end.
		action = ocpp16j.ActionChangeConfiguration
	}

	err := credentials.Answered(credentials16(v))(
		ctx, chargepoint.Identity(identity), action, call.MessageId, message,
	)
	if err != nil {
		return err
	}

	//nolint:wrapcheck // the Dispatcher names its faults.
	return v.dispatcher(time.Time{}).Answered(
		ctx, chargepoint.Identity(identity),
		ocpp16j.Action(call.Action), message,
	)
}

// refuse implements version. OCPP 1.6 has no CALLRESULTERROR.
func (version16) refuse(string, Message) ([]byte, error) {
	return nil, nil
}

// answerTo16 returns the message ID of the CALL that a malformed CALLRESULT or
// CALLERROR answers, or nothing when it cannot be read.
func answerTo16(parseErr error) string {
	fault, ok := errors.AsType[*ocpp16j.ValidationError](parseErr)
	if !ok || fault.UniqueId == nil {
		return ""
	}

	if fault.MessageType == ocpp16j.MessageTypeCallResult ||
		fault.MessageType == ocpp16j.MessageTypeCallError {
		return fault.UniqueId.String()
	}

	return ""
}

// refuseFrame16 returns the CALLERROR for a malformed CALL that ocpp16j
// rejected with parseErr, with FormationViolation (OCPP-J 1.6 section 4.2.3).
// It returns nothing when the message ID cannot be read: OCPP 1.6 has no
// message ID for that case.
func refuseFrame16(parseErr error) ([]byte, error) {
	fault, ok := errors.AsType[*ocpp16j.ValidationError](parseErr)
	if !ok || fault.MessageType != ocpp16j.MessageTypeCall ||
		fault.UniqueId == nil {
		return nil, nil
	}

	reply, err := ocpp16j.NewCallError(
		*fault.UniqueId, ocpp16j.ErrorCodeFormationViolation,
		noDescription, json.RawMessage(noDetails),
	)
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return encode16(reply)
}

// encode16 returns the frame of message.
func encode16(message ocpp16j.Message) ([]byte, error) {
	frame, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return frame, nil
}

// credentials16 keeps the password and profile changes of OCPP 1.6 in the
// station registry.
type credentials16 version16

// changeOf16 returns the CALL that makes a change in OCPP 1.6.
func changeOf16(messageID string) registry.Call {
	return registry.Call{MessageID: messageID, Action: changeConfiguration}
}

// ProposeAuthorizationKey implements credentials.Store.
func (c credentials16) ProposeAuthorizationKey(
	ctx context.Context,
	identity chargepoint.Identity,
	messageId string,
	hash ocppsecurity.KeyHash,
) error {
	return c.changes.proposeKey(
		ctx, string(identity), changeOf16(messageId), wholeStation, hash,
	)
}

// ProposeSecurityProfile implements credentials.Store.
func (c credentials16) ProposeSecurityProfile(
	ctx context.Context,
	identity chargepoint.Identity,
	messageId string,
	profile ocppsecurity.Profile,
) error {
	return c.changes.proposeProfile(
		ctx, string(identity), changeOf16(messageId), wholeStation, profile,
	)
}

// Accept implements credentials.Store.
func (c credentials16) Accept(
	ctx context.Context,
	identity chargepoint.Identity,
	messageId string,
) error {
	return c.changes.accept(
		ctx, string(identity), messageId, unknownAction,
	)
}

// Discard implements credentials.Store.
func (c credentials16) Discard(
	ctx context.Context,
	identity chargepoint.Identity,
	messageId string,
) error {
	return c.changes.discard(ctx, string(identity), messageId)
}
