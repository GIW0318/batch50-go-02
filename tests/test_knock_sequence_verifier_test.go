package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-net-05"
)

var knockStart = time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)

func verifierConfig() impl.VerifierConfig {
	return impl.VerifierConfig{
		MaxSources:     2,
		MaxFailures:    2,
		LockDuration:   2 * time.Minute,
		MaxPolicyPorts: 4,
		DefaultWindow:  30 * time.Second,
		IdleRetention:  5 * time.Minute,
	}
}

func newVerifier(t *testing.T) *impl.KnockSequenceVerifier {
	t.Helper()
	verifier := impl.NewKnockSequenceVerifier(verifierConfig())
	if err := verifier.RegisterPolicy("bastion-a", []int{4001, 4002, 4003}, time.Minute); err != nil {
		t.Fatalf("RegisterPolicy failed: %v", err)
	}
	return verifier
}

func mustKnock(t *testing.T, verifier *impl.KnockSequenceVerifier, source string, port int, at time.Time) impl.Progress {
	t.Helper()
	progress, err := verifier.Knock(source, port, at)
	if err != nil {
		t.Fatalf("Knock(%s,%d) failed: %v", source, port, err)
	}
	return progress
}

func TestRegisterPolicyRejectsBlankEmptyAndInvalidPorts(t *testing.T) {
	verifier := impl.NewKnockSequenceVerifier(verifierConfig())
	if err := verifier.RegisterPolicy("  ", []int{4001}, time.Minute); !errors.Is(err, impl.ErrBlankPolicy) {
		t.Fatalf("blank name error = %v, want ErrBlankPolicy", err)
	}
	if err := verifier.RegisterPolicy("p-empty", nil, time.Minute); !errors.Is(err, impl.ErrEmptySequence) {
		t.Fatalf("empty sequence error = %v, want ErrEmptySequence", err)
	}
	for _, port := range []int{0, 65536, -1} {
		if err := verifier.RegisterPolicy("p-port", []int{port}, time.Minute); !errors.Is(err, impl.ErrInvalidPort) {
			t.Fatalf("port %d error = %v, want ErrInvalidPort", port, err)
		}
	}
	if err := verifier.RegisterPolicy("p-dup", []int{4101, 4101}, time.Minute); !errors.Is(err, impl.ErrDuplicatePort) {
		t.Fatalf("duplicate port error = %v, want ErrDuplicatePort", err)
	}
	if err := verifier.RegisterPolicy("p-long", []int{4201, 4202, 4203, 4204, 4205}, time.Minute); !errors.Is(err, impl.ErrPolicyPortsExceeded) {
		t.Fatalf("long policy error = %v, want ErrPolicyPortsExceeded", err)
	}
}

func TestRegisterPolicyRejectsDuplicateNameAndFirstPortConflict(t *testing.T) {
	verifier := newVerifier(t)
	if err := verifier.RegisterPolicy("bastion-a", []int{4301}, time.Minute); !errors.Is(err, impl.ErrDuplicatePolicy) {
		t.Fatalf("duplicate policy error = %v, want ErrDuplicatePolicy", err)
	}
	if err := verifier.RegisterPolicy("bastion-b", []int{4001, 4302}, time.Minute); !errors.Is(err, impl.ErrFirstPortConflict) {
		t.Fatalf("first port conflict error = %v, want ErrFirstPortConflict", err)
	}
	if err := verifier.RegisterPolicy("bastion-c", []int{4303}, time.Minute); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	policies := verifier.Policies()
	if len(policies) != 2 || policies[0] != "bastion-a" || policies[1] != "bastion-c" {
		t.Fatalf("policies = %v, want [bastion-a bastion-c]", policies)
	}
}

func TestKnockStartsBoundSequenceAndAdvances(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"

	progress := mustKnock(t, verifier, source, 4001, knockStart)
	if progress.Policy != "bastion-a" || progress.Step != 1 || progress.Completed {
		t.Fatalf("first knock progress = %+v, want policy=bastion-a step=1", progress)
	}
	progress = mustKnock(t, verifier, source, 4002, knockStart.Add(10*time.Second))
	if progress.Step != 2 || progress.Completed {
		t.Fatalf("second knock progress = %+v, want step=2", progress)
	}
	stored, err := verifier.Status(source)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if stored.Step != 2 || stored.Policy != "bastion-a" {
		t.Fatalf("stored progress = %+v, want step=2 policy=bastion-a", stored)
	}
}

func TestKnockRejectsOutOfOrderPort(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)

	if _, err := verifier.Knock(source, 4003, knockStart.Add(5*time.Second)); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("out of order error = %v, want ErrOutOfOrder", err)
	}
	progress, err := verifier.Status(source)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if progress.Step != 1 || progress.Ignored != 1 {
		t.Fatalf("progress after mismatch = %+v, want step=1 ignored=1", progress)
	}
	progress = mustKnock(t, verifier, source, 4002, knockStart.Add(10*time.Second))
	if progress.Step != 2 {
		t.Fatalf("recovery knock step = %d, want 2", progress.Step)
	}
}

func TestKnockRejectsKnockOutsideWindow(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)

	if _, err := verifier.Knock(source, 4002, knockStart.Add(61*time.Second)); !errors.Is(err, impl.ErrWindowExpired) {
		t.Fatalf("late knock error = %v, want ErrWindowExpired", err)
	}
}

func TestKnockCompletesSequence(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)
	mustKnock(t, verifier, source, 4002, knockStart.Add(time.Second))
	progress := mustKnock(t, verifier, source, 4003, knockStart.Add(2*time.Second))
	if !progress.Completed || progress.Step != 3 {
		t.Fatalf("final progress = %+v, want completed step=3", progress)
	}
}

func TestStatusUnknownSourceReturnsNotFound(t *testing.T) {
	verifier := newVerifier(t)
	if _, err := verifier.Status("203.0.113.77"); !errors.Is(err, impl.ErrSourceNotFound) {
		t.Fatalf("unknown source status error = %v, want ErrSourceNotFound", err)
	}
}

func TestIssueTicketRequiresCompletedSequence(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)
	if _, err := verifier.IssueTicket(source); !errors.Is(err, impl.ErrIncompleteSequence) {
		t.Fatalf("incomplete issue error = %v, want ErrIncompleteSequence", err)
	}
	if _, err := verifier.IssueTicket("203.0.113.77"); !errors.Is(err, impl.ErrSourceNotFound) {
		t.Fatalf("unknown source issue error = %v, want ErrSourceNotFound", err)
	}
	mustKnock(t, verifier, source, 4002, knockStart.Add(time.Second))
	mustKnock(t, verifier, source, 4003, knockStart.Add(2*time.Second))
	ticket, err := verifier.IssueTicket(source)
	if err != nil {
		t.Fatalf("issue after completion failed: %v", err)
	}
	if ticket == "" {
		t.Fatal("IssueTicket returned an empty ticket")
	}
}

func TestConsumeTicketBindsSource(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)
	mustKnock(t, verifier, source, 4002, knockStart.Add(time.Second))
	mustKnock(t, verifier, source, 4003, knockStart.Add(2*time.Second))
	ticket, err := verifier.IssueTicket(source)
	if err != nil {
		t.Fatalf("IssueTicket failed: %v", err)
	}

	if err := verifier.ConsumeTicket("203.0.113.50", ticket); !errors.Is(err, impl.ErrTicketMismatch) {
		t.Fatalf("wrong source consume error = %v, want ErrTicketMismatch", err)
	}
	if err := verifier.ConsumeTicket(source, ticket); err != nil {
		t.Fatalf("valid consume failed: %v", err)
	}
	progress, err := verifier.Status(source)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if progress.Completed || progress.Step != 0 {
		t.Fatalf("progress after consume = %+v, want reset", progress)
	}
}

func TestLockBlocksKnocks(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)
	if err := verifier.Lock(source); err != nil {
		t.Fatalf("Lock failed: %v", err)
	}
	if _, err := verifier.Knock(source, 4002, knockStart.Add(time.Second)); !errors.Is(err, impl.ErrSourceLocked) {
		t.Fatalf("locked knock error = %v, want ErrSourceLocked", err)
	}
	progress, err := verifier.Status(source)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if !progress.Locked {
		t.Fatalf("status not locked: %+v", progress)
	}
	if err := verifier.Lock("203.0.113.77"); !errors.Is(err, impl.ErrSourceNotFound) {
		t.Fatalf("lock unknown source error = %v, want ErrSourceNotFound", err)
	}
}

func TestRepeatedFailuresAutoLock(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)
	if _, err := verifier.Knock(source, 4003, knockStart.Add(time.Second)); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("first failure error = %v, want ErrOutOfOrder", err)
	}
	if _, err := verifier.Knock(source, 4003, knockStart.Add(2*time.Second)); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("second failure error = %v, want ErrOutOfOrder", err)
	}
	if _, err := verifier.Knock(source, 4002, knockStart.Add(3*time.Second)); !errors.Is(err, impl.ErrSourceLocked) {
		t.Fatalf("knock after auto lock error = %v, want ErrSourceLocked", err)
	}
	progress, err := verifier.Status(source)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if !progress.Locked {
		t.Fatalf("auto lock status = %+v, want locked", progress)
	}
}

func TestSweepRemovesIdleSources(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)

	if got := verifier.Sweep(knockStart.Add(5*time.Minute + time.Second)); got != 1 {
		t.Fatalf("Sweep removed %d sources, want 1", got)
	}
	if _, err := verifier.Status(source); !errors.Is(err, impl.ErrSourceNotFound) {
		t.Fatalf("idle source still present: %v", err)
	}
}

func TestSourceCapacityLimitAndSweep(t *testing.T) {
	verifier := newVerifier(t)
	if err := verifier.RegisterPolicy("bastion-b", []int{5001, 5002}, time.Minute); err != nil {
		t.Fatalf("RegisterPolicy failed: %v", err)
	}
	if err := verifier.RegisterPolicy("bastion-c", []int{6001}, time.Minute); err != nil {
		t.Fatalf("RegisterPolicy failed: %v", err)
	}
	mustKnock(t, verifier, "198.51.100.21", 4001, knockStart)
	mustKnock(t, verifier, "198.51.100.22", 5001, knockStart)

	if _, err := verifier.Knock("198.51.100.23", 6001, knockStart.Add(time.Second)); !errors.Is(err, impl.ErrSourceLimit) {
		t.Fatalf("over capacity error = %v, want ErrSourceLimit", err)
	}
	if got := verifier.Sweep(knockStart.Add(5*time.Minute + time.Second)); got != 2 {
		t.Fatalf("Sweep removed %d sources, want 2", got)
	}
	if _, err := verifier.Knock("198.51.100.23", 6001, knockStart.Add(6*time.Minute)); err != nil {
		t.Fatalf("knock after sweep failed: %v", err)
	}
}

func TestConcurrentKnocksAdvanceOnce(t *testing.T) {
	verifier := newVerifier(t)
	source := "198.51.100.9"
	mustKnock(t, verifier, source, 4001, knockStart)

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		accepted int
		rejected int
		other    int
	)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := verifier.Knock(source, 4002, knockStart.Add(time.Second))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				accepted++
			case errors.Is(err, impl.ErrOutOfOrder):
				rejected++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if other != 0 {
		t.Fatalf("unexpected knock errors: %d", other)
	}
	if accepted != 1 || rejected != 1 {
		t.Fatalf("accepted=%d rejected=%d, want accepted=1 rejected=1", accepted, rejected)
	}
	progress, err := verifier.Status(source)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if progress.Step != 2 {
		t.Fatalf("step after concurrent knocks = %d, want 2", progress.Step)
	}
}

func TestSnapshotRestoreAndBadSnapshot(t *testing.T) {
	verifier := newVerifier(t)
	knockSource := "198.51.100.9"
	mustKnock(t, verifier, knockSource, 4001, knockStart)
	mustKnock(t, verifier, knockSource, 4002, knockStart.Add(time.Second))
	data, err := verifier.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned no bytes")
	}

	target := impl.NewKnockSequenceVerifier(impl.VerifierConfig{
		MaxSources:     1,
		MaxFailures:    5,
		LockDuration:   time.Minute,
		MaxPolicyPorts: 2,
		DefaultWindow:  10 * time.Second,
		IdleRetention:  time.Minute,
	})
	if err := target.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	progress, err := target.Status(knockSource)
	if err != nil {
		t.Fatalf("restored Status failed: %v", err)
	}
	if progress.Step != 2 || progress.Policy != "bastion-a" {
		t.Fatalf("restored progress = %+v, want step=2 policy=bastion-a", progress)
	}
	progress, err = target.Knock(knockSource, 4003, knockStart.Add(2*time.Second))
	if err != nil {
		t.Fatalf("restored Knock failed: %v", err)
	}
	if !progress.Completed {
		t.Fatalf("restored sequence did not complete: %+v", progress)
	}
	ticket, err := target.IssueTicket(knockSource)
	if err != nil {
		t.Fatalf("restored IssueTicket failed: %v", err)
	}
	if err := target.Restore([]byte("not-a-knock-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if err := target.ConsumeTicket(knockSource, ticket); err != nil {
		t.Fatalf("ticket lost after failed restore: %v", err)
	}
}
