package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/evcorehq/ocpp201/credentials"
	"github.com/evcorehq/ocpp201/decider"
	"github.com/evcorehq/ocpp201/dispatch"
	"github.com/evcorehq/ocpp201/store"
	"github.com/evcorehq/ocpp201j"
	"github.com/evcorehq/ocpp201messages/bootnotification"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppsecurity"
)

// version201 is OCPP 2.0.1.
type version201 struct {
	store   store.Store
	decider decider.Decider
	changes changes
}

var _ repeater = version201{
	store: nil, decider: nil, changes: changes{stations: nil},
}

func newVersion201(config Config, stations changes) version201 {
	return version201{
		store: config.Store201, decider: config.Decider201, changes: stations,
	}
}

// allows implements version: up to 48 characters of an identifierString,
// without a colon (Part 4, section 3.1.1).
func (version201) allows(identity string) bool {
	_, err := ocpp201j.NewChargingStationIdentity(identity)

	return err == nil
}

// read implements version.
func (version201) read(frame []byte) (Message, error) {
	parsed, err := ocpp201j.Parse(frame)

	switch {
	case errors.Is(err, ocpp201j.ErrUnsupportedMessageType):
		return Message{}, ErrIgnored
	case err != nil:
		reply, replyErr := refuseFrame201(err)

		return Message{}, &MalformedError{
			Err: errors.Join(err, replyErr), Reply: reply,
			AnswerTo: answerTo201(err),
		}
	default:
		return message201(normal201(parsed), frame), nil
	}
}

// normal201 returns the message in a signed one: "When a Charging Station or
// CSMS receives a signed message, it SHALL extract the encapsulated normal
// message. It SHALL process it normally" (Part 4, section 7.2). Any other
// message stays as it is, also a signed one that holds none: the Dispatcher
// refuses that.
//
//nolint:ireturn // the message is one of several types.
func normal201(message ocpp201j.Message) ocpp201j.Message {
	call, ok := message.(ocpp201j.Call)
	if !ok {
		return message
	}

	extracted, _, err := ocpp201j.ExtractSigned(call)
	if err != nil {
		return message
	}

	return extracted
}

// unreadable implements version, with the message ID "-1" (Part 4, section
// 4.2.3).
func (version201) unreadable() ([]byte, error) {
	return unreadable201()
}

func unreadable201() ([]byte, error) {
	messageID, err := ocpp201j.NewMessageId(unreadableID)
	if err != nil {
		// Unreachable: "-1" is a valid message ID.
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return encode201(ocpp201j.NewCallError(
		messageID, ocpp201j.ErrorCodeRpcFrameworkError,
		noDescription, json.RawMessage(noDetails),
	))
}

func message201(parsed ocpp201j.Message, frame []byte) Message {
	message := Message{
		parsed: parsed, ID: parsed.MessageId().String(), Action: "",
		ErrorCode: "", ErrorDescription: "", Payload: nil, Frame: frame,
		Caller: "", Deadline: time.Time{}, Kind: noKind, Known: false,
	}

	switch parsed := parsed.(type) {
	case ocpp201j.Call:
		message.Kind = KindCall
		message.Action = parsed.Action().String()
		message.Known = parsed.Action().IsValid()
		message.Payload = parsed.Payload()
	case ocpp201j.CallResult:
		message.Kind = KindCallResult
		message.Payload = parsed.Payload()
	case ocpp201j.CallError:
		message.Kind = KindCallError
		message.ErrorCode = parsed.ErrorCode().String()
		message.ErrorDescription = parsed.ErrorDescription()
		message.Payload = parsed.ErrorDetails()
	default:
	}

	return message
}

// answer implements version.
func (v version201) answer(
	ctx context.Context,
	identity string,
	call Message,
	receivedAt time.Time,
) ([]byte, error) {
	station, request, err := parsed201[ocpp201j.Call](identity, call)
	if err != nil {
		return nil, err
	}

	err = v.checkBoot(ctx, identity, request)
	if errors.Is(err, ErrWrongSerialNumber) {
		reply, replyErr := encode201(ocpp201j.NewCallError(
			request.MessageId(), ocpp201j.ErrorCodeSecurityError,
			wrongSerialNumber, json.RawMessage(noDetails),
		))

		return reply, errors.Join(err, replyErr)
	}

	if err != nil {
		return nil, err
	}

	answer, fault := v.dispatcher(receivedAt).HandleCall(ctx, station, request)
	reply, err := encode201(answer, nil)

	return reply, errors.Join(fault, err)
}

// take implements version. OCPP 2.0.1 has no SEND, so read returns none.
func (version201) take(
	context.Context, string, Message, time.Time,
) error {
	return ErrNotRead
}

// result implements repeater.
func (version201) result(
	messageID string,
	payload json.RawMessage,
) ([]byte, error) {
	id, err := ocpp201j.NewMessageId(messageID)
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return encode201(ocpp201j.NewCallResult(id, payload))
}

// allowed implements version.
func (v version201) allowed(
	ctx context.Context,
	identity string,
	call Message,
) error {
	station, request, err := parsed201[ocpp201j.Call](identity, call)
	if err != nil {
		return err
	}

	err = v.dispatcher(time.Time{}).Sending(ctx, station, request)

	switch {
	case errors.Is(err, dispatch.ErrNotAccepted):
		return fmt.Errorf(wrapBoth, ErrNotAccepted, err)
	case errors.Is(err, dispatch.ErrInvalidCall):
		return fmt.Errorf(wrapBoth, ErrInvalidCall, err)
	default:
		//nolint:wrapcheck // the Dispatcher names its faults.
		return err
	}
}

// opens implements version.
func (v version201) opens(
	ctx context.Context,
	identity string,
	call Message,
) error {
	station, request, err := parsed201[ocpp201j.Call](identity, call)
	if err != nil {
		return err
	}

	err = credentials.Sending(credentials201(v))(ctx, station, request)
	if errors.Is(err, credentials.ErrInvalidValue) {
		return fmt.Errorf(wrapBoth, ErrInvalidCall, err)
	}

	return err
}

// discard implements version.
func (v version201) discard(
	ctx context.Context,
	identity, messageID string,
) error {
	station, err := ocpp201j.NewChargingStationIdentity(identity)
	if err != nil {
		return nil //nolint:nilerr // no station of this version has it.
	}

	//nolint:wrapcheck // the Dispatcher names its faults.
	return v.dispatcher(time.Time{}).Discard(ctx, station, messageID)
}

// answerable returns the Actions that the CALL can have: its own, or the ones
// that change a credential when the session does not know the CALL any more.
// The answer tells which one it was, because the types of the two differ. But a
// SetNetworkProfile never changes the password of the whole station. So when
// the CALL did, an answer of that type is a wrong one, and ends nothing.
func (v version201) answerable(
	ctx context.Context,
	identity string,
	call ocppcore.PendingCall,
) ([]ocpp201j.Action, error) {
	if call.Action != unknownAction {
		return []ocpp201j.Action{ocpp201j.Action(call.Action)}, nil
	}

	setsPassword, err := v.changes.setsPassword(
		ctx, identity, call.MessageId,
	)
	if err != nil {
		return nil, err
	}

	if setsPassword {
		return []ocpp201j.Action{ocpp201j.ActionSetVariables}, nil
	}

	return []ocpp201j.Action{
		ocpp201j.ActionSetVariables, ocpp201j.ActionSetNetworkProfile,
	}, nil
}

// answered implements version.
func (v version201) answered(
	ctx context.Context,
	identity string,
	call ocppcore.PendingCall,
	answer Message,
) error {
	station, message, err := parsed201[ocpp201j.Message](identity, answer)
	if err != nil {
		return err
	}

	actions, err := v.answerable(ctx, identity, call)
	if err != nil {
		return err
	}

	for _, action := range actions {
		err = credentials.Answered(credentials201(v))(
			ctx, station, action, call.MessageId, message,
		)
		if err != nil {
			return err
		}
	}

	//nolint:wrapcheck // the Dispatcher names its faults.
	return v.dispatcher(time.Time{}).Answered(
		ctx, station, ocpp201j.Action(call.Action), message,
	)
}

// refuse implements version. OCPP 2.0.1 has no CALLRESULTERROR.
func (version201) refuse(string, Message) ([]byte, error) {
	return nil, nil
}

func (v version201) dispatcher(receivedAt time.Time) *dispatch.Dispatcher {
	return dispatch.New(dispatch.Config{
		Store: v.store, Decider: v.decider,
		Now: nil, ReceivedAt: receivedAt,
	})
}

// checkBoot checks the serialNumber of a BootNotificationRequest. The field is
// optional (cardinality 0..1), and a request without one has no serialNumber
// that differs from the certificate (B01.FR.12).
func (v version201) checkBoot(
	ctx context.Context,
	identity string,
	call ocpp201j.Call,
) error {
	if call.Action() != ocpp201j.ActionBootNotification {
		return nil
	}

	request, err := ocpp201j.DecodeRequest[bootnotification.Request](
		call.Payload(),
	)
	if err != nil {
		return nil //nolint:nilerr // the Dispatcher answers a bad payload.
	}

	serialNumber := request.ChargingStation().SerialNumber()
	if serialNumber == nil {
		return nil
	}

	return v.changes.checkSerialNumber(ctx, identity, serialNumber.Value())
}

// answerTo201 returns the message ID of the CALL that a malformed CALLRESULT or
// CALLERROR answers, or nothing when it cannot be read.
func answerTo201(parseErr error) string {
	fault, ok := errors.AsType[*ocpp201j.ValidationError](parseErr)
	if !ok || fault.MessageId == nil {
		return ""
	}

	if fault.MessageType == ocpp201j.MessageTypeCallResult ||
		fault.MessageType == ocpp201j.MessageTypeCallError {
		return fault.MessageId.String()
	}

	return ""
}

// refuseFrame201 returns the CALLERROR for a malformed CALL that ocpp201j
// rejected with parseErr. Every other frame gets nothing.
func refuseFrame201(parseErr error) ([]byte, error) {
	fault, ok := errors.AsType[*ocpp201j.ValidationError](parseErr)
	if !ok || fault.MessageType != ocpp201j.MessageTypeCall {
		return nil, nil
	}

	if fault.MessageId == nil {
		return unreadable201()
	}

	return encode201(ocpp201j.NewCallError(
		*fault.MessageId, codeOf201(fault),
		noDescription, json.RawMessage(noDetails),
	))
}

// codeOf201 returns the ErrorCode for a malformed frame (Part 4, section 4.3):
// FormatViolation when only its Payload is wrong ("Payload for Action is
// syntactically incorrect"), and RpcFrameworkError for the rest ("Content of
// the call is not a valid RPC Request").
func codeOf201(fault *ocpp201j.ValidationError) ocpp201j.ErrorCode {
	if fault.Field == payloadField {
		return ocpp201j.ErrorCodeFormatViolation
	}

	return ocpp201j.ErrorCodeRpcFrameworkError
}

// encode201 returns the frame of message, or err.
func encode201[M ocpp201j.Message](message M, err error) ([]byte, error) {
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	frame, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return frame, nil
}

// parsed201 returns the identity and the message in the types of OCPP 2.0.1.
//
//nolint:ireturn // M is the type that the caller names.
func parsed201[M ocpp201j.Message](
	identity string,
	message Message,
) (ocpp201j.ChargingStationIdentity, M, error) {
	parsed, ok := message.parsed.(M)

	station, err := ocpp201j.NewChargingStationIdentity(identity)

	switch {
	case !ok:
		return station, parsed, ErrNotRead
	case err != nil:
		return station, parsed, fmt.Errorf(wrapEngine, err)
	default:
		return station, parsed, nil
	}
}

// credentials201 keeps the password and profile changes of OCPP 2.0.1 in the
// station registry.
type credentials201 version201

// ProposeBasicAuthPassword implements credentials.Store.
func (c credentials201) ProposeBasicAuthPassword(
	ctx context.Context,
	identity ocpp201j.ChargingStationIdentity,
	messageId string,
	hash ocppsecurity.KeyHash,
) error {
	return c.changes.proposeKey(
		ctx, identity.Value(), messageId, wholeStation, hash,
	)
}

// ProposeSecurityProfile implements credentials.Store.
func (c credentials201) ProposeSecurityProfile(
	ctx context.Context,
	identity ocpp201j.ChargingStationIdentity,
	messageId string,
	profile ocppsecurity.Profile,
) error {
	return c.changes.proposeProfile(
		ctx, identity.Value(), messageId, wholeStation, profile,
	)
}

// Accept implements credentials.Store.
func (c credentials201) Accept(
	ctx context.Context,
	identity ocpp201j.ChargingStationIdentity,
	messageId string,
) error {
	return c.changes.accept(ctx, identity.Value(), messageId)
}

// Discard implements credentials.Store.
func (c credentials201) Discard(
	ctx context.Context,
	identity ocpp201j.ChargingStationIdentity,
	messageId string,
) error {
	return c.changes.discard(ctx, identity.Value(), messageId)
}
