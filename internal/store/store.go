// Package store is a tiny in-memory record store shared (by type, not by
// process) between the API and worker. In a real system this would be Postgres
// or similar; here it is intentionally minimal so the DevOps concerns stay in
// focus. The worker's job is to refresh the UpdatedAt timestamp of "today"
// records.
package store

import (
	"sync"
	"time"
)

// Record is a single row keyed by ID.
type Record struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store is a concurrency-safe map of records.
type Store struct {
	mu      sync.RWMutex
	records map[string]*Record
	now     func() time.Time // injectable clock for tests
}

// New returns a store seeded with a few "today" records.
func New() *Store {
	s := &Store{records: make(map[string]*Record), now: time.Now}
	base := s.now()
	for _, id := range []string{"rec-1", "rec-2", "rec-3"} {
		s.records[id] = &Record{ID: id, CreatedAt: base, UpdatedAt: base}
	}
	return s
}

// isToday reports whether t falls on the same calendar day as ref.
func isToday(t, ref time.Time) bool {
	ty, tm, td := t.Date()
	ry, rm, rd := ref.Date()
	return ty == ry && tm == rm && td == rd
}

// TouchToday sets UpdatedAt = now on every record created today and returns the
// count updated. This is the worker's job.
func (s *Store) TouchToday() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	n := 0
	for _, r := range s.records {
		if isToday(r.CreatedAt, now) {
			r.UpdatedAt = now
			n++
		}
	}
	return n
}

// List returns a snapshot copy of all records.
func (s *Store) List() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Record, 0, len(s.records))
	for _, r := range s.records {
		out = append(out, *r)
	}
	return out
}
