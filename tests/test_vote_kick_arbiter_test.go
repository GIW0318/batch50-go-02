package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-game-dev-05"
)

var voteBase = time.Date(2026, 11, 28, 20, 0, 0, 0, time.UTC)

func voteConfig() impl.VoteConfig {
	return impl.VoteConfig{
		Quorum:             3,
		Cooldown:           time.Minute,
		VoteTimeout:        30 * time.Second,
		MaxOpenPerMatch:    2,
		MaxPlayersPerMatch: 8,
		MaxVotes:           16,
	}
}

func newVoteArbiter(t *testing.T) *impl.VoteKickArbiter {
	t.Helper()
	arbiter := impl.NewVoteKickArbiter(voteConfig())
	arbiter.SetNow(voteBase)
	return arbiter
}

func joinVotePlayers(t *testing.T, arbiter *impl.VoteKickArbiter, matchID string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := arbiter.JoinMatch(matchID, id); err != nil {
			t.Fatalf("JoinMatch(%q, %q) error = %v, want nil", matchID, id, err)
		}
	}
}

func mustOpenVote(t *testing.T, arbiter *impl.VoteKickArbiter, matchID, targetID, initiatorID string) impl.Vote {
	t.Helper()
	vote, err := arbiter.OpenVote(matchID, targetID, initiatorID, voteBase)
	if err != nil {
		t.Fatalf("OpenVote(%q, %q, %q) error = %v, want nil", matchID, targetID, initiatorID, err)
	}
	return vote
}

func TestJoinMatchValidatesAndDeduplicates(t *testing.T) {
	arbiter := newVoteArbiter(t)

	if err := arbiter.JoinMatch("", "p1"); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank match error = %v, want ErrBlankIdentifier", err)
	}
	if err := arbiter.JoinMatch("m1", " "); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank player error = %v, want ErrBlankIdentifier", err)
	}
	if err := arbiter.JoinMatch("m1", "p1"); err != nil {
		t.Fatalf("first join error = %v, want nil", err)
	}
	if err := arbiter.JoinMatch("m1", "p1"); !errors.Is(err, impl.ErrAlreadyJoined) {
		t.Fatalf("duplicate join error = %v, want ErrAlreadyJoined", err)
	}
}

func TestLeaveMatchRejectsUnknownPlayer(t *testing.T) {
	arbiter := newVoteArbiter(t)

	if err := arbiter.LeaveMatch("m1", "p1"); !errors.Is(err, impl.ErrNotInMatch) {
		t.Fatalf("leave unknown error = %v, want ErrNotInMatch", err)
	}
	joinVotePlayers(t, arbiter, "m1", "p1")
	if err := arbiter.LeaveMatch("m1", "p1"); err != nil {
		t.Fatalf("valid leave error = %v, want nil", err)
	}
	if got := len(arbiter.Online("m1")); got != 0 {
		t.Fatalf("Online(m1) after leave = %d players, want 0", got)
	}
}

func TestOpenVoteRejectsAbsentTarget(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1")

	_, err := arbiter.OpenVote("m1", "ghost", "p1", voteBase)
	if !errors.Is(err, impl.ErrUnknownPlayer) {
		t.Fatalf("absent target error = %v, want ErrUnknownPlayer", err)
	}
}

func TestOpenVoteRejectsSelfTarget(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1")

	_, err := arbiter.OpenVote("m1", "p1", "p1", voteBase)
	if !errors.Is(err, impl.ErrSelfVote) {
		t.Fatalf("self vote error = %v, want ErrSelfVote", err)
	}
}

func TestOpenVoteEnforcesPerMatchLimit(t *testing.T) {
	cfg := voteConfig()
	cfg.MaxOpenPerMatch = 1
	arbiter := impl.NewVoteKickArbiter(cfg)
	arbiter.SetNow(voteBase)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3", "p4")

	mustOpenVote(t, arbiter, "m1", "p2", "p1")

	_, err := arbiter.OpenVote("m1", "p3", "p4", voteBase)
	if !errors.Is(err, impl.ErrVoteLimit) {
		t.Fatalf("second open vote error = %v, want ErrVoteLimit", err)
	}
}

func TestCastRejectsNonMember(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3")
	vote := mustOpenVote(t, arbiter, "m1", "p3", "p1")

	if err := arbiter.Cast(vote.ID, "outsider", impl.ChoiceYes); !errors.Is(err, impl.ErrNotInMatch) {
		t.Fatalf("non-member cast error = %v, want ErrNotInMatch", err)
	}
}

func TestCastOverridesPreviousChoice(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3")
	vote := mustOpenVote(t, arbiter, "m1", "p3", "p1")

	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("first cast error = %v, want nil", err)
	}
	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceNo); err != nil {
		t.Fatalf("second cast error = %v, want nil", err)
	}
	status, err := arbiter.Status(vote.ID)
	if err != nil {
		t.Fatalf("Status error = %v, want nil", err)
	}
	if status.Yes != 0 || status.No != 1 {
		t.Fatalf("counts after override = %d/%d, want 0/1", status.Yes, status.No)
	}
}

func TestClosePassesWithMajority(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3", "p4")
	vote := mustOpenVote(t, arbiter, "m1", "p4", "p1")

	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("p1 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p2", impl.ChoiceYes); err != nil {
		t.Fatalf("p2 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p3", impl.ChoiceNo); err != nil {
		t.Fatalf("p3 cast error = %v", err)
	}

	outcome, err := arbiter.Close(vote.ID)
	if err != nil {
		t.Fatalf("Close error = %v, want nil", err)
	}
	if !outcome.Passed || outcome.Yes != 2 || outcome.No != 1 {
		t.Fatalf("outcome = %+v, want passed with 2 yes and 1 no", outcome)
	}
	status, err := arbiter.Status(vote.ID)
	if err != nil {
		t.Fatalf("Status error = %v, want nil", err)
	}
	if status.State != impl.VotePassed {
		t.Fatalf("vote state = %q, want passed", status.State)
	}
}

func TestCloseFailsOnTie(t *testing.T) {
	cfg := voteConfig()
	cfg.Quorum = 2
	arbiter := impl.NewVoteKickArbiter(cfg)
	arbiter.SetNow(voteBase)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3")
	vote := mustOpenVote(t, arbiter, "m1", "p3", "p1")

	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("p1 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p2", impl.ChoiceNo); err != nil {
		t.Fatalf("p2 cast error = %v", err)
	}

	outcome, err := arbiter.Close(vote.ID)
	if err != nil {
		t.Fatalf("Close error = %v, want nil", err)
	}
	if outcome.Passed {
		t.Fatalf("tied outcome = %+v, want failed", outcome)
	}
	if outcome.Reason != "tie" {
		t.Fatalf("tied outcome reason = %q, want tie", outcome.Reason)
	}
	status, err := arbiter.Status(vote.ID)
	if err != nil {
		t.Fatalf("Status error = %v, want nil", err)
	}
	if status.State != impl.VoteFailed {
		t.Fatalf("vote state = %q, want failed", status.State)
	}
}

func TestCloseFailsBelowQuorum(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3", "p4")
	vote := mustOpenVote(t, arbiter, "m1", "p4", "p1")

	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("p1 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p2", impl.ChoiceYes); err != nil {
		t.Fatalf("p2 cast error = %v", err)
	}

	outcome, err := arbiter.Close(vote.ID)
	if err != nil {
		t.Fatalf("Close error = %v, want nil", err)
	}
	if outcome.Passed {
		t.Fatalf("below-quorum outcome = %+v, want failed", outcome)
	}
	if outcome.Reason != "quorum" {
		t.Fatalf("below-quorum reason = %q, want quorum", outcome.Reason)
	}
}

func TestCloseFailsAfterTimeout(t *testing.T) {
	cfg := voteConfig()
	cfg.Quorum = 2
	arbiter := impl.NewVoteKickArbiter(cfg)
	arbiter.SetNow(voteBase)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3")
	vote := mustOpenVote(t, arbiter, "m1", "p3", "p1")

	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("p1 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p2", impl.ChoiceYes); err != nil {
		t.Fatalf("p2 cast error = %v", err)
	}
	arbiter.SetNow(voteBase.Add(31 * time.Second))

	outcome, err := arbiter.Close(vote.ID)
	if err != nil {
		t.Fatalf("Close error = %v, want nil", err)
	}
	if outcome.Passed {
		t.Fatalf("timed-out outcome = %+v, want failed", outcome)
	}
	if outcome.Reason != "timeout" {
		t.Fatalf("timed-out reason = %q, want timeout", outcome.Reason)
	}
}

func TestCancelClosesVote(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2")
	vote := mustOpenVote(t, arbiter, "m1", "p2", "p1")

	if err := arbiter.Cancel(vote.ID); err != nil {
		t.Fatalf("Cancel error = %v, want nil", err)
	}
	status, err := arbiter.Status(vote.ID)
	if err != nil {
		t.Fatalf("Status error = %v, want nil", err)
	}
	if status.State != impl.VoteCancelled {
		t.Fatalf("vote state after cancel = %q, want cancelled", status.State)
	}
	if _, err := arbiter.Close(vote.ID); !errors.Is(err, impl.ErrVoteClosed) {
		t.Fatalf("Close after cancel error = %v, want ErrVoteClosed", err)
	}
}

func TestCooldownBlocksReopen(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3", "p4")
	vote := mustOpenVote(t, arbiter, "m1", "p2", "p1")

	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("p1 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p3", impl.ChoiceNo); err != nil {
		t.Fatalf("p3 cast error = %v", err)
	}
	if err := arbiter.Cast(vote.ID, "p4", impl.ChoiceYes); err != nil {
		t.Fatalf("p4 cast error = %v", err)
	}
	outcome, err := arbiter.Close(vote.ID)
	if err != nil {
		t.Fatalf("Close error = %v, want nil", err)
	}
	if !outcome.Passed {
		t.Fatalf("outcome = %+v, want passed", outcome)
	}

	remaining, err := arbiter.Cooldown("m1", "p2", voteBase.Add(10*time.Second))
	if err != nil {
		t.Fatalf("Cooldown error = %v, want nil", err)
	}
	if remaining != 50*time.Second {
		t.Fatalf("remaining cooldown = %v, want 50s", remaining)
	}
	if _, err := arbiter.OpenVote("m1", "p2", "p4", voteBase.Add(10*time.Second)); !errors.Is(err, impl.ErrCooldown) {
		t.Fatalf("reopen during cooldown error = %v, want ErrCooldown", err)
	}
	if remaining, err := arbiter.Cooldown("m1", "p2", voteBase.Add(2*time.Minute)); err != nil || remaining != 0 {
		t.Fatalf("elapsed cooldown = %v/%v, want 0/nil", remaining, err)
	}
	if _, err := arbiter.OpenVote("m1", "p2", "p4", voteBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("reopen after cooldown error = %v, want nil", err)
	}
}

func TestSnapshotRestoreKeepsVotes(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3")
	vote := mustOpenVote(t, arbiter, "m1", "p3", "p1")
	if err := arbiter.Cast(vote.ID, "p1", impl.ChoiceYes); err != nil {
		t.Fatalf("p1 cast error = %v", err)
	}

	data, err := arbiter.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}

	restored := impl.NewVoteKickArbiter(voteConfig())
	restored.SetNow(voteBase)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	status, err := restored.Status(vote.ID)
	if err != nil {
		t.Fatalf("restored Status error = %v, want nil", err)
	}
	if status.State != impl.VoteOpen || status.Yes != 1 {
		t.Fatalf("restored vote = %+v, want open with 1 yes", status)
	}
	if err := restored.Cast(vote.ID, "p2", impl.ChoiceNo); err != nil {
		t.Fatalf("cast after restore error = %v, want nil", err)
	}
	outcome, err := restored.Close(vote.ID)
	if err != nil {
		t.Fatalf("close after restore error = %v, want nil", err)
	}
	if outcome.Passed || outcome.Reason != "quorum" {
		t.Fatalf("outcome after restore = %+v, want failed by quorum", outcome)
	}
}

func TestConcurrentCastCountsOnce(t *testing.T) {
	arbiter := newVoteArbiter(t)
	joinVotePlayers(t, arbiter, "m1", "p1", "p2", "p3", "p4", "p5", "p6")
	vote := mustOpenVote(t, arbiter, "m1", "p6", "p1")

	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for _, id := range []string{"p1", "p2", "p3", "p4", "p5"} {
		wg.Add(1)
		go func(voter string) {
			defer wg.Done()
			errs <- arbiter.Cast(vote.ID, voter, impl.ChoiceYes)
		}(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent cast error = %v, want nil", err)
		}
	}

	outcome, err := arbiter.Close(vote.ID)
	if err != nil {
		t.Fatalf("Close error = %v, want nil", err)
	}
	if !outcome.Passed || outcome.Yes != 5 || outcome.No != 0 {
		t.Fatalf("outcome = %+v, want passed with 5 yes and 0 no", outcome)
	}
}
