package ocppcore

import (
	"slices"
	"time"
)

// notFound is what slices.IndexFunc returns when nothing matches.
const notFound = -1

// Session is the OCPP-J state of one station connection: who is connected,
// over which connection and subprotocol, the CALLs in flight in each
// direction and the frames waiting for the wire.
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
	// ConnectedAt is when the connection was accepted. The package never
	// compares it: the newest connection is the one of the latest Connect
	// in the order the caller handles the station's messages, never the
	// later time (engine ADR 0030 section 4), because the clocks of two
	// gateway nodes can differ.
	ConnectedAt time.Time
	// Timeout is how long a CALL in either direction waits for its answer
	// on this connection. Zero means [ResponseTimeout]. The spec leaves the
	// value to the implementation and lets it depend on the network: OCPP
	// 1.6 errata v4.0 item 3.82 adds the MessageTimeout configuration key,
	// and OCPP 2.0.1 sets messageTimeout in each NetworkConnectionProfile.
	// The caller sets the value the station is configured with.
	Timeout time.Duration
	// ToStation is the CALL that the CSMS sent to the station and that
	// waits for its answer. The zero value means none. The CSMS has at most
	// one: the next CALL waits in Outbox (OCPP-J 1.6 section 4.1.1).
	ToStation PendingCall
	// FromStation holds the CALLs that the station sent and that the CSMS
	// has not answered yet, oldest first. A station should send one at a
	// time, but the spec gives no rule for the party that receives a
	// second one, so the CSMS takes and answers each (see
	// [Session.Receive]).
	FromStation []PendingCall
	// Outbox holds the CALLs that wait for their turn on the wire and the
	// answers that the caller has not reported as written, in the order
	// they were added. [Session.Flush] takes out a CALL, and
	// [Session.Written] takes out an answer.
	Outbox []Outgoing
}

// Outgoing is one frame that the CSMS sends to the station: a CALL, or the
// CALLRESULT or CALLERROR that answers a CALL of the station. The package
// keeps the frame as text and never reads it.
type Outgoing struct {
	// Call is true for a CALL, and false for a CALLRESULT or CALLERROR.
	Call bool
	// MessageId is the message ID of the frame.
	MessageId string
	// Action is the Action of a CALL, and empty for an answer.
	Action string
	// Frame is the OCPP-J message, as the caller wrote it.
	Frame string
}

// Receive records the CALL with the given message ID and Action that the
// station sent, received at now, and returns the new Session. The CSMS
// answers it with [Session.Answer].
//
// A station "SHOULD NOT send a CALL message to the other party unless all
// the CALL messages it sent before have been responded to or have timed
// out" (OCPP-J 1.6 section 4.1.1; OCPP 2.0.1 and 2.1 say SHALL NOT). The
// rule binds the sender, and the spec gives none for the receiver. So
// Receive takes a CALL while another CALL of the station is pending, and
// the CSMS answers both. The station's own timeout may be shorter than
// that of the Session, so its second CALL can be legal on its side.
//
// It returns [ErrEmptyMessageId] for an empty message ID and
// [ErrDuplicateMessageId] when a pending CALL of the station has the same
// message ID (OCPP-J 1.6 section 4.1.4). On an error the returned Session
// is s.
func (s Session) Receive(
	messageId, action string,
	now time.Time,
) (Session, error) {
	if messageId == "" {
		return s, ErrEmptyMessageId
	}

	if slices.ContainsFunc(s.FromStation, hasMessageId(messageId)) {
		return s, ErrDuplicateMessageId
	}

	s.FromStation = append(slices.Clip(s.FromStation), s.pendingCall(
		messageId, action, now,
	))

	return s, nil
}

// Answer ends the pending CALL of the station with the given message ID
// and puts the frame of its CALLRESULT or CALLERROR in the outbox. It
// returns the new Session and the CALL it answers, so the caller knows its
// Action.
//
// It returns [ErrNoPendingCall] when no pending CALL of the station has the
// message ID: the CALL was answered before, or it timed out and
// [Session.Expire] dropped it. The caller then drops the frame: the station
// has stopped waiting for it. On an error the returned Session is s.
func (s Session) Answer(
	messageId, frame string,
) (Session, PendingCall, error) {
	index := slices.IndexFunc(s.FromStation, hasMessageId(messageId))
	if index == notFound {
		return s, PendingCall{}, ErrNoPendingCall
	}

	call := s.FromStation[index]
	s.FromStation = slices.DeleteFunc(
		slices.Clone(s.FromStation), hasMessageId(messageId),
	)
	s.Outbox = append(slices.Clip(s.Outbox), Outgoing{
		Call:      false,
		MessageId: messageId,
		Action:    "",
		Frame:     frame,
	})

	return s, call, nil
}

// Enqueue puts a CALL of the CSMS in the outbox and returns the new
// Session. [Session.Flush] sends it once no other CALL of the CSMS waits
// for its answer, so the CSMS keeps one CALL in flight (OCPP-J 1.6 section
// 4.1.1). Queued CALLs go out in the order they were queued.
//
// It returns [ErrEmptyMessageId] for an empty message ID and
// [ErrDuplicateMessageId] when the CALL in flight or a queued CALL has the
// same message ID (OCPP-J 1.6 section 4.1.4). On an error the returned
// Session is s.
func (s Session) Enqueue(
	messageId, action, frame string,
) (Session, error) {
	if messageId == "" {
		return s, ErrEmptyMessageId
	}

	if s.ToStation.MessageId == messageId ||
		slices.ContainsFunc(s.Outbox, func(out Outgoing) bool {
			return out.Call && out.MessageId == messageId
		}) {
		return s, ErrDuplicateMessageId
	}

	s.Outbox = append(slices.Clip(s.Outbox), Outgoing{
		Call:      true,
		MessageId: messageId,
		Action:    action,
		Frame:     frame,
	})

	return s, nil
}

// Cancel takes a queued CALL of the CSMS out of the outbox before it goes
// on the wire, and returns the new Session. The caller cancels a CALL that
// nobody waits for any more, so the station never acts on it.
//
// It returns [ErrNoPendingCall] when no queued CALL has the message ID. A
// CALL that [Session.Flush] returned before is on the wire and cannot be
// taken back: it stays in flight until [Session.Resolve] or
// [Session.Expire] ends it. On an error the returned Session is s.
func (s Session) Cancel(messageId string) (Session, error) {
	index := slices.IndexFunc(s.Outbox, func(out Outgoing) bool {
		return out.Call && out.MessageId == messageId
	})
	if index == notFound {
		return s, ErrNoPendingCall
	}

	s.Outbox = slices.Delete(slices.Clone(s.Outbox), index, index+1)

	return s, nil
}

// Flush returns the frames that may go on the wire at now, in the order
// they were added, and the new Session. The caller saves that Session,
// writes the frames in that order, passes them to [Session.Written] and
// saves again.
//
// Every answer goes out: the station waits for it. It stays in the outbox
// until Written drops it, and each Flush until then returns it again. So a
// process that stops between the save and the write loses no answer. An
// answer can then reach the wire twice; the station matches the first to
// its CALL by the message ID (OCPP-J 1.6 section 4.1.4), and the second
// matches no pending CALL.
//
// A CALL goes out only when no other CALL of the CSMS waits for its
// answer. It then leaves the outbox and becomes [Session.ToStation], with
// its deadline counted from now. At most one CALL goes out, and the CALLs
// behind it keep their order. So an answer that was added before a CALL
// reaches the wire before it. Flush returns a CALL only once, because the
// station could act on it twice. When the process stops before it writes
// the CALL, the CALL times out.
//
// Flush does not drop a CALL that timed out: call [Session.Expire] first,
// so that the next CALL can go.
func (s Session) Flush(now time.Time) (Session, []Outgoing) {
	var (
		ready []Outgoing
		kept  []Outgoing
	)

	for _, out := range s.Outbox {
		switch {
		case !out.Call:
			ready = append(ready, out)
			kept = append(kept, out)
		case s.ToStation.IsZero():
			ready = append(ready, out)
			s.ToStation = s.pendingCall(out.MessageId, out.Action, now)
		default:
			kept = append(kept, out)
		}
	}

	s.Outbox = kept

	return s, ready
}

// Written drops from the outbox the answers in frames, which the caller
// wrote to the wire, and returns the new Session. The caller passes the
// frames that [Session.Flush] returned, or the first of them when a write
// failed. Written ignores the CALLs in frames: they left the outbox in
// Flush.
func (s Session) Written(frames []Outgoing) Session {
	s.Outbox = slices.DeleteFunc(
		slices.Clone(s.Outbox),
		func(out Outgoing) bool {
			return !out.Call && slices.Contains(frames, out)
		},
	)

	return s
}

// Resolve ends the CALL in flight that the CALLRESULT or CALLERROR of the
// station with the given message ID answers. It returns the new Session
// and the CALL that was pending, so the caller knows its Action. The next
// queued CALL goes out at the next [Session.Flush].
//
// It returns [ErrNoPendingCall] when no CALL of the CSMS is in flight or
// its message ID differs: a CALLRESULT or CALLERROR "MUST" carry the
// message ID of the CALL it answers (OCPP-J 1.6 section 4.1.4). On an error
// the returned Session is s.
//
// Resolve does not check the deadline: a late answer still ends the CALL.
// Call [Session.Expire] first to drop the CALLs that have timed out.
func (s Session) Resolve(messageId string) (Session, PendingCall, error) {
	call := s.ToStation
	if call.IsZero() || call.MessageId != messageId {
		return s, PendingCall{}, ErrNoPendingCall
	}

	s.ToStation = PendingCall{}

	return s, call, nil
}

// Expire drops every pending CALL that has timed out at now, in either
// direction. It returns the new Session and the CALLs it dropped: the CALL
// of the CSMS first, then those of the station, oldest first.
//
// A CALL has timed out when "it has not been responded to, and an
// implementation-dependent timeout interval has elapsed since the message
// was sent" (OCPP-J 1.6 section 4.1.1). A dropped CALL of the station gets
// no answer: [Session.Answer] refuses it.
func (s Session) Expire(now time.Time) (Session, []PendingCall) {
	var expired []PendingCall

	if s.ToStation.TimedOut(now) {
		expired = append(expired, s.ToStation)
		s.ToStation = PendingCall{}
	}

	var kept []PendingCall

	for _, call := range s.FromStation {
		if call.TimedOut(now) {
			expired = append(expired, call)
		} else {
			kept = append(kept, call)
		}
	}

	if len(kept) < len(s.FromStation) {
		s.FromStation = kept
	}

	return s, expired
}

// Deadline returns the earliest deadline of the pending CALLs, and false
// when no CALL is pending. The caller calls [Session.Expire] at that time,
// so a CALL that gets no answer times out on time.
func (s Session) Deadline() (time.Time, bool) {
	var (
		earliest time.Time
		found    bool
	)

	calls := s.FromStation
	if !s.ToStation.IsZero() {
		calls = append([]PendingCall{s.ToStation}, calls...)
	}

	for _, call := range calls {
		if !found || call.Deadline.Before(earliest) {
			earliest, found = call.Deadline, true
		}
	}

	return earliest, found
}

// CheckConnection returns [ErrStaleConnection] when connectionId is not
// the connection of the Session, and nil when it is. The caller checks
// every message of the station with it before it applies the message, so
// that late messages of a replaced connection are dropped (engine ADR
// 0013).
func (s Session) CheckConnection(connectionId string) error {
	if connectionId != s.ConnectionId {
		return ErrStaleConnection
	}

	return nil
}

// Unanswered returns the CALLs of the CSMS that the station will never
// answer once the connection of the Session is closed or replaced: the
// CALL in flight, then the queued CALLs in order. A queued CALL never went
// on the wire, so its SentAt and Deadline are zero. A new connection starts
// with an empty Session, and the caller reports each of these CALLs as
// failed.
func (s Session) Unanswered() []PendingCall {
	var calls []PendingCall
	if !s.ToStation.IsZero() {
		calls = append(calls, s.ToStation)
	}

	for _, out := range s.Outbox {
		if out.Call {
			calls = append(calls, PendingCall{
				MessageId: out.MessageId,
				Action:    out.Action,
				SentAt:    time.Time{},
				Deadline:  time.Time{},
			})
		}
	}

	return calls
}

// clone returns s with its own copy of every slice, so that a change to
// one never shows in the other.
func (s Session) clone() Session {
	s.FromStation = slices.Clone(s.FromStation)
	s.Outbox = slices.Clone(s.Outbox)

	return s
}

// pendingCall returns the PendingCall of a CALL sent at now, with the
// deadline of the Session.
func (s Session) pendingCall(
	messageId, action string,
	now time.Time,
) PendingCall {
	return PendingCall{
		MessageId: messageId,
		Action:    action,
		SentAt:    now,
		Deadline:  now.Add(s.timeout()),
	}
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

// hasMessageId returns a test for a PendingCall with the message ID.
func hasMessageId(messageId string) func(PendingCall) bool {
	return func(call PendingCall) bool {
		return call.MessageId == messageId
	}
}
