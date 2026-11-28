package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch50-go-game-dev2-05"
)

var pauseClock = time.Date(2026, 10, 4, 19, 0, 0, 0, time.UTC)

const pauseMatch = "match-1"

func pauseConfig() impl.PauseConfig {
	return impl.PauseConfig{
		MaxPausesPerTeam:   2,
		MaxPauseDuration:   20 * time.Second,
		TotalBudget:        60 * time.Second,
		ConfirmTimeout:     5 * time.Second,
		ResumeCountdown:    10 * time.Second,
		MaxPendingPerMatch: 2,
	}
}

func newPauseArbiter(cfg impl.PauseConfig) *impl.MatchPauseArbiter {
	arbiter := impl.NewMatchPauseArbiter(cfg)
	arbiter.SetNow(pauseClock)
	return arbiter
}

func openDefaultMatch(t *testing.T, arbiter *impl.MatchPauseArbiter) {
	t.Helper()
	if err := arbiter.Open(pauseMatch, []string{"team-a", "team-b"}); err != nil {
		t.Fatalf("Open: %v", err)
	}
}

func requestTicket(t *testing.T, arbiter *impl.MatchPauseArbiter, team string, at time.Time) impl.Ticket {
	t.Helper()
	ticket, err := arbiter.Request(pauseMatch, team, at)
	if err != nil {
		t.Fatalf("Request %s: %v", team, err)
	}
	return ticket
}

func TestOpenRegistersMatchAndTeams(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)

	state := arbiter.State(pauseMatch)
	if state.State != impl.MatchRunning {
		t.Fatalf("state = %q, want %q", state.State, impl.MatchRunning)
	}
	if !reflect.DeepEqual(state.Teams, []string{"team-a", "team-b"}) {
		t.Fatalf("teams = %v, want team-a and team-b", state.Teams)
	}
	budget := arbiter.Budget(pauseMatch, "team-a")
	if budget.PausesLeft != 2 || budget.BudgetLeft != 60*time.Second {
		t.Fatalf("budget = %+v, want 2 pauses and 60s", budget)
	}
}

func TestOpenRejectsBadTeams(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())

	if err := arbiter.Open("  ", []string{"team-a", "team-b"}); !errors.Is(err, impl.ErrInvalidMatch) {
		t.Fatalf("blank match error = %v, want ErrInvalidMatch", err)
	}
	if err := arbiter.Open(pauseMatch, []string{"team-a"}); !errors.Is(err, impl.ErrInvalidTeam) {
		t.Fatalf("single team error = %v, want ErrInvalidTeam", err)
	}
	if err := arbiter.Open(pauseMatch, []string{"team-a", "team-a"}); !errors.Is(err, impl.ErrInvalidTeam) {
		t.Fatalf("duplicate team error = %v, want ErrInvalidTeam", err)
	}
	openDefaultMatch(t, arbiter)
	if err := arbiter.Open(pauseMatch, []string{"team-c", "team-d"}); !errors.Is(err, impl.ErrMatchExists) {
		t.Fatalf("duplicate open error = %v, want ErrMatchExists", err)
	}
}

func TestRequestRejectsUnknownMatch(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())

	if _, err := arbiter.Request("match-missing", "team-a", pauseClock); !errors.Is(err, impl.ErrMatchNotFound) {
		t.Fatalf("unknown match error = %v, want ErrMatchNotFound", err)
	}
}

func TestRequestRejectsForeignTeam(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)

	if _, err := arbiter.Request(pauseMatch, "team-x", pauseClock); !errors.Is(err, impl.ErrInvalidTeam) {
		t.Fatalf("foreign team error = %v, want ErrInvalidTeam", err)
	}
	if _, err := arbiter.Request(pauseMatch, " ", pauseClock); !errors.Is(err, impl.ErrInvalidTeam) {
		t.Fatalf("blank team error = %v, want ErrInvalidTeam", err)
	}
}

func TestRequestCreatesPendingTicket(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)

	ticket, err := arbiter.Request(pauseMatch, "team-a", pauseClock)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if ticket.ID == "" || ticket.Team != "team-a" || ticket.Match != pauseMatch {
		t.Fatalf("ticket = %+v", ticket)
	}
	if !ticket.RequestedAt.Equal(pauseClock) {
		t.Fatalf("requested at = %v, want %v", ticket.RequestedAt, pauseClock)
	}
	wantExpiry := pauseClock.Add(5 * time.Second)
	if !ticket.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("ticket expiry = %v, want %v", ticket.ExpiresAt, wantExpiry)
	}
	pending := arbiter.Pending(pauseMatch)
	if len(pending) != 1 || pending[0].ID != ticket.ID {
		t.Fatalf("pending = %+v, want the created ticket", pending)
	}
	state := arbiter.State(pauseMatch)
	if state.State != impl.MatchPending || state.Ticket != ticket.ID {
		t.Fatalf("state = %+v, want pending with ticket %s", state, ticket.ID)
	}
}

func TestPendingCapacityAcrossTeams(t *testing.T) {
	cfg := pauseConfig()
	cfg.MaxPendingPerMatch = 1
	arbiter := newPauseArbiter(cfg)
	if err := arbiter.Open(pauseMatch, []string{"team-a", "team-b", "team-c"}); err != nil {
		t.Fatalf("Open: %v", err)
	}

	requestTicket(t, arbiter, "team-a", pauseClock)
	if _, err := arbiter.Request(pauseMatch, "team-b", pauseClock); !errors.Is(err, impl.ErrPendingLimit) {
		t.Fatalf("pending limit error = %v, want ErrPendingLimit", err)
	}
	if pending := arbiter.Pending(pauseMatch); len(pending) != 1 {
		t.Fatalf("pending after limit = %d, want 1", len(pending))
	}
}

func TestConfirmDeductsPauseAndFreezes(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)
	ticket := requestTicket(t, arbiter, "team-a", pauseClock)

	arbiter.SetNow(pauseClock.Add(time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	state := arbiter.State(pauseMatch)
	if state.State != impl.MatchPaused || state.PausedTeam != "team-a" {
		t.Fatalf("state = %+v, want paused by team-a", state)
	}
	wantUntil := pauseClock.Add(21 * time.Second)
	if !state.PausedUntil.Equal(wantUntil) {
		t.Fatalf("paused until = %v, want %v", state.PausedUntil, wantUntil)
	}
	if pending := arbiter.Pending(pauseMatch); len(pending) != 0 {
		t.Fatalf("pending after confirm = %d, want 0", len(pending))
	}
	budget := arbiter.Budget(pauseMatch, "team-a")
	if budget.PausesLeft != 1 || budget.BudgetLeft != 40*time.Second {
		t.Fatalf("budget = %+v, want 1 pause and 40s", budget)
	}
}

func TestConfirmRejectsExpiredTicket(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)
	ticket := requestTicket(t, arbiter, "team-a", pauseClock)

	arbiter.SetNow(pauseClock.Add(6 * time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); !errors.Is(err, impl.ErrTicketExpired) {
		t.Fatalf("expired confirm error = %v, want ErrTicketExpired", err)
	}
	if pending := arbiter.Pending(pauseMatch); len(pending) != 0 {
		t.Fatalf("pending after expiry = %d, want 0", len(pending))
	}
	budget := arbiter.Budget(pauseMatch, "team-a")
	if budget.PausesLeft != 2 || budget.BudgetLeft != 60*time.Second {
		t.Fatalf("budget after expiry = %+v, want untouched 2 pauses and 60s", budget)
	}
	if state := arbiter.State(pauseMatch); state.State != impl.MatchRunning {
		t.Fatalf("state after expiry = %q, want running", state.State)
	}
}

func TestRejectClearsTicketWithoutDeduction(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)
	ticket := requestTicket(t, arbiter, "team-a", pauseClock)

	if err := arbiter.Reject(pauseMatch, ticket.ID, "network lag"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if pending := arbiter.Pending(pauseMatch); len(pending) != 0 {
		t.Fatalf("pending after reject = %d, want 0", len(pending))
	}
	if state := arbiter.State(pauseMatch); state.State != impl.MatchRunning {
		t.Fatalf("state after reject = %q, want running", state.State)
	}
	if budget := arbiter.Budget(pauseMatch, "team-a"); budget.PausesLeft != 2 || budget.BudgetLeft != 60*time.Second {
		t.Fatalf("budget after reject = %+v, want untouched", budget)
	}
	if err := arbiter.Reject(pauseMatch, ticket.ID, "again"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("second reject error = %v, want ErrTicketNotFound", err)
	}

	again := requestTicket(t, arbiter, "team-a", pauseClock)
	if err := arbiter.Reject(pauseMatch, again.ID, "  "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reason error = %v, want ErrInvalidReason", err)
	}
	if pending := arbiter.Pending(pauseMatch); len(pending) != 1 {
		t.Fatalf("pending after blank reason = %d, want 1", len(pending))
	}
}

func TestResumeRejectsEarlyCall(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)
	ticket := requestTicket(t, arbiter, "team-a", pauseClock)
	arbiter.SetNow(pauseClock.Add(time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}

	arbiter.SetNow(pauseClock.Add(2 * time.Second))
	if err := arbiter.Resume(pauseMatch, pauseClock.Add(2*time.Second)); !errors.Is(err, impl.ErrPauseActive) {
		t.Fatalf("early resume error = %v, want ErrPauseActive", err)
	}
	if state := arbiter.State(pauseMatch); state.State != impl.MatchPaused {
		t.Fatalf("state after early resume = %q, want paused", state.State)
	}
}

func TestResumeCountdownBlocksRequest(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)
	ticket := requestTicket(t, arbiter, "team-a", pauseClock)
	arbiter.SetNow(pauseClock.Add(time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}

	pauseEnd := pauseClock.Add(21 * time.Second)
	arbiter.SetNow(pauseEnd)
	if err := arbiter.Resume(pauseMatch, pauseEnd); err != nil {
		t.Fatalf("Resume at pause end: %v", err)
	}
	state := arbiter.State(pauseMatch)
	if state.State != impl.MatchResuming {
		t.Fatalf("state = %q, want resuming", state.State)
	}
	wantResume := pauseEnd.Add(10 * time.Second)
	if !state.ResumeAt.Equal(wantResume) {
		t.Fatalf("resume at = %v, want %v", state.ResumeAt, wantResume)
	}
	if _, err := arbiter.Request(pauseMatch, "team-b", pauseEnd); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("request during countdown error = %v, want ErrStateConflict", err)
	}

	arbiter.SetNow(wantResume.Add(-time.Second))
	if err := arbiter.Resume(pauseMatch, wantResume.Add(-time.Second)); !errors.Is(err, impl.ErrCountdownActive) {
		t.Fatalf("early countdown resume error = %v, want ErrCountdownActive", err)
	}
	arbiter.SetNow(wantResume)
	if err := arbiter.Resume(pauseMatch, wantResume); err != nil {
		t.Fatalf("Resume after countdown: %v", err)
	}
	if state := arbiter.State(pauseMatch); state.State != impl.MatchRunning {
		t.Fatalf("state after countdown = %q, want running", state.State)
	}
	if _, err := arbiter.Request(pauseMatch, "team-b", wantResume); err != nil {
		t.Fatalf("Request after countdown: %v", err)
	}
}

func TestNoPausesLeftRejected(t *testing.T) {
	cfg := pauseConfig()
	cfg.MaxPausesPerTeam = 1
	arbiter := newPauseArbiter(cfg)
	openDefaultMatch(t, arbiter)

	ticket := requestTicket(t, arbiter, "team-a", pauseClock)
	arbiter.SetNow(pauseClock.Add(time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	pauseEnd := pauseClock.Add(21 * time.Second)
	arbiter.SetNow(pauseEnd)
	if err := arbiter.Resume(pauseMatch, pauseEnd); err != nil {
		t.Fatalf("Resume at pause end: %v", err)
	}
	resumeAt := pauseEnd.Add(10 * time.Second)
	arbiter.SetNow(resumeAt)
	if err := arbiter.Resume(pauseMatch, resumeAt); err != nil {
		t.Fatalf("Resume after countdown: %v", err)
	}

	if _, err := arbiter.Request(pauseMatch, "team-a", resumeAt); !errors.Is(err, impl.ErrNoPausesLeft) {
		t.Fatalf("exhausted pauses error = %v, want ErrNoPausesLeft", err)
	}
}

func TestTotalBudgetExhaustedRejected(t *testing.T) {
	cfg := pauseConfig()
	cfg.MaxPausesPerTeam = 3
	cfg.TotalBudget = 25 * time.Second
	arbiter := newPauseArbiter(cfg)
	openDefaultMatch(t, arbiter)

	ticket := requestTicket(t, arbiter, "team-a", pauseClock)
	arbiter.SetNow(pauseClock.Add(time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	pauseEnd := pauseClock.Add(21 * time.Second)
	arbiter.SetNow(pauseEnd)
	if err := arbiter.Resume(pauseMatch, pauseEnd); err != nil {
		t.Fatalf("Resume at pause end: %v", err)
	}
	resumeAt := pauseEnd.Add(10 * time.Second)
	arbiter.SetNow(resumeAt)
	if err := arbiter.Resume(pauseMatch, resumeAt); err != nil {
		t.Fatalf("Resume after countdown: %v", err)
	}

	budget := arbiter.Budget(pauseMatch, "team-a")
	if budget.PausesLeft != 2 || budget.BudgetLeft != 5*time.Second {
		t.Fatalf("budget = %+v, want 2 pauses and 5s left", budget)
	}
	if _, err := arbiter.Request(pauseMatch, "team-a", resumeAt); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("exhausted budget error = %v, want ErrBudgetExhausted", err)
	}
}

func TestFinishRemovesMatch(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)

	if err := arbiter.Finish(pauseMatch); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if _, err := arbiter.Request(pauseMatch, "team-a", pauseClock); !errors.Is(err, impl.ErrMatchNotFound) {
		t.Fatalf("request after finish error = %v, want ErrMatchNotFound", err)
	}
	if err := arbiter.Finish(pauseMatch); !errors.Is(err, impl.ErrMatchNotFound) {
		t.Fatalf("second finish error = %v, want ErrMatchNotFound", err)
	}
}

func TestSnapshotRestoreAndCorrupt(t *testing.T) {
	arbiter := newPauseArbiter(pauseConfig())
	openDefaultMatch(t, arbiter)
	if err := arbiter.Submit(pauseMatch, "team-a", impl.Input{Frame: 5, Action: "dash"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	ticket := requestTicket(t, arbiter, "team-a", pauseClock)
	arbiter.SetNow(pauseClock.Add(time.Second))
	if err := arbiter.Confirm(pauseMatch, ticket.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}

	data, err := arbiter.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newPauseArbiter(pauseConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	state := restored.State(pauseMatch)
	if state.State != impl.MatchPaused || state.PausedTeam != "team-a" {
		t.Fatalf("restored state = %+v, want paused by team-a", state)
	}
	budget := restored.Budget(pauseMatch, "team-a")
	if budget.PausesLeft != 1 || budget.BudgetLeft != 40*time.Second {
		t.Fatalf("restored budget = %+v, want 1 pause and 40s", budget)
	}
	inputs := restored.Inputs(pauseMatch)
	if len(inputs) != 1 || inputs[0].Frame != 5 || inputs[0].Action != "dash" {
		t.Fatalf("restored inputs = %+v, want one dash at frame 5", inputs)
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if state := restored.State(pauseMatch); state.State != impl.MatchPaused {
		t.Fatalf("state after corrupt restore = %q, want paused", state.State)
	}
}
