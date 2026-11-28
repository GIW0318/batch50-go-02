package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch50-go-data-analysis2-03"
)

func sessionLimits() impl.SessionLimits {
	return impl.SessionLimits{
		IdleGapMs:        2000,
		MaxDurationMs:    1000000,
		MaxActiveUsers:   10,
		MaxClosedPerUser: 10,
	}
}

func clickEvent(id, user string, at int64) impl.Event {
	return impl.Event{ID: id, UserID: user, At: at, Payload: "payload-" + id}
}

func mustIngest(t *testing.T, s *impl.ClickstreamSessionizer, ev impl.Event) impl.Session {
	t.Helper()
	session, err := s.Ingest(ev)
	if err != nil {
		t.Fatalf("ingest %s: %v", ev.ID, err)
	}
	return session
}

func TestIngestRejectsInvalidLimits(t *testing.T) {
	limits := sessionLimits()
	limits.IdleGapMs = 0
	s := impl.NewClickstreamSessionizer(limits)
	_, err := s.Ingest(clickEvent("e1", "u1", 1000))
	if !errors.Is(err, impl.ErrInvalidLimits) {
		t.Fatalf("want ErrInvalidLimits, got %v", err)
	}
}

func TestIngestRequiresEventID(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	_, err := s.Ingest(impl.Event{UserID: "u1", At: 1000})
	if !errors.Is(err, impl.ErrEmptyEvent) {
		t.Fatalf("want ErrEmptyEvent, got %v", err)
	}
}

func TestIngestRequiresUserID(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	_, err := s.Ingest(impl.Event{ID: "e1", At: 1000})
	if !errors.Is(err, impl.ErrEmptyUser) {
		t.Fatalf("want ErrEmptyUser, got %v", err)
	}
}

func TestIngestRejectsNegativeTimestamp(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	_, err := s.Ingest(clickEvent("e1", "u1", -5))
	if !errors.Is(err, impl.ErrInvalidTimestamp) {
		t.Fatalf("want ErrInvalidTimestamp, got %v", err)
	}
}

func TestFirstEventOpensSession(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	session := mustIngest(t, s, clickEvent("e1", "u1", 1000))
	if session.ID != "u1@1000" {
		t.Fatalf("want session id u1@1000, got %q", session.ID)
	}
	if session.Start != 1000 || session.End != 1000 || session.Count != 1 {
		t.Fatalf("want 1000..1000 count 1, got %d..%d count %d", session.Start, session.End, session.Count)
	}
	active, ok := s.Active("u1")
	if !ok || active.ID != "u1@1000" {
		t.Fatalf("want active u1@1000, got %+v ok=%v", active, ok)
	}
}

func TestEventWithinIdleGapExtendsSession(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	session := mustIngest(t, s, clickEvent("e2", "u1", 1500))
	if session.ID != "u1@1000" {
		t.Fatalf("want session id u1@1000, got %q", session.ID)
	}
	if session.End != 1500 || session.Count != 2 {
		t.Fatalf("want end 1500 count 2, got end %d count %d", session.End, session.Count)
	}
	if got := len(s.Sessions("u1")); got != 1 {
		t.Fatalf("want 1 session, got %d", got)
	}
}

func TestGapBeyondIdleStartsNewSession(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	session := mustIngest(t, s, clickEvent("e2", "u1", 5000))
	if session.ID != "u1@5000" {
		t.Fatalf("want session id u1@5000, got %q", session.ID)
	}
	if got := len(s.Sessions("u1")); got != 2 {
		t.Fatalf("want 2 sessions, got %d", got)
	}
	closed := s.Closed("u1")
	if len(closed) != 1 || closed[0].ID != "u1@1000" || closed[0].Count != 1 {
		t.Fatalf("want closed u1@1000, got %+v", closed)
	}
}

func TestDuplicateEventRejected(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	_, err := s.Ingest(impl.Event{ID: "e1", UserID: "u1", At: 1000, Payload: "different"})
	if !errors.Is(err, impl.ErrDuplicateEvent) {
		t.Fatalf("want ErrDuplicateEvent, got %v", err)
	}
	if s.Duplicate() != 1 {
		t.Fatalf("want 1 duplicate, got %d", s.Duplicate())
	}
	if got := len(s.Sessions("u1")); got != 1 {
		t.Fatalf("duplicate must not add a session, got %d", got)
	}
}

func TestLateEventMergesClosedSessions(t *testing.T) {
	limits := sessionLimits()
	limits.IdleGapMs = 3000
	s := impl.NewClickstreamSessionizer(limits)
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	mustIngest(t, s, clickEvent("e2", "u1", 5000))
	if got := len(s.Sessions("u1")); got != 2 {
		t.Fatalf("want 2 sessions before late event, got %d", got)
	}
	session := mustIngest(t, s, clickEvent("e3", "u1", 3500))
	if session.ID != "u1@1000" {
		t.Fatalf("want merged session u1@1000, got %q", session.ID)
	}
	if session.Start != 1000 || session.End != 5000 || session.Count != 3 {
		t.Fatalf("want 1000..5000 count 3, got %d..%d count %d", session.Start, session.End, session.Count)
	}
	if got := len(s.Sessions("u1")); got != 1 {
		t.Fatalf("want 1 merged session, got %d", got)
	}
}

func TestSessionsSortedByStart(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 9000))
	mustIngest(t, s, clickEvent("e2", "u1", 1000))
	mustIngest(t, s, clickEvent("e3", "u1", 5000))
	sessions := s.Sessions("u1")
	if len(sessions) != 3 {
		t.Fatalf("want 3 sessions, got %d", len(sessions))
	}
	starts := []int64{sessions[0].Start, sessions[1].Start, sessions[2].Start}
	if starts[0] != 1000 || starts[1] != 5000 || starts[2] != 9000 {
		t.Fatalf("want starts 1000,5000,9000, got %v", starts)
	}
}

func TestFlushClosesActiveSession(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	session, err := s.Flush("u1")
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	if session.ID != "u1@1000" || session.Count != 1 {
		t.Fatalf("flushed session mismatch: %+v", session)
	}
	if _, ok := s.Active("u1"); ok {
		t.Fatal("flushed user must have no active session")
	}
	if got := len(s.Closed("u1")); got != 1 {
		t.Fatalf("want 1 closed session, got %d", got)
	}
}

func TestIngestAfterFlushStartsNewSession(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	if _, err := s.Flush("u1"); err != nil {
		t.Fatalf("flush: %v", err)
	}
	session := mustIngest(t, s, clickEvent("e2", "u1", 2000))
	if session.ID != "u1@2000" {
		t.Fatalf("want u1@2000 after flush, got %q", session.ID)
	}
	sessions := s.Sessions("u1")
	if len(sessions) != 2 {
		t.Fatalf("want 2 sessions, got %d", len(sessions))
	}
	if sessions[0].ID != "u1@1000" || sessions[1].ID != "u1@2000" {
		t.Fatalf("session ids mismatch: %+v", sessions)
	}
}

func TestClosedRetentionLimit(t *testing.T) {
	limits := sessionLimits()
	limits.MaxClosedPerUser = 1
	s := impl.NewClickstreamSessionizer(limits)
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	mustIngest(t, s, clickEvent("e2", "u1", 5000))
	mustIngest(t, s, clickEvent("e3", "u1", 9000))
	closed := s.Closed("u1")
	if len(closed) != 1 || closed[0].Start != 5000 {
		t.Fatalf("want closed 5000 only, got %+v", closed)
	}
	if _, err := s.Flush("u1"); err != nil {
		t.Fatalf("flush: %v", err)
	}
	closed = s.Closed("u1")
	if len(closed) != 1 || closed[0].Start != 9000 {
		t.Fatalf("want closed 9000 only, got %+v", closed)
	}
}

func TestActiveUserLimitEvictsOldest(t *testing.T) {
	limits := sessionLimits()
	limits.MaxActiveUsers = 2
	s := impl.NewClickstreamSessionizer(limits)
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	mustIngest(t, s, clickEvent("e2", "u2", 2000))
	mustIngest(t, s, clickEvent("e3", "u3", 3000))
	if s.Evictions() != 1 {
		t.Fatalf("want 1 eviction, got %d", s.Evictions())
	}
	if _, ok := s.Active("u1"); ok {
		t.Fatal("oldest user must be evicted")
	}
	if active, ok := s.Active("u3"); !ok || active.Start != 3000 {
		t.Fatalf("want active u3, got %+v ok=%v", active, ok)
	}
	if got := len(s.Sessions("u1")); got != 1 {
		t.Fatalf("evicted user must keep its closed session, got %d", got)
	}
}

func TestSnapshotRestoreKeepsDedup(t *testing.T) {
	s := impl.NewClickstreamSessionizer(sessionLimits())
	mustIngest(t, s, clickEvent("e1", "u1", 1000))
	mustIngest(t, s, clickEvent("e2", "u1", 2500))
	mustIngest(t, s, clickEvent("e3", "u1", 6000))
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewClickstreamSessionizer(sessionLimits())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(restored.Sessions("u1"), s.Sessions("u1")) {
		t.Fatalf("sessions mismatch: want %+v, got %+v", s.Sessions("u1"), restored.Sessions("u1"))
	}
	if _, err := restored.Ingest(clickEvent("e1", "u1", 1000)); !errors.Is(err, impl.ErrDuplicateEvent) {
		t.Fatalf("want ErrDuplicateEvent after restore, got %v", err)
	}
	if got := len(restored.Sessions("u1")); got != 2 {
		t.Fatalf("want 2 sessions after restore, got %d", got)
	}
}
