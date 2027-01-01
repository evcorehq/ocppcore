package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/evcorehq/ocpp21/credentials"
	"github.com/evcorehq/ocpp21/decider"
	"github.com/evcorehq/ocpp21/dispatch"
	"github.com/evcorehq/ocpp21/store"
	"github.com/evcorehq/ocpp21j"
	"github.com/evcorehq/ocpp21messages/bootnotification"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppsecurity"
)

// version21 is OCPP 2.1.
type version21 struct {
	store   store.Store
	decider decider.Decider
	changes changes
}

var _ repeater = version21{
	store: nil, decider: nil, changes: changes{stations: nil},
}

func newVersion21(config Config, stations changes) version21 {
	return version21{
		store: config.Store21, decider: config.Decider21, changes: stations,
	}
}

// allows implements version: up to 48 characters of an identifierString,
// without a colon (Part 4, section 3.1.1).
func (version21) allows(identity string) bool {
	_, err := ocpp21j.NewChargingStationIdentity(identity)

	return err == nil
}

// read implements version.
func (version21) read(frame []byte) (Message, error) {
	parsed, err := ocpp21j.Parse(frame)

	switch {
	case errors.Is(err, ocpp21j.ErrUnsupportedMessageType):
		return Message{}, ErrIgnored
	case err != nil:
		reply, replyErr := refuseFrame21(err)

		return Message{}, &MalformedError{
			Err: errors.Join(err, replyErr), Reply: reply,
			AnswerTo: answerTo21(err),
		}
	default:
		return message21(normal21(parsed), frame), nil
	}
}

// normal21 returns the message in a signed one: "When a Charging Station or
// CSMS receives a signed message, it SHALL extract the encapsulated normal
// message. It SHALL process it normally" (Part 4, section 7.2). Any other
// message stays as it is, also a signed one that holds none: the Dispatcher
// refuses that.
//
//nolint:ireturn // the message is one of several types.
func normal21(message ocpp21j.Message) ocpp21j.Message {
	extracted, _, err := ocpp21j.ExtractSigned(message)
	if err != nil {
		return message
	}

	return extracted
}

// unreadable implements version, with the message ID "-1" (Part 4, section
// 4.2.3).
func (version21) unreadable() ([]byte, error) {
	return unreadable21()
}

func unreadable21() ([]byte, error) {
	messageID, err := ocpp21j.NewMessageId(unreadableID)
	if err != nil {
		// Unreachable: "-1" is a valid message ID.
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return encode21(ocpp21j.NewCallError(
		messageID, ocpp21j.ErrorCodeRpcFrameworkError,
		noDescription, json.RawMessage(noDetails),
	))
}

func message21(parsed ocpp21j.Message, frame []byte) Message {
	message := Message{
		parsed: parsed, ID: parsed.MessageId().String(), Action: "",
		ErrorCode: "", ErrorDescription: "", Payload: nil, Frame: frame,
		Caller: "", Deadline: time.Time{}, Kind: noKind, Known: false,
	}

	switch parsed := parsed.(type) {
	case ocpp21j.Call:
		message.Kind = KindCall
		message.Action = parsed.Action().String()
		message.Known = parsed.Action().IsValid()
		message.Payload = parsed.Payload()
	case ocpp21j.Send:
		message.Kind = KindSend
		message.Action = parsed.Action().String()
		message.Known = parsed.Action().IsValid()
		message.Payload = parsed.Payload()
	case ocpp21j.CallResult:
		message.Kind = KindCallResult
		message.Payload = parsed.Payload()
	case ocpp21j.CallError:
		message.Kind = KindCallError
		message.ErrorCode = parsed.ErrorCode().String()
		message.ErrorDescription = parsed.ErrorDescription()
		message.Payload = parsed.ErrorDetails()
	case ocpp21j.CallResultError:
		message.Kind = KindCallResultError
		message.ErrorCode = parsed.ErrorCode().String()
		message.ErrorDescription = parsed.ErrorDescription()
		message.Payload = parsed.ErrorDetails()
	default:
	}

	return message
}

// answer implements version.
func (v version21) answer(
	ctx context.Context,
	identity string,
	call Message,
	receivedAt time.Time,
) ([]byte, error) {
	station, request, err := parsed21[ocpp21j.Call](identity, call)
	if err != nil {
		return nil, err
	}

	err = v.checkBoot(ctx, identity, request)
	if errors.Is(err, ErrWrongSerialNumber) {
		reply, replyErr := encode21(ocpp21j.NewCallError(
			request.MessageId(), ocpp21j.ErrorCodeSecurityError,
			wrongSerialNumber, json.RawMessage(noDetails),
		))

		return reply, errors.Join(err, replyErr)
	}

	if err != nil {
		return nil, err
	}

	answer, fault := v.dispatcher(receivedAt).HandleCall(ctx, station, request)
	reply, err := encode21(answer, nil)

	return reply, errors.Join(fault, err)
}

// take implements version.
func (v version21) take(
	ctx context.Context,
	identity string,
	send Message,
	receivedAt time.Time,
) error {
	station, message, err := parsed21[ocpp21j.Send](identity, send)
	if err != nil {
		return err
	}

	err = v.dispatcher(receivedAt).HandleSend(ctx, station, message)

	_, isFault := errors.AsType[*ocpp21j.PayloadError](err)
	if isFault || errors.Is(err, dispatch.ErrSendRefused) {
		return fmt.Errorf(wrapBoth, ErrDropped, err)
	}

	//nolint:wrapcheck // the Dispatcher names its faults.
	return err
}

// result implements repeater.
func (version21) result(
	messageID string,
	payload json.RawMessage,
) ([]byte, error) {
	id, err := ocpp21j.NewMessageId(messageID)
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return encode21(ocpp21j.NewCallResult(id, payload))
}

// allowed implements version.
func (v version21) allowed(
	ctx context.Context,
	identity string,
	call Message,
) error {
	station, request, err := parsed21[ocpp21j.Call](identity, call)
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
func (v version21) opens(
	ctx context.Context,
	identity string,
	call Message,
) error {
	station, request, err := parsed21[ocpp21j.Call](identity, call)
	if err != nil {
		return err
	}

	err = credentials.Sending(credentials21(v))(ctx, station, request)
	if errors.Is(err, credentials.ErrInvalidValue) {
		return fmt.Errorf(wrapBoth, ErrInvalidCall, err)
	}

	return err
}

// discard implements version.
func (v version21) discard(
	ctx context.Context,
	identity, messageID string,
) error {
	station, err := ocpp21j.NewChargingStationIdentity(identity)
	if err != nil {
		return nil //nolint:nilerr // no station of this version has it.
	}

	//nolint:wrapcheck // the Dispatcher names its faults.
	return v.dispatcher(time.Time{}).Discard(ctx, station, messageID)
}

// answered implements version.
func (v version21) answered(
	ctx context.Context,
	identity string,
	call ocppcore.PendingCall,
	answer Message,
) error {
	station, message, err := parsed21[ocpp21j.Message](identity, answer)
	if err != nil {
		return err
	}

	actions, err := v.answerable(ctx, identity, call)
	if err != nil {
		return err
	}

	for _, action := range actions {
		err = credentials.Answered(credentials21(v))(
			ctx, station, action, call.MessageId, message,
		)
		if err != nil {
			return err
		}
	}

	//nolint:wrapcheck // the Dispatcher names its faults.
	return v.dispatcher(time.Time{}).Answered(
		ctx, station, ocpp21j.Action(call.Action), message,
	)
}

// answerable returns the Actions that the CALL can have: its own, or the ones
// that change a credential when the session does not know the CALL any more.
// The answer tells which one it was, because the types of the two differ. But a
// SetNetworkProfile never changes the password of the whole station. So when
// the CALL did, an answer of that type is a wrong one, and ends nothing.
func (v version21) answerable(
	ctx context.Context,
	identity string,
	call ocppcore.PendingCall,
) ([]ocpp21j.Action, error) {
	if call.Action != unknownAction {
		return []ocpp21j.Action{ocpp21j.Action(call.Action)}, nil
	}

	setsPassword, err := v.changes.setsPassword(
		ctx, identity, call.MessageId,
	)
	if err != nil {
		return nil, err
	}

	if setsPassword {
		return []ocpp21j.Action{ocpp21j.ActionSetVariables}, nil
	}

	return []ocpp21j.Action{
		ocpp21j.ActionSetVariables, ocpp21j.ActionSetNetworkProfile,
	}, nil
}

// refuse implements version: "The Charging Station/CSMS SHALL respond with a
// RPC Framework: CALLRESULTERROR" (Part 2, Generic Requirements, FR.06).
func (version21) refuse(action string, result Message) ([]byte, error) {
	message, ok := result.parsed.(ocpp21j.CallResult)
	if !ok {
		return nil, nil
	}

	err := dispatch.CheckResponse(ocpp21j.Action(action), message.Payload())
	if err == nil {
		return nil, nil
	}

	code := ocpp21j.ErrorCodeFormatViolation
	if fault, ok := errors.AsType[*ocpp21j.PayloadError](err); ok {
		code = fault.ErrorCode
	}

	return encode21(ocpp21j.NewCallResultError(
		message.MessageId(), code, noDescription, json.RawMessage(noDetails),
	))
}

func (v version21) dispatcher(receivedAt time.Time) *dispatch.Dispatcher {
	return dispatch.New(dispatch.Config{
		Store: v.store, Decider: v.decider,
		Now: nil, ReceivedAt: receivedAt,
	})
}

// checkBoot checks the serialNumber of a BootNotificationRequest. The field is
// optional (cardinality 0..1), and a request without one has no serialNumber
// that differs from the certificate (B01.FR.12).
func (v version21) checkBoot(
	ctx context.Context,
	identity string,
	call ocpp21j.Call,
) error {
	if call.Action() != ocpp21j.ActionBootNotification {
		return nil
	}

	request, err := ocpp21j.DecodeRequest[bootnotification.Request](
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

// answerTo21 returns the message ID of the CALL that a malformed CALLRESULT or
// CALLERROR answers, or nothing when it cannot be read.
func answerTo21(parseErr error) string {
	fault, ok := errors.AsType[*ocpp21j.ValidationError](parseErr)
	if !ok || fault.MessageId == nil {
		return ""
	}

	if fault.MessageType == ocpp21j.MessageTypeCallResult ||
		fault.MessageType == ocpp21j.MessageTypeCallError {
		return fault.MessageId.String()
	}

	return ""
}

// refuseFrame21 returns the frame that answers a frame that ocpp21j rejected
// with parseErr. A CALL gets a CALLERROR. A
// CALLRESULT gets a CALLRESULTERROR when its message ID can be read: only a
// CALLERROR may have the message ID "-1" (section 4.2.3). Every other frame
// gets nothing: "the system is allowed to drop the message" (section 4.2.3).
func refuseFrame21(parseErr error) ([]byte, error) {
	fault, ok := errors.AsType[*ocpp21j.ValidationError](parseErr)

	switch {
	case !ok:
		return nil, nil
	case fault.MessageType == ocpp21j.MessageTypeCall &&
		fault.MessageId == nil:
		return unreadable21()
	case fault.MessageType == ocpp21j.MessageTypeCall:
		return encode21(ocpp21j.NewCallError(
			*fault.MessageId, codeOf21(fault),
			noDescription, json.RawMessage(noDetails),
		))
	case fault.MessageType == ocpp21j.MessageTypeCallResult &&
		fault.MessageId != nil:
		return encode21(ocpp21j.NewCallResultError(
			*fault.MessageId, codeOf21(fault),
			noDescription, json.RawMessage(noDetails),
		))
	default:
		return nil, nil
	}
}

// codeOf21 returns the ErrorCode for a malformed frame (Part 4, section 4.3):
// FormatViolation when only its Payload is wrong ("Payload for Action is
// syntactically incorrect"), and RpcFrameworkError for the rest ("Content of
// the call is not a valid RPC Request").
func codeOf21(fault *ocpp21j.ValidationError) ocpp21j.ErrorCode {
	if fault.Field == payloadField {
		return ocpp21j.ErrorCodeFormatViolation
	}

	return ocpp21j.ErrorCodeRpcFrameworkError
}

// encode21 returns the frame of message, or err.
func encode21[M ocpp21j.Message](message M, err error) ([]byte, error) {
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	frame, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf(wrapEngine, err)
	}

	return frame, nil
}

// parsed21 returns the identity and the message in the types of OCPP 2.1.
//
//nolint:ireturn // M is the type that the caller names.
func parsed21[M ocpp21j.Message](
	identity string,
	message Message,
) (ocpp21j.ChargingStationIdentity, M, error) {
	parsed, ok := message.parsed.(M)

	station, err := ocpp21j.NewChargingStationIdentity(identity)

	switch {
	case !ok:
		return station, parsed, ErrNotRead
	case err != nil:
		return station, parsed, fmt.Errorf(wrapEngine, err)
	default:
		return station, parsed, nil
	}
}

// credentials21 keeps the password and profile changes of OCPP 2.1 in the
// station registry.
type credentials21 version21

// ProposeBasicAuthPassword implements credentials.Store.
func (c credentials21) ProposeBasicAuthPassword(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId, slot string,
	hash ocppsecurity.KeyHash,
) error {
	return c.changes.proposeKey(ctx, identity.Value(), messageId, slot, hash)
}

// ProposeSecurityProfile implements credentials.Store.
func (c credentials21) ProposeSecurityProfile(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId, slot string,
	profile ocppsecurity.Profile,
) error {
	return c.changes.proposeProfile(
		ctx, identity.Value(), messageId, slot, profile,
	)
}

// Accept implements credentials.Store.
func (c credentials21) Accept(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId string,
) error {
	return c.changes.accept(ctx, identity.Value(), messageId)
}

// Discard implements credentials.Store.
func (c credentials21) Discard(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId string,
) error {
	return c.changes.discard(ctx, identity.Value(), messageId)
}

// DiscardBasicAuthPassword implements credentials.Store.
func (c credentials21) DiscardBasicAuthPassword(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId, slot string,
) error {
	return c.changes.discardKey(ctx, identity.Value(), messageId, slot)
}

// DiscardSecurityProfile implements credentials.Store.
func (c credentials21) DiscardSecurityProfile(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId, slot string,
) error {
	return c.changes.discardProfile(ctx, identity.Value(), messageId, slot)
}
