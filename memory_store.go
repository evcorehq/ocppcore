package ocppcore

import (
	"context"
	"sync"
)

// MemoryStore is a [SessionStore] and a [MessageIdStore] that keeps
// everything in memory. It suits tests, and programs that run one process
// and accept that a restart drops every session. It is safe for concurrent
// use. The zero value is ready to use.
//
// Delete also forgets the message IDs of the connection it names, even when
// a newer connection holds the session, so the store does not grow with
// closed connections.
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[string]Session
	seen     map[MessageKey]struct{}
}

var (
	_ SessionStore   = (*MemoryStore)(nil)
	_ MessageIdStore = (*MemoryStore)(nil)
)

// Load implements [SessionStore].
func (m *MemoryStore) Load(
	_ context.Context,
	identity string,
) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	session, ok := m.sessions[identity]
	if !ok {
		return Session{}, ErrNoSession
	}

	return session, nil
}

// Save implements [SessionStore].
func (m *MemoryStore) Save(_ context.Context, session Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.sessions == nil {
		m.sessions = make(map[string]Session)
	}

	m.sessions[session.Identity] = session

	return nil
}

// Delete implements [SessionStore].
func (m *MemoryStore) Delete(
	_ context.Context,
	identity, connectionId string,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for key := range m.seen {
		if key.Identity == identity && key.ConnectionId == connectionId {
			delete(m.seen, key)
		}
	}

	session, ok := m.sessions[identity]
	if !ok || session.ConnectionId != connectionId {
		return ErrNoSession
	}

	delete(m.sessions, identity)

	return nil
}

// Remember implements [MessageIdStore].
func (m *MemoryStore) Remember(_ context.Context, key MessageKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.seen[key]; ok {
		return ErrDuplicateMessageId
	}

	if m.seen == nil {
		m.seen = make(map[MessageKey]struct{})
	}

	m.seen[key] = struct{}{}

	return nil
}
