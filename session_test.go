//go:build !functional && !integration

package ocppcore_test

import (
	"slices"
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
)

func TestBeginRecordsPendingCall(t *testing.T) {
	t.Parallel()

	for _, direction := range []ocppcore.Direction{
		toStation,
		fromStation,
	} {
		session := newSession()
		session = begin(t, session, direction, messageIdA, start())
		want := ocppcore.PendingCall{
			MessageId: messageIdA,
			Action:    actionReset,
			SentAt:    start(),
			Deadline:  start().Add(ocppcore.ResponseTimeout),
		}

		got, pending := session.Pending(direction)
		if !pending || got != want {
			t.Errorf("Pending(%v) = %+v, %v; want %+v, true",
				direction, got, pending, want)
		}
	}
}

// CALLs from both parties may cross (OCPP-J 1.6 section 4.1.1, NOTE).
func TestBeginKeepsDirectionsApart(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())
	session = begin(t, session, fromStation, messageIdB, start())

	if session.ToStation.MessageId != messageIdA ||
		session.FromStation.MessageId != messageIdB {
		t.Errorf("session = %+v, want one CALL in each direction", session)
	}
}

func TestBeginCallInFlight(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())
	justBefore := start().Add(ocppcore.ResponseTimeout - time.Nanosecond)

	got, err := session.Begin(
		toStation, messageIdB, actionReset, justBefore,
	)
	wantError(t, err, ocppcore.ErrCallInFlight)

	if got != session {
		t.Error("Begin changed the session on error")
	}
}

func TestBeginReplacesTimedOutCall(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())
	deadline := start().Add(ocppcore.ResponseTimeout)
	session = begin(t, session, toStation, messageIdB, deadline)

	if session.ToStation.MessageId != messageIdB {
		t.Errorf("pending = %+v, want %q", session.ToStation, messageIdB)
	}
}

func TestBeginInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		direction ocppcore.Direction
		messageId string
		want      error
	}{
		{
			name:      "zero direction",
			direction: zeroDirection,
			messageId: messageIdA,
			want:      ocppcore.ErrInvalidDirection,
		},
		{
			name:      "unknown direction",
			direction: unknownDirection,
			messageId: messageIdA,
			want:      ocppcore.ErrInvalidDirection,
		},
		{
			name:      "empty message ID",
			direction: toStation,
			messageId: "",
			want:      ocppcore.ErrEmptyMessageId,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			session := newSession()
			got, err := session.Begin(
				test.direction, test.messageId, actionReset, start(),
			)
			wantError(t, err, test.want)

			if got != session {
				t.Error("Begin changed the session on error")
			}
		})
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, fromStation, messageIdA, start())

	got, call, err := session.Resolve(fromStation, messageIdA)
	wantNoError(t, err)

	if call != session.FromStation {
		t.Errorf("call = %+v, want %+v", call, session.FromStation)
	}

	_, pending := got.Pending(fromStation)
	if pending {
		t.Error("Pending after Resolve = true, want false")
	}
}

// Resolve ignores the deadline: dropping a late CALL is Expire's job.
func TestResolveLateAnswer(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())

	_, _, err := session.Resolve(toStation, messageIdA)
	wantNoError(t, err)
}

func TestResolveErrors(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())
	tests := []struct {
		name      string
		direction ocppcore.Direction
		messageId string
		want      error
	}{
		{
			name:      "other message ID",
			direction: toStation,
			messageId: messageIdB,
			want:      ocppcore.ErrNoPendingCall,
		},
		{
			name:      "nothing pending",
			direction: fromStation,
			messageId: messageIdA,
			want:      ocppcore.ErrNoPendingCall,
		},
		{
			name:      "empty message ID",
			direction: toStation,
			messageId: "",
			want:      ocppcore.ErrNoPendingCall,
		},
		{
			name:      "invalid direction",
			direction: zeroDirection,
			messageId: messageIdA,
			want:      ocppcore.ErrInvalidDirection,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, call, err := session.Resolve(test.direction, test.messageId)
			wantError(t, err, test.want)

			if got != session || !call.IsZero() {
				t.Errorf("Resolve = %+v, %+v; want s, zero", got, call)
			}
		})
	}
}

func TestExpireOneDirection(t *testing.T) {
	t.Parallel()

	later := start().Add(time.Second)
	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())
	session = begin(t, session, fromStation, messageIdB, later)

	got, expired := session.Expire(start().Add(ocppcore.ResponseTimeout))

	want := []ocppcore.PendingCall{session.ToStation}
	if !slices.Equal(expired, want) {
		t.Errorf("expired = %+v, want %+v", expired, want)
	}

	if !got.ToStation.IsZero() || got.FromStation != session.FromStation {
		t.Errorf("session = %+v, want only %q pending", got, messageIdB)
	}
}

func TestExpireBothDirections(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, fromStation, messageIdB, start())
	session = begin(t, session, toStation, messageIdA, start())

	got, expired := session.Expire(start().Add(ocppcore.ResponseTimeout))

	want := []ocppcore.PendingCall{session.ToStation, session.FromStation}
	if !slices.Equal(expired, want) {
		t.Errorf("expired = %+v, want %+v (CSMSToStation first)", expired, want)
	}

	if got != newSession() {
		t.Errorf("session = %+v, want nothing pending", got)
	}
}

func TestExpireNothing(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())

	got, expired := session.Expire(start())
	if expired != nil || got != session {
		t.Errorf("Expire = %+v, %+v; want the session, nil", got, expired)
	}
}

func TestPendingInvalidDirection(t *testing.T) {
	t.Parallel()

	session := newSession()
	session = begin(t, session, toStation, messageIdA, start())

	call, pending := session.Pending(unknownDirection)
	if pending || !call.IsZero() {
		t.Errorf("Pending = %+v, %v; want zero, false", call, pending)
	}
}

func TestPendingCallTimedOut(t *testing.T) {
	t.Parallel()

	var zero ocppcore.PendingCall
	if zero.TimedOut(start().Add(time.Hour)) {
		t.Error("the zero PendingCall timed out")
	}

	call := ocppcore.PendingCall{
		MessageId: messageIdA,
		Action:    actionReset,
		SentAt:    start(),
		Deadline:  start().Add(time.Second),
	}

	if call.TimedOut(start()) {
		t.Error("TimedOut before the deadline = true, want false")
	}

	if !call.TimedOut(call.Deadline) {
		t.Error("TimedOut at the deadline = false, want true")
	}
}

// The station's configured timeout replaces ResponseTimeout (OCPP 1.6
// errata v4.0 item 3.82; OCPP 2.0.1 NetworkConnectionProfileType).
func TestBeginUsesSessionTimeout(t *testing.T) {
	t.Parallel()

	const timeout = 2 * time.Minute

	session := newSession()
	session.Timeout = timeout
	session = begin(t, session, toStation, messageIdA, start())

	if want := start().Add(timeout); session.ToStation.Deadline != want {
		t.Errorf("Deadline = %v, want %v", session.ToStation.Deadline, want)
	}

	_, expired := session.Expire(start().Add(ocppcore.ResponseTimeout))
	if expired != nil {
		t.Errorf("expired at ResponseTimeout = %+v, want nil", expired)
	}
}

func TestBeginNegativeTimeout(t *testing.T) {
	t.Parallel()

	session := newSession()
	session.Timeout = -time.Second
	session = begin(t, session, toStation, messageIdA, start())

	want := start().Add(ocppcore.ResponseTimeout)
	if session.ToStation.Deadline != want {
		t.Errorf("Deadline = %v, want %v", session.ToStation.Deadline, want)
	}
}
