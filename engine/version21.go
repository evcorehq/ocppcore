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

var _ version = version21{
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
		}
	default:
		return message21(parsed, frame), nil
	}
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
		Caller: "", Kind: noKind, Known: false,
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

// sending implements version.
func (v version21) sending(
	ctx context.Context,
	identity string,
	call Message,
) error {
	station, request, err := parsed21[ocpp21j.Call](identity, call)
	if err != nil {
		return err
	}

	err = v.dispatcher(time.Time{}).Sending(ctx, station, request)
	if err == nil {
		err = credentials.Sending(credentials21(v))(ctx, station, request)
	}

	switch {
	case errors.Is(err, dispatch.ErrNotAccepted):
		return fmt.Errorf(wrapBoth, ErrNotAccepted, err)
	case errors.Is(err, dispatch.ErrInvalidCall),
		errors.Is(err, credentials.ErrInvalidValue):
		return fmt.Errorf(wrapBoth, ErrInvalidCall, err)
	default:
		return err
	}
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

	return credentials.Answered(credentials21(v))(
		ctx, station, ocpp21j.Action(call.Action), call.MessageId, message,
	)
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
		Now: func() time.Time { return receivedAt },
	})
}

// checkBoot checks the serialNumber of a BootNotificationRequest. The field
// is optional, and an absent one is not wrong.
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

// refuseFrame21 returns the frame that answers a frame that ocpp21j rejected
// with parseErr, with RpcFrameworkError: "Content of the call is not a valid
// RPC Request" (Part 4, section 4.3, Table 9). A CALL gets a CALLERROR. A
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
			*fault.MessageId, ocpp21j.ErrorCodeRpcFrameworkError,
			noDescription, json.RawMessage(noDetails),
		))
	case fault.MessageType == ocpp21j.MessageTypeCallResult &&
		fault.MessageId != nil:
		return encode21(ocpp21j.NewCallResultError(
			*fault.MessageId, ocpp21j.ErrorCodeRpcFrameworkError,
			noDescription, json.RawMessage(noDetails),
		))
	default:
		return nil, nil
	}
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
	messageId string,
	hash ocppsecurity.KeyHash,
) error {
	return c.changes.proposeKey(ctx, identity.Value(), messageId, hash)
}

// ProposeSecurityProfile implements credentials.Store.
func (c credentials21) ProposeSecurityProfile(
	ctx context.Context,
	identity ocpp21j.ChargingStationIdentity,
	messageId string,
	profile ocppsecurity.Profile,
) error {
	return c.changes.proposeProfile(ctx, identity.Value(), messageId, profile)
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
