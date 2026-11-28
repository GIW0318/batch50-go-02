package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-game-other-03"
)

func triageConfig() impl.TriageConfig {
	return impl.TriageConfig{
		QueueCapacity: 2,
		MergeWindow:   600,
		MaxReopens:    2,
		SeasonFloor:   impl.LevelHigh,
		CategoryLevel: map[string]impl.Level{
			"crash": impl.LevelHigh,
			"chat":  impl.LevelLow,
		},
	}
}

func newTriage(t *testing.T) *impl.SupportTicketTriage {
	t.Helper()
	s := impl.NewSupportTicketTriage(triageConfig())
	if err := s.SetSLA(impl.LevelLow, 2*time.Hour); err != nil {
		t.Fatalf("SetSLA low: %v", err)
	}
	if err := s.SetSLA(impl.LevelNormal, time.Hour); err != nil {
		t.Fatalf("SetSLA normal: %v", err)
	}
	if err := s.SetSLA(impl.LevelHigh, 30*time.Minute); err != nil {
		t.Fatalf("SetSLA high: %v", err)
	}
	if err := s.SetSLA(impl.LevelCritical, 10*time.Minute); err != nil {
		t.Fatalf("SetSLA critical: %v", err)
	}
	return s
}

func newTicket(player, match, fingerprint, queue string, at int64) impl.Ticket {
	return impl.Ticket{
		PlayerID:    player,
		MatchID:     match,
		Category:    "chat",
		Fingerprint: fingerprint,
		Queue:       queue,
		CreatedAt:   at,
	}
}

func TestSubmitRejectsInvalidTicket(t *testing.T) {
	s := newTriage(t)
	bad := []impl.Ticket{
		{MatchID: "m1", Category: "chat", Fingerprint: "f1"},
		{PlayerID: "p1", Category: "chat", Fingerprint: "f1"},
		{PlayerID: "p1", MatchID: "m1", Fingerprint: "f1"},
		{PlayerID: "p1", MatchID: "m1", Category: "chat"},
	}
	for i, ticket := range bad {
		if _, err := s.Submit(ticket); !errors.Is(err, impl.ErrInvalidTicket) {
			t.Fatalf("invalid ticket %d error = %v, want ErrInvalidTicket", i, err)
		}
	}
}

func TestSubmitComputesLevelFromCategoryAndSeason(t *testing.T) {
	s := newTriage(t)
	crash := newTicket("p1", "m1", "f1", "billing", 1000)
	crash.Category = "crash"
	crashID, err := s.Submit(crash)
	if err != nil {
		t.Fatalf("submit crash ticket: %v", err)
	}
	if tk, ok := s.Lookup(crashID); !ok || tk.Level != impl.LevelHigh {
		t.Fatalf("crash level = %+v, want high", tk)
	}

	paid := newTicket("p2", "m2", "f2", "login", 1000)
	paid.Category = "chat"
	paid.SeasonPass = true
	paidID, err := s.Submit(paid)
	if err != nil {
		t.Fatalf("submit paid ticket: %v", err)
	}
	if tk, ok := s.Lookup(paidID); !ok || tk.Level != impl.LevelHigh {
		t.Fatalf("paid level = %+v, want season floor high", tk)
	}

	plain := newTicket("p3", "m3", "f3", "shop", 1000)
	plainID, err := s.Submit(plain)
	if err != nil {
		t.Fatalf("submit plain ticket: %v", err)
	}
	if tk, ok := s.Lookup(plainID); !ok || tk.Level != impl.LevelLow {
		t.Fatalf("plain level = %+v, want low", tk)
	}
}

func TestSetSLAControlsDeadlineAndRejectsNonPositive(t *testing.T) {
	s := impl.NewSupportTicketTriage(triageConfig())
	if err := s.SetSLA(impl.LevelLow, time.Hour); err != nil {
		t.Fatalf("SetSLA low: %v", err)
	}
	if err := s.SetSLA(impl.LevelNormal, 0); !errors.Is(err, impl.ErrInvalidSLA) {
		t.Fatalf("zero sla error = %v, want ErrInvalidSLA", err)
	}
	if err := s.SetSLA(impl.Level(9), time.Hour); !errors.Is(err, impl.ErrInvalidLevel) {
		t.Fatalf("invalid level error = %v, want ErrInvalidLevel", err)
	}
	id, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 5000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	tk, ok := s.Lookup(id)
	if !ok {
		t.Fatalf("ticket %s not found", id)
	}
	if tk.Deadline != 5000+3600 {
		t.Fatalf("deadline = %d, want %d", tk.Deadline, 5000+3600)
	}
}

func TestSubmitDedupesFingerprintWithinWindow(t *testing.T) {
	s := newTriage(t)
	first, err := s.Submit(newTicket("p1", "m1", "dup-fingerprint", "billing", 1000))
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	second, err := s.Submit(newTicket("p1", "m1", "dup-fingerprint", "billing", 1300))
	if err != nil {
		t.Fatalf("second submit: %v", err)
	}
	if second != first {
		t.Fatalf("duplicate id = %s, want primary %s", second, first)
	}
	if stats := s.QueueStats("billing"); stats.Total != 1 {
		t.Fatalf("queue total = %d, want 1", stats.Total)
	}
}

func TestSubmitAfterMergeWindowCreatesNewTicket(t *testing.T) {
	s := newTriage(t)
	first, err := s.Submit(newTicket("p1", "m1", "window-fingerprint", "billing", 1000))
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	second, err := s.Submit(newTicket("p1", "m1", "window-fingerprint", "billing", 1601))
	if err != nil {
		t.Fatalf("second submit: %v", err)
	}
	if second == first {
		t.Fatalf("ticket outside the merge window reused id %s", first)
	}
	if stats := s.QueueStats("billing"); stats.Total != 2 {
		t.Fatalf("queue total = %d, want 2", stats.Total)
	}
}

func TestSubmitOverflowsWhenQueueAtCapacity(t *testing.T) {
	s := newTriage(t)
	if _, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000)); err != nil {
		t.Fatalf("submit first: %v", err)
	}
	if _, err := s.Submit(newTicket("p2", "m2", "f2", "billing", 1000)); err != nil {
		t.Fatalf("submit second: %v", err)
	}
	third, err := s.Submit(newTicket("p3", "m3", "f3", "billing", 1000))
	if err != nil {
		t.Fatalf("submit third: %v", err)
	}
	tk, ok := s.Lookup(third)
	if !ok {
		t.Fatalf("overflow ticket not found")
	}
	if tk.Status != impl.StatusOverflow || tk.Queue != impl.QueueOverflow {
		t.Fatalf("overflow ticket = %+v, want overflow status in overflow queue", tk)
	}
	if stats := s.QueueStats("billing"); stats.Open != 2 {
		t.Fatalf("billing open = %d, want 2", stats.Open)
	}
}

func TestAssignMovesOpenTicketToQueue(t *testing.T) {
	s := newTriage(t)
	id, err := s.Submit(newTicket("p1", "m1", "f1", "", 1000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if tk, _ := s.Lookup(id); tk.Status != impl.StatusOpen {
		t.Fatalf("status before assign = %s, want open", tk.Status)
	}
	if err := s.Assign(id, "billing"); err != nil {
		t.Fatalf("Assign: %v", err)
	}
	tk, ok := s.Lookup(id)
	if !ok {
		t.Fatalf("ticket not found after assign")
	}
	if tk.Status != impl.StatusAssigned || tk.Queue != "billing" {
		t.Fatalf("assigned ticket = %+v, want assigned in billing", tk)
	}
	if stats := s.QueueStats("billing"); stats.Assigned != 1 {
		t.Fatalf("billing assigned = %d, want 1", stats.Assigned)
	}
}

func TestAssignRejectsMergedTicket(t *testing.T) {
	s := newTriage(t)
	primary, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000))
	if err != nil {
		t.Fatalf("submit primary: %v", err)
	}
	duplicate, err := s.Submit(newTicket("p2", "m2", "f2", "billing", 1000))
	if err != nil {
		t.Fatalf("submit duplicate: %v", err)
	}
	if err := s.Merge(primary, duplicate); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if err := s.Assign(duplicate, "billing"); !errors.Is(err, impl.ErrTicketMerged) {
		t.Fatalf("assign merged error = %v, want ErrTicketMerged", err)
	}
}

func TestEscalateRaisesLevelAndRejectsAtMax(t *testing.T) {
	s := newTriage(t)
	id, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := s.Escalate(id, " "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reason error = %v, want ErrInvalidReason", err)
	}
	if err := s.Escalate(id, "player is angry"); err != nil {
		t.Fatalf("first escalate: %v", err)
	}
	if tk, _ := s.Lookup(id); tk.Level != impl.LevelNormal {
		t.Fatalf("level after first escalate = %d, want %d", tk.Level, impl.LevelNormal)
	}
	if err := s.Escalate(id, "still waiting"); err != nil {
		t.Fatalf("second escalate: %v", err)
	}
	if err := s.Escalate(id, "no answer"); err != nil {
		t.Fatalf("third escalate: %v", err)
	}
	if tk, _ := s.Lookup(id); tk.Level != impl.LevelCritical {
		t.Fatalf("level after third escalate = %d, want %d", tk.Level, impl.LevelCritical)
	}
	if err := s.Escalate(id, "again"); !errors.Is(err, impl.ErrMaxLevel) {
		t.Fatalf("escalate at max error = %v, want ErrMaxLevel", err)
	}
}

func TestMergeRejectsSelfAndMissing(t *testing.T) {
	s := newTriage(t)
	id, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := s.Merge(id, id); !errors.Is(err, impl.ErrSelfMerge) {
		t.Fatalf("self merge error = %v, want ErrSelfMerge", err)
	}
	if err := s.Merge(impl.ID("missing"), id); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("missing primary error = %v, want ErrTicketNotFound", err)
	}
	if err := s.Merge(id, impl.ID("missing")); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("missing duplicate error = %v, want ErrTicketNotFound", err)
	}
}

func TestMergeMarksDuplicateMerged(t *testing.T) {
	s := newTriage(t)
	primary, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000))
	if err != nil {
		t.Fatalf("submit primary: %v", err)
	}
	duplicate, err := s.Submit(newTicket("p2", "m2", "f2", "billing", 1000))
	if err != nil {
		t.Fatalf("submit duplicate: %v", err)
	}
	if err := s.Merge(primary, duplicate); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	tk, ok := s.Lookup(duplicate)
	if !ok {
		t.Fatalf("duplicate not found")
	}
	if tk.Status != impl.StatusMerged || tk.MergedInto != primary {
		t.Fatalf("duplicate = %+v, want merged into %s", tk, primary)
	}
	if got, _ := s.Lookup(primary); got.Status != impl.StatusOpen {
		t.Fatalf("primary status = %s, want open", got.Status)
	}
}

func TestResolveIsIdempotent(t *testing.T) {
	s := newTriage(t)
	id, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, err := s.Resolve(id, "  "); !errors.Is(err, impl.ErrInvalidNote) {
		t.Fatalf("blank note error = %v, want ErrInvalidNote", err)
	}
	tk, err := s.Resolve(id, "compensation granted")
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if tk.Status != impl.StatusResolved {
		t.Fatalf("status = %s, want resolved", tk.Status)
	}
	again, err := s.Resolve(id, "second note")
	if err != nil {
		t.Fatalf("replayed resolve must be idempotent: %v", err)
	}
	if again.ID != id || again.Status != impl.StatusResolved {
		t.Fatalf("replayed resolve = %+v, want same resolved ticket", again)
	}
}

func TestReopenStopsAtLimit(t *testing.T) {
	s := newTriage(t)
	id, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := s.Reopen(id, "not done"); !errors.Is(err, impl.ErrNotResolved) {
		t.Fatalf("reopen open ticket error = %v, want ErrNotResolved", err)
	}
	if _, err := s.Resolve(id, "first fix"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := s.Reopen(id, "  "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reopen reason error = %v, want ErrInvalidReason", err)
	}
	if err := s.Reopen(id, "player came back"); err != nil {
		t.Fatalf("first reopen: %v", err)
	}
	if tk, _ := s.Lookup(id); tk.Status != impl.StatusOpen || tk.Reopens != 1 {
		t.Fatalf("after first reopen = %+v, want open with 1 reopen", tk)
	}
	if _, err := s.Resolve(id, "second fix"); err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if err := s.Reopen(id, "still broken"); err != nil {
		t.Fatalf("second reopen: %v", err)
	}
	if _, err := s.Resolve(id, "third fix"); err != nil {
		t.Fatalf("third resolve: %v", err)
	}
	if err := s.Reopen(id, "one too many"); !errors.Is(err, impl.ErrReopenLimit) {
		t.Fatalf("reopen limit error = %v, want ErrReopenLimit", err)
	}
}

func TestQueueStatsCountsByQueue(t *testing.T) {
	s := newTriage(t)
	if _, err := s.Submit(newTicket("p1", "m1", "f1", "billing", 1000)); err != nil {
		t.Fatalf("submit billing one: %v", err)
	}
	if _, err := s.Submit(newTicket("p2", "m2", "f2", "billing", 1000)); err != nil {
		t.Fatalf("submit billing two: %v", err)
	}
	if _, err := s.Submit(newTicket("p3", "m3", "f3", "login", 1000)); err != nil {
		t.Fatalf("submit login: %v", err)
	}
	billing := s.QueueStats("billing")
	if billing.Total != 2 || billing.Open != 2 {
		t.Fatalf("billing stats = %+v, want total 2 open 2", billing)
	}
	login := s.QueueStats("login")
	if login.Total != 1 || login.Open != 1 {
		t.Fatalf("login stats = %+v, want total 1 open 1", login)
	}
	if empty := s.QueueStats("unknown"); empty.Total != 0 {
		t.Fatalf("unknown queue stats = %+v, want zero", empty)
	}
}

func TestSnapshotRestoreKeepsTicketsAndRejectsCorrupt(t *testing.T) {
	s := newTriage(t)
	id, err := s.Submit(newTicket("p1", "m1", "f1", "", 1000))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := s.Assign(id, "billing"); err != nil {
		t.Fatalf("Assign: %v", err)
	}
	raw, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	fresh := newTriage(t)
	if err := fresh.Restore(raw); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	tk, ok := fresh.Lookup(id)
	if !ok {
		t.Fatalf("ticket missing after restore")
	}
	if tk.Status != impl.StatusAssigned || tk.Queue != "billing" {
		t.Fatalf("restored ticket = %+v, want assigned in billing", tk)
	}
	if err := fresh.Restore([]byte("###broken###")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
}
