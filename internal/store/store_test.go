package store

import (
	"testing"
	"time"
)

func TestTouchToday_UpdatesTodaysRecords(t *testing.T) {
	s := New()
	before := time.Now()

	n := s.TouchToday()
	if n != 3 {
		t.Fatalf("expected 3 today-records updated, got %d", n)
	}
	for _, r := range s.List() {
		if r.UpdatedAt.Before(before) {
			t.Errorf("record %s UpdatedAt not refreshed: %v", r.ID, r.UpdatedAt)
		}
	}
}

func TestTouchToday_SkipsOldRecords(t *testing.T) {
	fixed := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	s := &Store{records: map[string]*Record{}, now: func() time.Time { return fixed }}
	// One record created yesterday, one today.
	s.records["old"] = &Record{ID: "old", CreatedAt: fixed.AddDate(0, 0, -1), UpdatedAt: fixed.AddDate(0, 0, -1)}
	s.records["new"] = &Record{ID: "new", CreatedAt: fixed, UpdatedAt: fixed}

	if n := s.TouchToday(); n != 1 {
		t.Fatalf("expected only 1 record touched, got %d", n)
	}
	if got := s.records["old"].UpdatedAt; !got.Equal(fixed.AddDate(0, 0, -1)) {
		t.Errorf("old record should be untouched, got %v", got)
	}
}
