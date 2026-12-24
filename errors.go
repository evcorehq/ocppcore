package ocppcore

import "errors"

var (
	// ErrNoPendingCall means no pending CALL has the given message ID, so a
	// CALLRESULT or CALLERROR does not answer any CALL. Its message ID "MUST
	// be equal to that of the CALL message" it answers (OCPP-J 1.6 section
	// 4.1.4). [Session.Cancel] returns it when no queued CALL has the
	// message ID.
	ErrNoPendingCall = errors.New(
		"ocppcore: no pending CALL has this message ID",
	)

	// ErrEmptyMessageId means the message ID is the empty string.
	ErrEmptyMessageId = errors.New(
		"ocppcore: empty message ID",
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

	// ErrStaleConnection means the message belongs to an older connection
	// of the station. When a station connects again, the
	// newest connection wins and the old one is closed (engine ADR 0013), so
	// what the old connection still sends is dropped.
	ErrStaleConnection = errors.New(
		"ocppcore: connection replaced by a newer one",
	)
)
