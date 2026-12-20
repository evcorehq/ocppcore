package ocppcore

import "context"

// SessionStore keeps the [Session] of each connected station outside the
// process, so that the core holds no state in memory. The engine's
// PostgreSQL adapter implements it; [MemoryStore] is the in-memory one.
//
// Each method returns [ErrNoSession] where it says so, and any other error
// from the backend as it is.
type SessionStore interface {
	// Load returns the session of the station with the given identity, or
	// ErrNoSession.
	Load(ctx context.Context, identity string) (Session, error)
	// Save stores s. It replaces the session that has the same Identity,
	// whatever its ConnectionId, so a newer connection replaces an older
	// one.
	Save(ctx context.Context, s Session) error
	// Delete removes the session of the station only when its ConnectionId
	// equals connectionId, so that closing an older connection never
	// removes the session of a newer one. It returns ErrNoSession when no
	// session matches.
	Delete(ctx context.Context, identity, connectionId string) error
}

// MessageKey names one message ID used by one sender on one connection.
// The message ID rule holds per sender and per WebSocket connection
// (OCPP-J 1.6 section 4.1.4).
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

// MessageIdStore remembers the message IDs of the CALLs taken, so that a
// CALL delivered twice is applied once. The link between gateway and core
// delivers each message at least once, so a repeat can happen.
type MessageIdStore interface {
	// Remember records key. It returns [ErrDuplicateMessageId] when key was
	// recorded before, and any other error from the backend as it is.
	Remember(ctx context.Context, key MessageKey) error
}
