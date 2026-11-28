package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other-02"
)

func milli(n int64) impl.Budget {
	return impl.Budget{Milli: n}
}

func newBudgetLedger() *impl.PrivacyBudgetLedger {
	l := impl.NewPrivacyBudgetLedger(impl.LedgerConfig{
		MaxDatasets:          2,
		MaxTicketsPerDataset: 8,
		ReservationTTL:       5,
	})
	l.SetNow(100)
	return l
}

func TestRegisterRejectsBlankAndInvalidBudget(t *testing.T) {
	l := newBudgetLedger()

	if err := l.Register(" ", milli(1000)); !errors.Is(err, impl.ErrBlankDataset) {
		t.Fatalf("blank dataset error = %v, want ErrBlankDataset", err)
	}
	if err := l.Register("ads", impl.Budget{Milli: 0}); !errors.Is(err, impl.ErrInvalidCost) {
		t.Fatalf("zero budget error = %v, want ErrInvalidCost", err)
	}
	if err := l.Register("ads", impl.Budget{Milli: -5}); !errors.Is(err, impl.ErrInvalidCost) {
		t.Fatalf("negative budget error = %v, want ErrInvalidCost", err)
	}
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register(ads) failed: %v", err)
	}
}

func TestRegisterRejectsDuplicateAndEnforcesCap(t *testing.T) {
	l := newBudgetLedger()

	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("register ads failed: %v", err)
	}
	if err := l.Register("ads", milli(500)); !errors.Is(err, impl.ErrDatasetExists) {
		t.Fatalf("duplicate dataset error = %v, want ErrDatasetExists", err)
	}
	if err := l.Register("risk", milli(1000)); err != nil {
		t.Fatalf("register risk failed: %v", err)
	}
	if err := l.Register("logs", milli(1000)); !errors.Is(err, impl.ErrDatasetLimit) {
		t.Fatalf("third dataset error = %v, want ErrDatasetLimit", err)
	}
}

func TestReserveRejectsUnknownDatasetAndBadCost(t *testing.T) {
	l := newBudgetLedger()

	if _, err := l.Reserve("ads", "q-1", milli(100)); !errors.Is(err, impl.ErrUnknownDataset) {
		t.Fatalf("reserve unknown dataset error = %v, want ErrUnknownDataset", err)
	}
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if _, err := l.Reserve("ads", " ", milli(100)); !errors.Is(err, impl.ErrBlankQuery) {
		t.Fatalf("blank query error = %v, want ErrBlankQuery", err)
	}
	if _, err := l.Reserve("ads", "q-1", impl.Budget{Milli: 0}); !errors.Is(err, impl.ErrInvalidCost) {
		t.Fatalf("zero cost error = %v, want ErrInvalidCost", err)
	}
	if _, err := l.Reserve("ads", "q-1", impl.Budget{Milli: -1}); !errors.Is(err, impl.ErrInvalidCost) {
		t.Fatalf("negative cost error = %v, want ErrInvalidCost", err)
	}
}

func TestReserveRejectsCostAboveRemaining(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if _, err := l.Reserve("ads", "q-1", milli(600)); err != nil {
		t.Fatalf("first reserve failed: %v", err)
	}

	if _, err := l.Reserve("ads", "q-2", milli(500)); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("over budget error = %v, want ErrBudgetExhausted", err)
	}
	remaining, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining failed: %v", err)
	}
	if remaining.Milli != 400 {
		t.Fatalf("remaining after rejected reserve = %d, want 400", remaining.Milli)
	}
	if got := l.Stats().Reserved; got != 1 {
		t.Fatalf("reserved tickets = %d, want 1", got)
	}
}

func TestReserveIsIdempotentPerQuery(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	first, err := l.Reserve("ads", "q-1", milli(300))
	if err != nil {
		t.Fatalf("first reserve failed: %v", err)
	}
	if first.ID == "" || first.State != impl.TicketReserved {
		t.Fatalf("ticket = %+v, want non-empty reserved ticket", first)
	}

	second, err := l.Reserve("ads", "q-1", milli(300))
	if err != nil {
		t.Fatalf("duplicate reserve failed: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("duplicate reserve ticket = %q, want %q", second.ID, first.ID)
	}
	remaining, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining failed: %v", err)
	}
	if remaining.Milli != 700 {
		t.Fatalf("remaining = %d, want 700", remaining.Milli)
	}
	if got := l.Stats().Reserved; got != 1 {
		t.Fatalf("reserved tickets = %d, want 1", got)
	}
}

func TestCommitClosesTicketOnce(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	ticket, err := l.Reserve("ads", "q-1", milli(250))
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := l.Commit(ticket); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	remaining, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining failed: %v", err)
	}
	if remaining.Milli != 750 {
		t.Fatalf("remaining after commit = %d, want 750", remaining.Milli)
	}
	if err := l.Commit(ticket); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("second commit error = %v, want ErrTicketClosed", err)
	}
	after, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining after second commit failed: %v", err)
	}
	if after.Milli != 750 {
		t.Fatalf("second commit changed remaining to %d, want 750", after.Milli)
	}
}

func TestCommitRejectsUnknownTicket(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if err := l.Commit(impl.Ticket{ID: "ticket-missing"}); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("unknown commit error = %v, want ErrTicketNotFound", err)
	}
}

func TestRefundRestoresBudgetAndAudits(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	ticket, err := l.Reserve("ads", "q-1", milli(250))
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := l.Refund(ticket, " "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank refund reason error = %v, want ErrBlankReason", err)
	}
	held, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining after rejected refund failed: %v", err)
	}
	if held.Milli != 750 {
		t.Fatalf("remaining after rejected refund = %d, want 750", held.Milli)
	}

	if err := l.Refund(ticket, "query failed"); err != nil {
		t.Fatalf("Refund failed: %v", err)
	}
	restored, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining after refund failed: %v", err)
	}
	if restored.Milli != 1000 {
		t.Fatalf("remaining after refund = %d, want 1000", restored.Milli)
	}
	if got := l.Stats().Refunded; got != 1 {
		t.Fatalf("refunded count = %d, want 1", got)
	}
}

func TestComposeSumsCommittedCosts(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	first, err := l.Reserve("ads", "q-1", milli(200))
	if err != nil {
		t.Fatalf("Reserve q-1 failed: %v", err)
	}
	second, err := l.Reserve("ads", "q-2", milli(300))
	if err != nil {
		t.Fatalf("Reserve q-2 failed: %v", err)
	}
	for _, ticket := range []impl.Ticket{first, second} {
		if err := l.Commit(ticket); err != nil {
			t.Fatalf("Commit %s failed: %v", ticket.ID, err)
		}
	}

	total, err := l.Compose("ads", []impl.Ticket{first, second})
	if err != nil {
		t.Fatalf("Compose failed: %v", err)
	}
	if total.Milli != 500 {
		t.Fatalf("serial compose = %d, want 500", total.Milli)
	}
	single, err := l.Compose("ads", []impl.Ticket{first})
	if err != nil {
		t.Fatalf("single compose failed: %v", err)
	}
	if single.Milli != 200 {
		t.Fatalf("single compose = %d, want 200", single.Milli)
	}
}

func TestComposeRejectsForeignTicket(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register ads failed: %v", err)
	}
	if err := l.Register("risk", milli(1000)); err != nil {
		t.Fatalf("Register risk failed: %v", err)
	}
	adsTicket, err := l.Reserve("ads", "q-1", milli(100))
	if err != nil {
		t.Fatalf("Reserve ads failed: %v", err)
	}
	riskTicket, err := l.Reserve("risk", "q-2", milli(100))
	if err != nil {
		t.Fatalf("Reserve risk failed: %v", err)
	}
	if err := l.Commit(adsTicket); err != nil {
		t.Fatalf("Commit ads failed: %v", err)
	}
	if err := l.Commit(riskTicket); err != nil {
		t.Fatalf("Commit risk failed: %v", err)
	}

	_, err = l.Compose("ads", []impl.Ticket{adsTicket, riskTicket})
	if !errors.Is(err, impl.ErrTicketMismatch) {
		t.Fatalf("foreign ticket compose error = %v, want ErrTicketMismatch", err)
	}
}

func TestSetParallelGroupValidatesInput(t *testing.T) {
	l := newBudgetLedger()

	if err := l.SetParallelGroup(" ", "group-a"); !errors.Is(err, impl.ErrBlankDataset) {
		t.Fatalf("blank dataset group error = %v, want ErrBlankDataset", err)
	}
	if err := l.SetParallelGroup("ads", "group-a"); !errors.Is(err, impl.ErrUnknownDataset) {
		t.Fatalf("unknown dataset group error = %v, want ErrUnknownDataset", err)
	}
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := l.SetParallelGroup("ads", " "); !errors.Is(err, impl.ErrBlankGroup) {
		t.Fatalf("blank group error = %v, want ErrBlankGroup", err)
	}
	if err := l.SetParallelGroup("ads", "group-a"); err != nil {
		t.Fatalf("SetParallelGroup failed: %v", err)
	}
	if err := l.SetParallelGroup("ads", "group-b"); err != nil {
		t.Fatalf("replacing parallel group failed: %v", err)
	}
}

func TestResetRequiresNoOpenReservations(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	ticket, err := l.Reserve("ads", "q-1", milli(200))
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := l.Reset("ads"); !errors.Is(err, impl.ErrActiveTickets) {
		t.Fatalf("reset with open reservation error = %v, want ErrActiveTickets", err)
	}
	if err := l.Commit(ticket); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if err := l.Reset("ads"); err != nil {
		t.Fatalf("Reset after commit failed: %v", err)
	}
	remaining, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining after reset failed: %v", err)
	}
	if remaining.Milli != 1000 {
		t.Fatalf("remaining after reset = %d, want 1000", remaining.Milli)
	}
	stats := l.Stats()
	if stats.Resets != 1 || stats.Committed != 1 {
		t.Fatalf("stats after reset = %+v, want one reset and one committed", stats)
	}
}

func TestStatsCountsTransitions(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	first, err := l.Reserve("ads", "q-1", milli(100))
	if err != nil {
		t.Fatalf("Reserve q-1 failed: %v", err)
	}
	if err := l.Commit(first); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	second, err := l.Reserve("ads", "q-2", milli(200))
	if err != nil {
		t.Fatalf("Reserve q-2 failed: %v", err)
	}
	if err := l.Refund(second, "upstream timeout"); err != nil {
		t.Fatalf("Refund failed: %v", err)
	}
	if _, err := l.Reserve("ads", "q-3", milli(5000)); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("over budget error = %v, want ErrBudgetExhausted", err)
	}

	stats := l.Stats()
	if stats.Datasets != 1 || stats.Reserved != 2 || stats.Committed != 1 || stats.Refunded != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want datasets 1 reserved 2 committed 1 refunded 1 rejected 1", stats)
	}
}

func TestConcurrentReserveHonoursBudget(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, exhausted, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := l.Reserve("ads", fmt.Sprintf("q-%02d", i), milli(300))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrBudgetExhausted):
				exhausted++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if ok != 3 || exhausted != workers-3 || other != 0 {
		t.Fatalf("reserve results ok=%d exhausted=%d other=%d, want 3/%d/0", ok, exhausted, other, workers-3)
	}
	remaining, err := l.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining failed: %v", err)
	}
	if remaining.Milli != 100 {
		t.Fatalf("remaining after concurrent reserves = %d, want 100", remaining.Milli)
	}
}

func TestSnapshotRestoreKeepsUsageAndAudit(t *testing.T) {
	l := newBudgetLedger()
	if err := l.Register("ads", milli(1000)); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	first, err := l.Reserve("ads", "q-1", milli(250))
	if err != nil {
		t.Fatalf("Reserve q-1 failed: %v", err)
	}
	if err := l.Commit(first); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if _, err := l.Reserve("ads", "q-2", milli(100)); err != nil {
		t.Fatalf("Reserve q-2 failed: %v", err)
	}

	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	restored := newBudgetLedger()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	remaining, err := restored.Remaining("ads")
	if err != nil {
		t.Fatalf("remains after restore failed: %v", err)
	}
	if remaining.Milli != 650 {
		t.Fatalf("remaining after restore = %d, want 650", remaining.Milli)
	}
	stats := restored.Stats()
	if stats.Reserved != 2 || stats.Committed != 1 {
		t.Fatalf("restored stats = %+v, want reserved 2 committed 1", stats)
	}

	if err := restored.Restore([]byte("{")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	after, err := restored.Remaining("ads")
	if err != nil {
		t.Fatalf("Remaining after corrupt restore failed: %v", err)
	}
	if after.Milli != 650 {
		t.Fatalf("corrupt restore changed remaining to %d, want 650", after.Milli)
	}
}
