package ocppcore

import "time"

// PendingCall is a CALL that has not been responded to and has not timed
// out yet. Its zero value means that no CALL is pending.
type PendingCall struct {
	// MessageId is the message ID of the CALL. The CALLRESULT or CALLERROR
	// that answers it carries the same message ID.
	MessageId string
	// Action is the Action of the CALL, as sent. The package never reads
	// it: it keeps it so that the caller can decode the CALLRESULT, which
	// carries no Action.
	Action string
	// Caller names who waits for the answer, as [Outgoing] gives it. It is
	// empty for a CALL of the station.
	Caller string
	// SentAt is when the CALL was sent.
	SentAt time.Time
	// Deadline is when the CALL times out: SentAt plus the timeout of the
	// [Session].
	Deadline time.Time
}

// IsZero reports whether p is the zero value, so no CALL is pending.
func (p PendingCall) IsZero() bool {
	return p.MessageId == ""
}

// TimedOut reports whether the CALL has timed out at now. A CALL times out
// when it "has not been responded to, and an implementation-dependent
// timeout interval has elapsed since the message was sent" (OCPP-J 1.6
// section 4.1.1). The zero PendingCall never times out.
func (p PendingCall) TimedOut(now time.Time) bool {
	return !p.IsZero() && !now.Before(p.Deadline)
}
