package idempotency

import (
	"context"
	"maps"
	"sync"
	"time"
)

// MemoryStore is an in-process Store for unit tests.
type MemoryStore struct {
	mu   sync.Mutex
	now  func() time.Time
	rows map[[2]string]memRow
}

type memRow struct {
	rec         Record
	lockedUntil time.Time
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{now: time.Now, rows: map[[2]string]memRow{}}
}

// Claim implements Store.
func (m *MemoryStore) Claim(_ context.Context, scope, key, fp string, lease time.Duration) (bool, Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := [2]string{scope, key}
	row, ok := m.rows[id]
	now := m.now()
	if ok && (row.rec.Status != StatusInProgress || row.lockedUntil.After(now) || row.rec.Fingerprint != fp) {
		return false, clone(row.rec), nil
	}
	m.rows[id] = memRow{rec: Record{Fingerprint: fp, Status: StatusInProgress}, lockedUntil: now.Add(lease)}
	return true, Record{}, nil
}

// Complete implements Store.
func (m *MemoryStore) Complete(_ context.Context, scope, key string, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := [2]string{scope, key}
	if _, ok := m.rows[id]; !ok {
		return ErrNotFound
	}
	m.rows[id] = memRow{rec: clone(rec)}
	return nil
}

// Release implements Store.
func (m *MemoryStore) Release(_ context.Context, scope, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := [2]string{scope, key}
	if row, ok := m.rows[id]; ok && row.rec.Status == StatusInProgress {
		delete(m.rows, id)
	}
	return nil
}

func clone(r Record) Record {
	r.Headers = maps.Clone(r.Headers)
	r.Body = append([]byte(nil), r.Body...)
	return r
}
