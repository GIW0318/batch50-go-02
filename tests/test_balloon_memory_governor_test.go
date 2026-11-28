package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-sys-virt-04"
)

var balloonClock = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)

func balloonPolicy() impl.Policy {
	return impl.Policy{
		PageSize:        4096,
		MaxOversubRatio: 0,
		MaxUnacked:      2,
		AckTimeout:      5 * time.Second,
		HistoryLimit:    8,
	}
}

func balloonGovernor(t *testing.T, total, reserved int) *impl.BalloonMemoryGovernor {
	t.Helper()
	g := impl.NewBalloonMemoryGovernor(balloonPolicy())
	if err := g.SetNow(balloonClock); err != nil {
		t.Fatalf("SetNow failed: %v", err)
	}
	if err := g.SetLimit(total, reserved); err != nil {
		t.Fatalf("SetLimit(%d, %d) failed: %v", total, reserved, err)
	}
	return g
}

func stepTotal(steps []int) int {
	total := 0
	for _, step := range steps {
		total += step
	}
	return total
}

func TestSetLimitValidatesGeometry(t *testing.T) {
	g := impl.NewBalloonMemoryGovernor(balloonPolicy())

	if err := g.SetLimit(0, 0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("zero total error = %v, want ErrInvalidLimit", err)
	}
	if err := g.SetLimit(100, -1); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("negative reserved error = %v, want ErrInvalidLimit", err)
	}
	if err := g.SetLimit(100, 100); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("reserved equal to total error = %v, want ErrInvalidLimit", err)
	}
	if err := g.SetLimit(100, 10); err != nil {
		t.Fatalf("valid SetLimit failed: %v", err)
	}
	usage := g.Usage()
	if usage.Total != 100 || usage.Reserved != 10 || usage.Target != 100 || usage.Actual != 100 || usage.Gen != 0 {
		t.Fatalf("initial usage = %+v, want 100 total, 10 reserved, full target", usage)
	}
}

func TestSetTargetStaysWithinBounds(t *testing.T) {
	g := balloonGovernor(t, 100, 10)

	if err := g.SetTarget(9); !errors.Is(err, impl.ErrTargetOutOfRange) {
		t.Fatalf("target below reserved error = %v, want ErrTargetOutOfRange", err)
	}
	if err := g.SetTarget(101); !errors.Is(err, impl.ErrTargetOutOfRange) {
		t.Fatalf("target above total error = %v, want ErrTargetOutOfRange", err)
	}
	if err := g.SetTarget(60); err != nil {
		t.Fatalf("valid SetTarget failed: %v", err)
	}
	if got := g.Usage().Target; got != 60 {
		t.Fatalf("target = %d, want 60", got)
	}
}

func TestInflateMovesTargetAndBumpsGeneration(t *testing.T) {
	g := balloonGovernor(t, 100, 10)

	ack, err := g.Inflate(30)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}
	if ack.Gen != 1 || ack.Requested != 30 || ack.Accepted != 30 {
		t.Fatalf("ack = %+v, want generation 1 accepting 30 pages", ack)
	}
	if ack.Target != 70 || ack.Pending != 30 || ack.Actual != 100 {
		t.Fatalf("ack = %+v, want target 70 with 30 pending and actual 100", ack)
	}
	if got := g.Usage().Gen; got != 1 {
		t.Fatalf("usage generation = %d, want 1", got)
	}
}

func TestInflateRejectsBadCountAndReservedFloor(t *testing.T) {
	g := balloonGovernor(t, 100, 10)

	if _, err := g.Inflate(0); !errors.Is(err, impl.ErrBadPageCount) {
		t.Fatalf("zero page inflate error = %v, want ErrBadPageCount", err)
	}
	if _, err := g.Inflate(-5); !errors.Is(err, impl.ErrBadPageCount) {
		t.Fatalf("negative page inflate error = %v, want ErrBadPageCount", err)
	}
	if _, err := g.Inflate(95); !errors.Is(err, impl.ErrReservedFloor) {
		t.Fatalf("deep inflate error = %v, want ErrReservedFloor", err)
	}
	if got := g.Usage().Target; got != 100 {
		t.Fatalf("target after rejected inflate = %d, want 100", got)
	}
}

func TestDeflateMovesTargetUpAndRejectsOverTotal(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	if _, err := g.Inflate(40); err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}

	ack, err := g.Deflate(20)
	if err != nil {
		t.Fatalf("Deflate failed: %v", err)
	}
	if ack.Target != 80 || ack.Gen != 2 {
		t.Fatalf("deflate ack = %+v, want target 80 at generation 2", ack)
	}
	if _, err := g.Deflate(30); !errors.Is(err, impl.ErrTargetOutOfRange) {
		t.Fatalf("deflate over total error = %v, want ErrTargetOutOfRange", err)
	}
}

func TestAckCreditsPendingPages(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	ack, err := g.Inflate(30)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}

	if err := g.Ack(ack.Gen, 12); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}
	usage := g.Usage()
	if usage.Pending != 18 || usage.Actual != 88 || usage.Reclaimed != 12 {
		t.Fatalf("usage after ack = %+v, want pending 18, actual 88, reclaimed 12", usage)
	}
	if usage.Target != 70 {
		t.Fatalf("target after ack = %d, want 70", usage.Target)
	}
}

func TestAckRejectsStaleGenerationAndNegativeFreed(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	if _, err := g.Inflate(10); err != nil {
		t.Fatalf("first Inflate failed: %v", err)
	}
	second, err := g.Inflate(10)
	if err != nil {
		t.Fatalf("second Inflate failed: %v", err)
	}

	if err := g.Ack(second.Gen-1, 5); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale generation ack error = %v, want ErrStaleGeneration", err)
	}
	if err := g.Ack(second.Gen, -1); !errors.Is(err, impl.ErrBadAck) {
		t.Fatalf("negative freed ack error = %v, want ErrBadAck", err)
	}
}

func TestUsageConvertsPagesToBytes(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	ack, err := g.Inflate(20)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}
	if err := g.Ack(ack.Gen, 5); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}

	usage := g.Usage()
	if usage.AvailableBytes != int64(95*4096) {
		t.Fatalf("available bytes = %d, want %d", usage.AvailableBytes, 95*4096)
	}
	if usage.ReclaimedBytes != int64(5*4096) {
		t.Fatalf("reclaimed bytes = %d, want %d", usage.ReclaimedBytes, 5*4096)
	}
}

func TestReclaimPlansWithinReservedFloor(t *testing.T) {
	g := balloonGovernor(t, 64, 8)
	ack, err := g.Inflate(16)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}
	if err := g.Ack(ack.Gen, 16); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}

	plan, err := g.Reclaim(20)
	if err != nil {
		t.Fatalf("Reclaim(20) failed: %v", err)
	}
	if plan.Granted != 20 || plan.Deficit != 0 {
		t.Fatalf("plan = %+v, want 20 granted without deficit", plan)
	}
	if got := stepTotal(plan.Steps); got != plan.Granted {
		t.Fatalf("plan steps total %d, want %d", got, plan.Granted)
	}

	tight, err := g.Reclaim(60)
	if err != nil {
		t.Fatalf("Reclaim(60) failed: %v", err)
	}
	if tight.Granted != 40 || tight.Deficit != 20 {
		t.Fatalf("tight plan = %+v, want 40 granted and 20 deficit", tight)
	}
	if got := stepTotal(tight.Steps); got != tight.Granted {
		t.Fatalf("tight plan steps total %d, want %d", got, tight.Granted)
	}
}

func TestReclaimRejectsOversubscription(t *testing.T) {
	policy := balloonPolicy()
	policy.MaxOversubRatio = 1.5
	g := impl.NewBalloonMemoryGovernor(policy)
	if err := g.SetNow(balloonClock); err != nil {
		t.Fatalf("SetNow failed: %v", err)
	}
	if err := g.SetLimit(100, 10); err != nil {
		t.Fatalf("SetLimit failed: %v", err)
	}
	ack, err := g.Inflate(60)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}
	if err := g.Ack(ack.Gen, 60); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}

	if _, err := g.Reclaim(5); !errors.Is(err, impl.ErrOversubLimit) {
		t.Fatalf("oversubscribed reclaim error = %v, want ErrOversubLimit", err)
	}
}

func TestSetPolicyRejectsInvalidPolicy(t *testing.T) {
	g := impl.NewBalloonMemoryGovernor(balloonPolicy())

	cases := []struct {
		name  string
		patch func(*impl.Policy)
	}{
		{"zero page size", func(p *impl.Policy) { p.PageSize = 0 }},
		{"zero unacked cap", func(p *impl.Policy) { p.MaxUnacked = 0 }},
		{"zero ack timeout", func(p *impl.Policy) { p.AckTimeout = 0 }},
		{"zero history limit", func(p *impl.Policy) { p.HistoryLimit = 0 }},
	}
	for _, tc := range cases {
		bad := balloonPolicy()
		tc.patch(&bad)
		if err := g.SetPolicy(bad); !errors.Is(err, impl.ErrBadPolicy) {
			t.Fatalf("%s policy error = %v, want ErrBadPolicy", tc.name, err)
		}
	}
	if err := g.SetPolicy(balloonPolicy()); err != nil {
		t.Fatalf("valid SetPolicy failed: %v", err)
	}
}

func TestWatchdogMarksUncooperative(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	if _, err := g.Inflate(20); err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}

	first := balloonClock.Add(6 * time.Second)
	if err := g.Watchdog(first); err != nil {
		t.Fatalf("first Watchdog failed: %v", err)
	}
	if got := g.Usage().Unacked; got != 1 {
		t.Fatalf("unacked after first watchdog = %d, want 1", got)
	}
	if err := g.Watchdog(first.Add(6 * time.Second)); !errors.Is(err, impl.ErrGuestUnresponsive) {
		t.Fatalf("second Watchdog error = %v, want ErrGuestUnresponsive", err)
	}
	if !g.Usage().Uncooperative {
		t.Fatal("usage does not mark the guest uncooperative after the unacked cap")
	}
}

func TestHistoryIsCappedAtLimit(t *testing.T) {
	policy := balloonPolicy()
	policy.HistoryLimit = 3
	g := impl.NewBalloonMemoryGovernor(policy)
	if err := g.SetNow(balloonClock); err != nil {
		t.Fatalf("SetNow failed: %v", err)
	}
	if err := g.SetLimit(100, 10); err != nil {
		t.Fatalf("SetLimit failed: %v", err)
	}
	ack, err := g.Inflate(80)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}
	for i := 0; i < 5; i++ {
		if err := g.Ack(ack.Gen, 10); err != nil {
			t.Fatalf("Ack %d failed: %v", i+1, err)
		}
	}
	if got := len(g.History()); got != 3 {
		t.Fatalf("history length = %d, want the capped 3 entries", got)
	}
}

func TestSnapshotRestoreKeepsBalloon(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	ack, err := g.Inflate(30)
	if err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}
	if err := g.Ack(ack.Gen, 12); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewBalloonMemoryGovernor(balloonPolicy())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	usage := restored.Usage()
	if usage.Total != 100 || usage.Reserved != 10 || usage.Target != 70 {
		t.Fatalf("restored usage = %+v, want the same limits and target", usage)
	}
	if usage.Actual != 88 || usage.Pending != 18 || usage.Reclaimed != 12 || usage.Gen != 1 {
		t.Fatalf("restored usage = %+v, want actual 88, pending 18, reclaimed 12", usage)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	g := balloonGovernor(t, 100, 10)
	if _, err := g.Inflate(30); err != nil {
		t.Fatalf("Inflate failed: %v", err)
	}

	if err := g.Restore([]byte(`{"total":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	usage := g.Usage()
	if usage.Total != 100 || usage.Target != 70 {
		t.Fatalf("corrupt Restore damaged the governor: %+v", usage)
	}
}
