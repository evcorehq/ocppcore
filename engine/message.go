package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/evcorehq/ocppcore"
)

// Kind is the kind of an OCPP-J message.
type Kind int

// noKind is the Kind of the zero Message.
const noKind Kind = 0

const (
	// KindCall is a CALL: a request.
	KindCall Kind = iota + 1
	// KindCallResult is a CALLRESULT: the response to a CALL.
	KindCallResult
	// KindCallError is a CALLERROR: the error response to a CALL.
	KindCallError
	// KindCallResultError is a CALLRESULTERROR: the error response to a
	// CALLRESULT. Only OCPP 2.1 has it (Part 4, section 4.2.3).
	KindCallResultError
	// KindSend is a SEND: a request without a response. Only OCPP 2.1 has it
	// (Part 4, section 4.2.4).
	KindSend
)

// Message is one OCPP-J message of any OCPP version. [Engine.Read] returns
// it. A Message that is built by hand has no parsed form, and the Engine
// refuses it with [ErrNotRead].
type Message struct {
	// parsed is the message of the OCPP-J library of the version.
	parsed any
	// ID is the message ID.
	ID string
	// Action is the Action of a CALL or SEND, and empty for another Kind. For a
	// signed message of OCPP 2.0.1 or 2.1, Action and Payload are those of the
	// normal message in it (Part 4, section 7.2).
	Action string
	// ErrorCode is the errorCode of a CALLERROR or CALLRESULTERROR.
	ErrorCode string
	// ErrorDescription is the errorDescription of a CALLERROR or
	// CALLRESULTERROR.
	ErrorDescription string
	// Payload is the payload of a CALL, CALLRESULT or SEND, or the
	// errorDetails of a CALLERROR or CALLRESULTERROR.
	Payload json.RawMessage
	// Frame is the message as it is on the wire, with its signature if it has
	// one. The Engine does not check the signature.
	Frame []byte
	// Caller names who waits for the answer to a CALL of the CSMS. The user
	// of the Engine sets it before [Engine.Send], and gets it back in
	// [Step.Answered]. The Engine never reads it. It may be empty.
	Caller string
	// Deadline is when that caller stops waiting. The user of the Engine sets
	// it before [Engine.Send], which keeps it with the queued CALL for
	// [ocppcore.Session.CancelLate]. The zero time means no deadline.
	Deadline time.Time
	// Kind is the kind of the message.
	Kind Kind
	// Known reports whether the OCPP version defines Action.
	Known bool
}

// Step is what one message of the station changes. The caller saves Session
// and Taken in one atomic step with [ocppcore.SessionStore], and then writes
// what [ocppcore.Session.Flush] returns.
type Step struct {
	// Fault is an error that has no more effect on the station, for example
	// one of the store that the station got as a CALLERROR. It is nil in most
	// steps. The caller still saves the Step, and then logs Fault. When it
	// wraps [ErrWrongSerialNumber], the caller also closes the connection.
	Fault error
	// Answer is the CALLRESULT or CALLERROR that answers a CALL of the
	// station. It waits in the outbox of Session. For another message it is
	// the zero Message.
	Answer Message
	// Answered is the CALL of the CSMS that the message ended. The caller
	// hands the message to whoever waits for the answer. It is the zero
	// PendingCall when the message ended none.
	Answered ocppcore.PendingCall
	// Refusal is the frame of a CALLRESULTERROR, for a CALLRESULT that breaks
	// the spec (OCPP 2.1 Part 2, Generic Requirements, FR.06), or nil. The
	// caller writes it to the wire.
	Refusal []byte
	// Taken names the CALL or SEND of the station, to record with Session, so
	// that a second delivery of it is applied only once. It is empty for a CALL
	// of OCPP 2.0.1 or 2.1 that got InternalError, for a fault of the CSMS, or
	// SecurityError, such as before the CSMS accepted the station: the station
	// may send it again with the same message ID (Part 4, section 4.1.4), and
	// the CSMS then handles it as a new one.
	Taken []ocppcore.MessageKey
	// Dropped holds the queued CALLs of the CSMS that the station may no longer
	// get, because the CSMS answered its BootNotification with another status.
	// Session no longer has them. The caller saves Session, calls
	// [Engine.Discard] for each, and tells whoever waits for it.
	Dropped []DroppedCall
	// Session is the session after the message.
	Session ocppcore.Session
}

// DroppedCall is a CALL of the CSMS that never went out.
type DroppedCall struct {
	// Err is the rule that the CALL breaks now. It wraps the same errors as the
	// one of [Engine.Send].
	Err error
	// Call is the CALL. It was not sent, so its SentAt and Deadline are zero.
	Call ocppcore.PendingCall
}

// Errors of the package.
var (
	// ErrIgnored reports a frame with a message type that the version does
	// not have. The receiver "SHALL ignore the message" (OCPP-J section
	// 4.1.3).
	ErrIgnored = errors.New("engine: unknown message type")
	// ErrUnknownVersion reports a WebSocket subprotocol that the Engine does
	// not serve.
	ErrUnknownVersion = errors.New("engine: OCPP version not served")
	// ErrNotRead reports a [Message] that [Engine.Read] did not return for
	// the version of the session.
	ErrNotRead = errors.New("engine: message of another OCPP version")
	// ErrNotCall reports a [Message] for [Engine.Send] that is not a CALL.
	ErrNotCall = errors.New("engine: not a CALL")
	// ErrInvalidCall reports a CALL of the CSMS that breaks a rule of the
	// spec, for example a password that is too short. It is not sent.
	ErrInvalidCall = errors.New("engine: the spec does not allow the CALL")
	// ErrNotAccepted reports a CALL that the CSMS may not send, because it
	// has not accepted the station (OCPP 1.6, section 4.2; OCPP 2.0.1 and
	// 2.1, B02.FR.05 and B03.FR.03).
	ErrNotAccepted = errors.New("engine: the station is not accepted")
	// ErrAlreadyAccepted reports a TriggerMessage.req for a
	// BootNotification.req to a Charge Point that the CSMS has accepted (OCPP
	// 1.6 errata v4.0, item 3.40).
	ErrAlreadyAccepted = errors.New("engine: the station is accepted")
	// ErrTooManyPasswords reports a CALL with a new password for a station that
	// has not answered the last ones. The station can have stored any of them,
	// so the registry keeps them all and takes no more. [registry.Station]
	// tells when they end: see CanProposeKey.
	ErrTooManyPasswords = errors.New(
		"engine: too many password changes wait for the answer of the station",
	)
	// ErrResultRefused reports a CALLRESULTERROR: the station could not
	// process a CALLRESULT of the CSMS (OCPP 2.1 Part 4, section 4.2.3). It
	// gets no answer.
	ErrResultRefused = errors.New("engine: the station refused a CALLRESULT")
	// ErrDropped reports a SEND that the CSMS does not take: it breaks the
	// spec, or the CSMS has not accepted the station. It gets no answer (OCPP
	// 2.1 Part 4, section 4.2.4).
	ErrDropped = errors.New("engine: SEND dropped")
	// ErrWrongSerialNumber reports a BootNotificationRequest whose
	// serialNumber is not the one in the certificate of the station
	// (B01.FR.11). The CSMS closes the connection (B01.FR.12).
	ErrWrongSerialNumber = errors.New(
		"engine: serialNumber is not the commonName of the certificate",
	)
)

// oneLineError is an error with each broken rule of a CALL on one line. The
// version engines put each rule on a line of its own. The users of this package
// show the first line of an error to the CSMS.
type oneLineError struct{ error }

// Error implements error.
func (e oneLineError) Error() string {
	return strings.ReplaceAll(e.error.Error(), "\n", "; ")
}

// Unwrap returns the error of the version engine.
func (e oneLineError) Unwrap() error {
	return e.error
}

// MalformedError reports a frame that is not a valid OCPP-J message. The
// frame has no more effect.
type MalformedError struct {
	// Err is the rule that the frame breaks.
	Err error
	// Reply is the frame that answers the malformed one: a CALLERROR for a
	// CALL, a CALLRESULTERROR for a CALLRESULT of OCPP 2.1, or nil when the
	// spec asks for no answer. The caller writes it to the wire.
	Reply []byte
	// AnswerTo is the message ID of the CALL of the CSMS that a malformed
	// CALLRESULT or CALLERROR answers, or empty. No other answer comes, so the
	// caller ends that CALL with [ocppcore.Session.Resolve].
	AnswerTo string
}

// Error implements error.
func (e *MalformedError) Error() string {
	return "engine: malformed OCPP-J message: " + e.Err.Error()
}

// Unwrap returns Err.
func (e *MalformedError) Unwrap() error {
	return e.Err
}
