package ocppcore

import (
	"context"
	"strings"
	"sync"
)

// MemoryStore is a [SessionStore] that keeps everything in memory. It
// suits tests, and programs that run one process and accept that a restart
// drops every session. It is safe for concurrent use. The zero value is
// ready to use.
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[string]Session
	seen     map[MessageKey]struct{}
}

var _ SessionStore = (*MemoryStore)(nil)

// Load implements [SessionStore].
func (m *MemoryStore) Load(
	_ context.Context,
	identity string,
) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	session, ok := m.sessions[strings.ToLower(identity)]
	if !ok {
		return Session{}, ErrNoSession
	}

	return session.clone(), nil
}

// Seen implements [SessionStore].
func (m *MemoryStore) Seen(_ context.Context, key MessageKey) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ok := m.seen[key.normal()]

	return ok, nil
}

// Save implements [SessionStore].
func (m *MemoryStore) Save(
	_ context.Context,
	session Session,
	taken ...MessageKey,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	station := strings.ToLower(session.Identity)
	if stored, ok := m.sessions[station]; ok &&
		stored.ConnectedAt.After(session.ConnectedAt) {
		return ErrStaleConnection
	}

	for _, key := range taken {
		if _, ok := m.seen[key.normal()]; ok {
			return ErrDuplicateMessageId
		}
	}

	if m.sessions == nil {
		m.sessions = make(map[string]Session)
		m.seen = make(map[MessageKey]struct{})
	}

	for _, key := range taken {
		m.seen[key.normal()] = struct{}{}
	}

	m.sessions[station] = session.clone()

	return nil
}

// Delete implements [SessionStore].
func (m *MemoryStore) Delete(
	_ context.Context,
	identity, connectionId string,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	station := strings.ToLower(identity)

	for key := range m.seen {
		if key.Identity == station && key.ConnectionId == connectionId {
			delete(m.seen, key)
		}
	}

	session, ok := m.sessions[station]
	if !ok || session.ConnectionId != connectionId {
		return ErrNoSession
	}

	delete(m.sessions, station)

	return nil
}

// normal returns key with its identity in lower case, the form MemoryStore
// keeps.
func (key MessageKey) normal() MessageKey {
	key.Identity = strings.ToLower(key.Identity)

	return key
}
