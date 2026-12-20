package ocppcore

import "time"

// Session is the OCPP-J state of one station connection: who is connected,
// over which connection and subprotocol, and the pending CALL of each
// [Direction].
//
// A Session is a value. Its methods return a new Session and never change
// the receiver, so the caller loads it from a [SessionStore], applies one
// message and saves the result. The package keeps no Session in memory,
// which lets any core instance serve any station.
type Session struct {
	// Identity is the station identity: the last segment of the URL path
	// of the WebSocket connection (OCPP-J 1.6 section 3.1.1).
	Identity string
	// ConnectionId names the WebSocket connection. The caller picks it and
	// gives every connection a new one. Message IDs are unique per
	// connection, and a newer connection of the same station replaces the
	// session of an older one.
	ConnectionId string
	// Subprotocol is the WebSocket subprotocol agreed for the connection,
	// such as "ocpp1.6" or "ocpp2.0.1". The package never reads it.
	Subprotocol string
	// ConnectedAt is when the connection was accepted.
	ConnectedAt time.Time
	// Timeout is how long a CALL in either direction waits for its answer
	// on this connection. Zero means [ResponseTimeout]. The spec leaves the
	// value to the implementation and lets it depend on the network: OCPP
	// 1.6 errata v4.0 item 3.82 adds the MessageTimeout configuration key,
	// and OCPP 2.0.1 sets messageTimeout in each NetworkConnectionProfile.
	// The caller sets the value the station is configured with.
	Timeout time.Duration
	// ToStation is the pending CALL that the CSMS sent to the station.
	ToStation PendingCall
	// FromStation is the pending CALL that the station sent to the CSMS.
	FromStation PendingCall
}

// Pending returns the pending CALL of the direction, and false when no CALL
// is pending in that direction or the direction is not one of the
// constants.
func (s Session) Pending(direction Direction) (PendingCall, bool) {
	call := s.callOf(direction)

	return call, !call.IsZero()
}

// Begin records the CALL with the given message ID and Action, sent at now
// in the direction, and returns the new Session.
//
// It returns [ErrCallInFlight] when a CALL is still pending in the
// direction and has not timed out at now. A CALL that has timed out is
// replaced. It returns [ErrEmptyMessageId] for an empty message ID and
// [ErrInvalidDirection] when the direction is not one of the constants. On
// an error the returned Session is s.
func (s Session) Begin(
	direction Direction,
	messageId, action string,
	now time.Time,
) (Session, error) {
	if !direction.valid() {
		return s, ErrInvalidDirection
	}

	if messageId == "" {
		return s, ErrEmptyMessageId
	}

	current := s.callOf(direction)
	if !current.IsZero() && !current.TimedOut(now) {
		return s, ErrCallInFlight
	}

	return s.withPending(direction, PendingCall{
		MessageId: messageId,
		Action:    action,
		SentAt:    now,
		Deadline:  now.Add(s.timeout()),
	}), nil
}

// Resolve ends the pending CALL of the direction that the CALLRESULT or
// CALLERROR with the given message ID answers. It returns the new Session
// and the CALL that was pending, so the caller knows its Action.
//
// It returns [ErrNoPendingCall] when no CALL is pending in the direction
// or its message ID differs, and [ErrInvalidDirection] when the direction
// is not one of the constants. On an error the returned Session is s.
//
// Resolve does not check the deadline: a late answer still ends the CALL.
// Call [Session.Expire] first to drop the CALLs that have timed out.
func (s Session) Resolve(
	direction Direction,
	messageId string,
) (Session, PendingCall, error) {
	if !direction.valid() {
		return s, PendingCall{}, ErrInvalidDirection
	}

	call := s.callOf(direction)
	if call.IsZero() || call.MessageId != messageId {
		return s, PendingCall{}, ErrNoPendingCall
	}

	return s.withPending(direction, PendingCall{}), call, nil
}

// Expire drops every pending CALL that has timed out at now. It returns
// the new Session and the CALLs it dropped, CSMSToStation first.
func (s Session) Expire(now time.Time) (Session, []PendingCall) {
	var expired []PendingCall

	for _, direction := range []Direction{CSMSToStation, StationToCSMS} {
		call := s.callOf(direction)
		if call.TimedOut(now) {
			expired = append(expired, call)
			s = s.withPending(direction, PendingCall{})
		}
	}

	return s, expired
}

// timeout returns Timeout, or ResponseTimeout when Timeout is zero or
// negative.
func (s Session) timeout() time.Duration {
	var unset time.Duration
	if s.Timeout <= unset {
		return ResponseTimeout
	}

	return s.Timeout
}

func (s Session) callOf(direction Direction) PendingCall {
	switch direction {
	case CSMSToStation:
		return s.ToStation
	case StationToCSMS:
		return s.FromStation
	default:
		return PendingCall{}
	}
}

// withPending returns s with call as the pending CALL of the direction,
// which must be valid.
func (s Session) withPending(direction Direction, call PendingCall) Session {
	if direction == CSMSToStation {
		s.ToStation = call
	} else {
		s.FromStation = call
	}

	return s
}
