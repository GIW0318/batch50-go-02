package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth2-04"
)

var shieldClock = time.Date(2026, 6, 18, 14, 0, 0, 0, time.UTC)

func shieldConfig() impl.ShieldConfig {
	return impl.ShieldConfig{
		Window:               time.Minute,
		MaxRequestsPerWindow: 3,
		MaxAuditTail:         4,
		BaseWorkUnits:        5,
		MaxWorkUnits:         1000,
		MaxLoginFailures:     3,
	}
}

func newShield() *impl.EnumerationResponseShield {
	shield := impl.NewEnumerationResponseShield(shieldConfig())
	shield.SetNow(shieldClock)
	return shield
}

func TestCheckRegisterReturnsUniformVerdict(t *testing.T) {
	shield := newShield()
	verdict := shield.CheckRegister("alice@example.test")
	if !verdict.Accepted {
		t.Fatalf("verdict not accepted: %+v", verdict)
	}
	if verdict.Status != impl.ShieldStatusOK {
		t.Fatalf("status = %q, want %q", verdict.Status, impl.ShieldStatusOK)
	}
	if verdict.WorkUnits != 5 {
		t.Fatalf("work units = %d, want 5", verdict.WorkUnits)
	}
	if verdict.RetryAfterSeconds != 0 {
		t.Fatalf("retry after = %d, want 0", verdict.RetryAfterSeconds)
	}
}

func TestCheckRegisterRejectsBlankIdentifier(t *testing.T) {
	shield := newShield()
	verdict := shield.CheckRegister("   ")
	if verdict.Accepted {
		t.Fatalf("blank identifier was accepted: %+v", verdict)
	}
	if verdict.Status != impl.ShieldStatusInvalid {
		t.Fatalf("status = %q, want %q", verdict.Status, impl.ShieldStatusInvalid)
	}
	if verdict.WorkUnits != 0 {
		t.Fatalf("work units = %d, want 0", verdict.WorkUnits)
	}
}

func TestRequestResetRejectsBlankIdentifier(t *testing.T) {
	shield := newShield()
	if _, err := shield.RequestReset(""); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank identifier error = %v, want ErrBlankIdentifier", err)
	}
	if n := shield.WindowCount(""); n != 0 {
		t.Fatalf("window count for blank identifier = %d, want 0", n)
	}
}

func TestRequestResetReturnsVerdict(t *testing.T) {
	shield := newShield()
	verdict, err := shield.RequestReset("bob@example.test")
	if err != nil {
		t.Fatalf("RequestReset failed: %v", err)
	}
	if !verdict.Accepted || verdict.Status != impl.ShieldStatusOK {
		t.Fatalf("unexpected reset verdict: %+v", verdict)
	}
	if verdict.WorkUnits != 5 {
		t.Fatalf("work units = %d, want 5", verdict.WorkUnits)
	}
}

func TestSetLatencyBudgetValidatesRange(t *testing.T) {
	shield := newShield()
	if err := shield.SetLatencyBudget(0); !errors.Is(err, impl.ErrLatencyBudget) {
		t.Fatalf("zero budget error = %v, want ErrLatencyBudget", err)
	}
	if err := shield.SetLatencyBudget(-3); !errors.Is(err, impl.ErrLatencyBudget) {
		t.Fatalf("negative budget error = %v, want ErrLatencyBudget", err)
	}
	if err := shield.SetLatencyBudget(100000); !errors.Is(err, impl.ErrLatencyBudget) {
		t.Fatalf("over cap budget error = %v, want ErrLatencyBudget", err)
	}
	if err := shield.SetLatencyBudget(9); err != nil {
		t.Fatalf("valid budget rejected: %v", err)
	}
	if got := shield.CheckRegister("carol@example.test").WorkUnits; got != 9 {
		t.Fatalf("work units after budget change = %d, want 9", got)
	}
}

func TestThrottleTriggersAtWindowLimit(t *testing.T) {
	shield := newShield()
	identifier := "dave@example.test"
	shield.CheckRegister(identifier)
	shield.CheckRegister(identifier)
	if shield.Throttle(identifier) {
		t.Fatalf("throttled after 2 requests, want threshold 3")
	}
	shield.CheckRegister(identifier)
	if !shield.Throttle(identifier) {
		t.Fatalf("not throttled after 3 requests")
	}
}

func TestThrottleResetsAfterWindow(t *testing.T) {
	shield := newShield()
	identifier := "erin@example.test"
	for i := 0; i < 3; i++ {
		shield.CheckRegister(identifier)
	}
	if !shield.Throttle(identifier) {
		t.Fatalf("not throttled at the window limit")
	}
	shield.SetNow(shieldClock.Add(61 * time.Second))
	if shield.Throttle(identifier) {
		t.Fatalf("still throttled after the window elapsed")
	}
	if n := shield.WindowCount(identifier); n != 0 {
		t.Fatalf("window count after roll = %d, want 0", n)
	}
}

func TestWindowCountCountsRequestsForIdentifier(t *testing.T) {
	shield := newShield()
	identifier := "frank@example.test"
	if n := shield.WindowCount(identifier); n != 0 {
		t.Fatalf("fresh window count = %d, want 0", n)
	}
	shield.CheckRegister(identifier)
	shield.CheckRegister(identifier)
	if n := shield.WindowCount(identifier); n != 2 {
		t.Fatalf("window count = %d, want 2", n)
	}
	if n := shield.WindowCount("other@example.test"); n != 0 {
		t.Fatalf("window count of another identifier = %d, want 0", n)
	}
}

func TestAuditTailReturnsNewestFirst(t *testing.T) {
	shield := newShield()
	identifier := "grace@example.test"
	shield.CheckRegister(identifier)
	if _, err := shield.RequestReset(identifier); err != nil {
		t.Fatalf("RequestReset failed: %v", err)
	}
	if err := shield.ObserveLogin(identifier, true); err != nil {
		t.Fatalf("ObserveLogin failed: %v", err)
	}
	tail := shield.AuditTail(2)
	if len(tail) != 2 {
		t.Fatalf("tail length = %d, want 2", len(tail))
	}
	if tail[0].Entry != impl.EntryLogin || tail[1].Entry != impl.EntryReset {
		t.Fatalf("tail order = %q,%q, want login,reset", tail[0].Entry, tail[1].Entry)
	}
	if tail[0].Identifier != identifier {
		t.Fatalf("tail identifier = %q, want %q", tail[0].Identifier, identifier)
	}
	if !tail[1].At.Equal(shieldClock) {
		t.Fatalf("tail timestamp = %v, want %v", tail[1].At, shieldClock)
	}
}

func TestAuditTailHonorsCapAndNonPositive(t *testing.T) {
	shield := newShield()
	identifier := "heidi@example.test"
	for i := 0; i < 6; i++ {
		if err := shield.ObserveLogin(identifier, i%2 == 0); err != nil {
			t.Fatalf("ObserveLogin %d failed: %v", i, err)
		}
	}
	if tail := shield.AuditTail(100); len(tail) != 4 {
		t.Fatalf("capped tail length = %d, want 4", len(tail))
	}
	if tail := shield.AuditTail(1); len(tail) != 1 {
		t.Fatalf("tail length = %d, want 1", len(tail))
	}
	if tail := shield.AuditTail(0); len(tail) != 0 {
		t.Fatalf("zero tail length = %d, want 0", len(tail))
	}
	if tail := shield.AuditTail(-2); len(tail) != 0 {
		t.Fatalf("negative tail length = %d, want 0", len(tail))
	}
}

func TestObserveLoginLocksAfterFailures(t *testing.T) {
	shield := newShield()
	identifier := "ivan@example.test"
	if err := shield.ObserveLogin(identifier, false); err != nil {
		t.Fatalf("first failure failed: %v", err)
	}
	if err := shield.ObserveLogin(identifier, false); err != nil {
		t.Fatalf("second failure failed: %v", err)
	}
	if shield.Locked(identifier) {
		t.Fatalf("locked after 2 failures, want threshold 3")
	}
	if err := shield.ObserveLogin(identifier, false); err != nil {
		t.Fatalf("third failure failed: %v", err)
	}
	if !shield.Locked(identifier) {
		t.Fatalf("not locked after 3 failures")
	}
	tail := shield.AuditTail(1)
	if len(tail) != 1 || !tail[0].Locked || tail[0].Failures != 3 {
		t.Fatalf("audit entry = %+v, want locked with 3 failures", tail)
	}
}

func TestObserveLoginSuccessClearsFailures(t *testing.T) {
	shield := newShield()
	identifier := "judy@example.test"
	if err := shield.ObserveLogin(identifier, false); err != nil {
		t.Fatalf("first failure failed: %v", err)
	}
	if err := shield.ObserveLogin(identifier, false); err != nil {
		t.Fatalf("second failure failed: %v", err)
	}
	if err := shield.ObserveLogin(identifier, true); err != nil {
		t.Fatalf("successful login failed: %v", err)
	}
	if shield.Locked(identifier) {
		t.Fatalf("locked after a successful login")
	}
	tail := shield.AuditTail(1)
	if len(tail) != 1 || tail[0].Failures != 0 || tail[0].Locked {
		t.Fatalf("audit entry = %+v, want zero failures and not locked", tail)
	}
}

func TestRegisterIdentifierIsValidatedAndIdempotent(t *testing.T) {
	shield := newShield()
	if err := shield.RegisterIdentifier("   "); !errors.Is(err, impl.ErrBlankIdentifier) {
		t.Fatalf("blank identifier error = %v, want ErrBlankIdentifier", err)
	}
	identifier := "kate@example.test"
	if err := shield.RegisterIdentifier(identifier); err != nil {
		t.Fatalf("RegisterIdentifier failed: %v", err)
	}
	if err := shield.RegisterIdentifier(identifier); err != nil {
		t.Fatalf("repeated RegisterIdentifier failed: %v", err)
	}
	shield.CheckRegister(identifier)
	tail := shield.AuditTail(1)
	if len(tail) != 1 || !tail[0].Exists {
		t.Fatalf("audit entry = %+v, want registered identifier flagged as existing", tail)
	}
}

func TestSnapshotRestoreKeepsWindowsAndAudit(t *testing.T) {
	shield := newShield()
	counted := "liam@example.test"
	locked := "nora@example.test"
	shield.CheckRegister(counted)
	shield.CheckRegister(counted)
	for i := 0; i < 3; i++ {
		if err := shield.ObserveLogin(locked, false); err != nil {
			t.Fatalf("ObserveLogin %d failed: %v", i, err)
		}
	}
	data, err := shield.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot failed: err=%v len=%d", err, len(data))
	}
	restored := impl.NewEnumerationResponseShield(shieldConfig())
	restored.SetNow(shieldClock)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if n := restored.WindowCount(counted); n != 2 {
		t.Fatalf("restored window count = %d, want 2", n)
	}
	if !restored.Locked(locked) {
		t.Fatalf("restored lock state was lost")
	}
	if tail := restored.AuditTail(3); len(tail) != 3 {
		t.Fatalf("restored tail length = %d, want 3", len(tail))
	}
	if got := restored.CheckRegister(counted).WorkUnits; got != 5 {
		t.Fatalf("restored work units = %d, want 5", got)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	shield := newShield()
	identifier := "mia@example.test"
	shield.CheckRegister(identifier)
	before := shield.WindowCount(identifier)
	if err := shield.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt snapshot error = %v, want ErrBadSnapshot", err)
	}
	if after := shield.WindowCount(identifier); after != before {
		t.Fatalf("state damaged: before=%d after=%d", before, after)
	}
	if before != 1 {
		t.Fatalf("window count before restore = %d, want 1", before)
	}
}
