package ocppcore

import "context"

// SessionStore keeps the [Session] of each connected station outside the
// process, so that the core holds no state in memory. It also remembers the
// message IDs of the CALLs taken on each connection, so that a CALL
// delivered twice is applied once: the link between gateway and core
// delivers each message at least once. [MemoryStore] keeps it in
// memory. A program with a database implements the port and checks it with
// package storetest.
//
// Save stores a Session and records the message ID of the CALL that
// changed it in one atomic step. A process that stops before Save has
// recorded nothing, so the next delivery of the CALL applies it. A process
// that stops after Save has applied it, so the next delivery is a repeat.
//
// The caller handles one message in this order: [SessionStore.Seen], to
// spot a repeat early; Load;
// [Session.Expire];
// the method of the message ([Session.Receive], [Session.Answer],
// [Session.Enqueue] or [Session.Resolve]); [Session.CancelLate];
// [Session.Flush]; Save with the message's key; it writes the frames that Flush
// returned; and Save again with the Session that [Session.Written] returns.
//
// A repeat can mean that an earlier process stopped after Save and before
// it wrote the answer. So for a repeat the caller skips the method of the
// message and still does the other steps, with no key to Save. Flush then
// returns the answers that were never reported as written. In OCPP 2.0.1 and
// 2.1 a repeat can also come from the station, which got no answer in time.
// There the caller calls [Session.Repeat], so that Flush returns the answer
// again.
//
// A store compares station identities without regard to case: "CS001"
// and "cs001" are the same station.
//
// Save refuses a Session that changed in the store since the caller loaded it.
// So a process that lost its hold on the station, for example because it
// stopped for a while, never undoes the work of another one.
//
// Each method returns [ErrNoSession], [ErrDuplicateMessageId] or
// [ErrConflict] where it says so, and any other error from the backend as it
// is.
type SessionStore interface {
	// Load returns the session of the station with the given identity, or
	// ErrNoSession.
	Load(ctx context.Context, identity string) (Session, error)
	// Seen reports whether key was recorded by an earlier Save. It changes
	// nothing.
	Seen(ctx context.Context, key MessageKey) (bool, error)
	// Save stores s and records every key in taken, in one atomic step. It
	// returns s with the new Revision, for the next Save. The new Revision is
	// one that no session of the station had before, also not one that Delete
	// removed: otherwise an old copy could replace the session of a newer
	// connection.
	//
	// It replaces the session that has the same Identity, whatever its
	// ConnectionId. So for a new connection the caller gives the new Session
	// the Revision of the old one. When a key in taken was recorded before,
	// Save stores nothing and returns ErrDuplicateMessageId. When the stored
	// session has another Revision than s, it stores nothing and returns
	// ErrConflict. A station without a stored session has Revision 0.
	Save(
		ctx context.Context, s Session, taken ...MessageKey,
	) (Session, error)
	// Delete forgets the message IDs recorded for the connection
	// connectionId of the station, so the store does not grow with closed
	// connections. It removes the session of the station only when its
	// ConnectionId equals connectionId, so that closing an older connection
	// never removes the session of a newer one, and returns ErrNoSession
	// when no session matches.
	Delete(ctx context.Context, identity, connectionId string) error
}

// MessageKey names one message ID used by one sender on one connection. In OCPP
// 1.6 a message ID must differ from all that the same sender used before "on
// the same WebSocket connection" (OCPP-J 1.6 section 4.1.4). In OCPP 2.0.1 and
// 2.1 it must differ from all used "on any WebSocket connection using the same
// unique Charging Station identifier" (Part 4, section 4.1.4). A store
// remembers the IDs of one connection on purpose, so that it does not grow for
// ever: the caller makes the IDs of the CSMS unique.
type MessageKey struct {
	// Identity is the station identity.
	Identity string
	// ConnectionId is the connection, as in [Session].
	ConnectionId string
	// Sender is the direction of the message: StationToCSMS for a CALL the
	// station sent.
	Sender Direction
	// MessageId is the message ID.
	MessageId string
}
