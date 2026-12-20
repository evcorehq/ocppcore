package ocppcore

import "errors"

var (
	// ErrCallInFlight means a CALL is still pending in the same direction.
	// "A Charging Station or CSMS SHALL NOT send a CALL message to the other
	// party unless the CALL message it sent before has been responded to or
	// has timed out" (OCPP 2.0.1 and 2.1 Part 4 section 4.1.1; OCPP-J 1.6
	// section 4.1.1 says SHOULD NOT).
	ErrCallInFlight = errors.New(
		"ocppcore: a CALL is already pending in this direction",
	)

	// ErrNoPendingCall means no pending CALL has the given message ID, so a
	// CALLRESULT or CALLERROR does not answer any CALL. Its message ID "MUST
	// be equal to that of the CALL message" it answers (OCPP-J 1.6 section
	// 4.1.4).
	ErrNoPendingCall = errors.New(
		"ocppcore: no pending CALL has this message ID",
	)

	// ErrEmptyMessageId means the message ID is the empty string.
	ErrEmptyMessageId = errors.New(
		"ocppcore: empty message ID",
	)

	// ErrInvalidDirection means a Direction is not one of the constants.
	ErrInvalidDirection = errors.New(
		"ocppcore: invalid direction",
	)

	// ErrNoSession means the store holds no session for the station.
	ErrNoSession = errors.New(
		"ocppcore: no session for this station",
	)

	// ErrDuplicateMessageId means the message ID was already used by the
	// same sender on the same connection. "A message ID for a CALL message
	// MUST be different from all message IDs previously used by the same
	// sender for CALL messages on the same WebSocket connection" (OCPP-J 1.6
	// section 4.1.4).
	ErrDuplicateMessageId = errors.New(
		"ocppcore: message ID already used on this connection",
	)
)
