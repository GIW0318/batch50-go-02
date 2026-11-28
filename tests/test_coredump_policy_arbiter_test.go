package task

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-sys2-03"
)

var coredumpNow = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

func coredumpLimits() impl.Limits {
	return impl.Limits{
		MaxDumpSize:    1 << 20,
		MaxTenantBytes: 4 << 20,
		MaxRetained:    3,
		MaxPatternLen:  32,
	}
}

func coredumpProc() impl.ProcInfo {
	return impl.ProcInfo{
		PID:         4242,
		Tenant:      "tenant-alpha",
		Comm:        "worker",
		Creds:       impl.Credentials{UID: 1000, GID: 1000, EUID: 1000, EGID: 1000},
		Dumpable:    true,
		PipeHandler: "",
		RLimitCore:  1 << 20,
	}
}

func TestTrackValidatesProcess(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())

	bad := coredumpProc()
	bad.PID = 0
	if err := a.Track(bad); !errors.Is(err, impl.ErrBadProcess) {
		t.Fatalf("zero pid error = %v, want ErrBadProcess", err)
	}
	blank := coredumpProc()
	blank.Tenant = "  "
	if err := a.Track(blank); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant error = %v, want ErrBlankTenant", err)
	}
	if err := a.Track(coredumpProc()); err != nil {
		t.Fatalf("valid Track failed: %v", err)
	}
}

func TestEvaluateRefusesPrivilegedProcess(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	proc := coredumpProc()
	proc.Dumpable = false
	proc.Creds.EUID = 0
	proc.Creds.Capabilities = 1 << 6

	d := a.Evaluate(proc)
	if d.Dump {
		t.Fatalf("privileged process decision = %+v, want no dump", d)
	}
	if d.Mode != impl.ModeNone {
		t.Fatalf("mode = %q, want %q", d.Mode, impl.ModeNone)
	}
	if d.Reason != impl.ReasonPrivileged {
		t.Fatalf("reason = %q, want %q", d.Reason, impl.ReasonPrivileged)
	}
}

func TestEvaluateUnprivilegedFileDump(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)

	d := a.Evaluate(coredumpProc())
	if !d.Dump {
		t.Fatalf("decision = %+v, want a file dump", d)
	}
	if d.Mode != impl.ModeFile {
		t.Fatalf("mode = %q, want %q", d.Mode, impl.ModeFile)
	}
	if d.Owner != 1000 {
		t.Fatalf("owner = %d, want real uid 1000", d.Owner)
	}
	if d.FileMode != "0600" {
		t.Fatalf("file mode = %q, want 0600 with default umask", d.FileMode)
	}
	want := fmt.Sprintf("core.4242.%d", coredumpNow.Unix())
	if d.Path != want {
		t.Fatalf("path = %q, want %q", d.Path, want)
	}
	if d.Reason != impl.ReasonAllowed {
		t.Fatalf("reason = %q, want %q", d.Reason, impl.ReasonAllowed)
	}
}

func TestEvaluatePipeHandlerHasNoFilePath(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)
	proc := coredumpProc()
	proc.PipeHandler = "/usr/libexec/core-handler"

	d := a.Evaluate(proc)
	if !d.Dump || d.Mode != impl.ModePipe {
		t.Fatalf("pipe decision = %+v, want pipe dump", d)
	}
	if d.Path != "" {
		t.Fatalf("pipe path = %q, want empty", d.Path)
	}
	if d.FileMode != "" {
		t.Fatalf("pipe file mode = %q, want empty", d.FileMode)
	}
	if d.Reason != impl.ReasonPipeHandler {
		t.Fatalf("reason = %q, want %q", d.Reason, impl.ReasonPipeHandler)
	}
}

func TestEvaluateRespectsCoreLimit(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)
	proc := coredumpProc()
	proc.RLimitCore = 0

	d := a.Evaluate(proc)
	if d.Dump || d.Mode != impl.ModeNone {
		t.Fatalf("zero core limit decision = %+v, want no dump", d)
	}
	if d.Reason != impl.ReasonCoreLimit {
		t.Fatalf("reason = %q, want %q", d.Reason, impl.ReasonCoreLimit)
	}
}

func TestEvaluateAppliesUmask(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)

	if err := a.SetUmask(-1); !errors.Is(err, impl.ErrBadUmask) {
		t.Fatalf("negative umask error = %v, want ErrBadUmask", err)
	}
	if err := a.SetUmask(0o1000); !errors.Is(err, impl.ErrBadUmask) {
		t.Fatalf("oversized umask error = %v, want ErrBadUmask", err)
	}
	if err := a.SetUmask(0o027); err != nil {
		t.Fatalf("SetUmask failed: %v", err)
	}
	d := a.Evaluate(coredumpProc())
	if d.FileMode != "0640" {
		t.Fatalf("file mode = %q, want 0640 with umask 0027", d.FileMode)
	}
}

func TestExecRecomputesDumpable(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)
	if err := a.Track(coredumpProc()); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	updated, err := a.Exec(4242, impl.Credentials{UID: 1000, GID: 1000, EUID: 0, EGID: 0, Capabilities: 1 << 6})
	if err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if updated.Dumpable {
		t.Fatalf("dumpable after privileged image = %v, want false", updated.Dumpable)
	}
	if d := a.Evaluate(updated); d.Dump || d.Reason != impl.ReasonPrivileged {
		t.Fatalf("decision after exec = %+v, want privileged refusal", d)
	}
	if _, err := a.Exec(9999, impl.Credentials{UID: 1000, EUID: 1000}); !errors.Is(err, impl.ErrProcNotFound) {
		t.Fatalf("Exec unknown pid error = %v, want ErrProcNotFound", err)
	}
}

func TestSetPatternRejectsUnknownVerb(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())

	if err := a.SetPattern("core.%z"); !errors.Is(err, impl.ErrBadPattern) {
		t.Fatalf("unknown verb error = %v, want ErrBadPattern", err)
	}
	if err := a.SetPattern(""); !errors.Is(err, impl.ErrBadPattern) {
		t.Fatalf("empty pattern error = %v, want ErrBadPattern", err)
	}
	if err := a.SetPattern(strings.Repeat("a", 40)); !errors.Is(err, impl.ErrPatternTooLong) {
		t.Fatalf("long pattern error = %v, want ErrPatternTooLong", err)
	}
	if err := a.SetPattern("core.%u.%p.%t"); err != nil {
		t.Fatalf("valid pattern rejected: %v", err)
	}
}

func TestComposeNameExpandsTokens(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	if err := a.SetPattern("core.%u.%p.%t"); err != nil {
		t.Fatalf("SetPattern failed: %v", err)
	}

	name, err := a.ComposeName(coredumpProc(), coredumpNow)
	if err != nil {
		t.Fatalf("ComposeName failed: %v", err)
	}
	want := fmt.Sprintf("core.1000.4242.%d", coredumpNow.Unix())
	if name != want {
		t.Fatalf("composed name = %q, want %q", name, want)
	}
}

func TestComposeNameDeduplicatesExisting(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	if err := a.SetPattern("core.%p"); err != nil {
		t.Fatalf("SetPattern failed: %v", err)
	}

	first, err := a.ComposeName(coredumpProc(), coredumpNow)
	if err != nil {
		t.Fatalf("first ComposeName failed: %v", err)
	}
	second, err := a.ComposeName(coredumpProc(), coredumpNow)
	if err != nil {
		t.Fatalf("second ComposeName failed: %v", err)
	}
	if second == first {
		t.Fatalf("second name %q repeats the first", second)
	}
	if len(second) <= len(first) {
		t.Fatalf("second name %q does not carry a de-duplication suffix", second)
	}
	third, err := a.ComposeName(coredumpProc(), coredumpNow)
	if err != nil {
		t.Fatalf("third ComposeName failed: %v", err)
	}
	if third == first || third == second {
		t.Fatalf("third name %q is not unique", third)
	}
}

func TestReserveEnforcesSizeAndQuotaCaps(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(impl.Limits{MaxDumpSize: 100, MaxTenantBytes: 200, MaxRetained: 3, MaxPatternLen: 32})

	if _, err := a.Reserve("tenant-alpha", 0); !errors.Is(err, impl.ErrBadSize) {
		t.Fatalf("zero size error = %v, want ErrBadSize", err)
	}
	if _, err := a.Reserve("tenant-alpha", 101); !errors.Is(err, impl.ErrDumpTooLarge) {
		t.Fatalf("oversized dump error = %v, want ErrDumpTooLarge", err)
	}
	if _, err := a.Reserve("tenant-alpha", 150); err != nil {
		t.Fatalf("first Reserve failed: %v", err)
	}
	if _, err := a.Reserve("tenant-alpha", 100); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("over-quota Reserve error = %v, want ErrQuotaExceeded", err)
	}
	ticket, err := a.Reserve("tenant-beta", 60)
	if err != nil {
		t.Fatalf("other tenant Reserve failed: %v", err)
	}
	if ticket.ID == "" || ticket.Tenant != "tenant-beta" || ticket.Size != 60 {
		t.Fatalf("ticket = %+v, want a sized tenant-beta ticket", ticket)
	}
}

func TestReserveCommitRecordsUsage(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)

	ticket, err := a.Reserve("tenant-alpha", 4096)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.Commit(ticket, 4096); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	dumps := a.Dumps("tenant-alpha")
	if len(dumps) != 1 {
		t.Fatalf("dump count = %d, want 1", len(dumps))
	}
	if dumps[0].Size != 4096 || dumps[0].Written != 4096 || dumps[0].Tenant != "tenant-alpha" {
		t.Fatalf("dump record = %+v, want 4096 written bytes", dumps[0])
	}
	if other := a.Dumps("tenant-beta"); len(other) != 0 {
		t.Fatalf("other tenant dumps = %+v, want none", other)
	}
}

func TestCommitAndAbortRejectUnknownTickets(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)

	bogus := impl.Ticket{ID: "ticket-missing", Tenant: "tenant-alpha", Size: 16}
	if err := a.Commit(bogus, 16); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("Commit unknown ticket error = %v, want ErrTicketNotFound", err)
	}
	if err := a.Abort(bogus); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("Abort unknown ticket error = %v, want ErrTicketNotFound", err)
	}
	ticket, err := a.Reserve("tenant-alpha", 16)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.Commit(ticket, 16); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if err := a.Abort(ticket); !errors.Is(err, impl.ErrTicketState) {
		t.Fatalf("Abort committed ticket error = %v, want ErrTicketState", err)
	}
}

func TestSweepRemovesOldestBeyondRetention(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(impl.Limits{MaxDumpSize: 1 << 20, MaxTenantBytes: 1 << 20, MaxRetained: 2, MaxPatternLen: 32})
	a.SetNow(coredumpNow)

	for i, size := range []int64{10, 20, 30} {
		a.SetNow(coredumpNow.Add(time.Duration(i) * time.Hour))
		ticket, err := a.Reserve("tenant-alpha", size)
		if err != nil {
			t.Fatalf("Reserve %d failed: %v", i, err)
		}
		if err := a.Commit(ticket, size); err != nil {
			t.Fatalf("Commit %d failed: %v", i, err)
		}
	}

	removed := a.Sweep(coredumpNow.Add(4 * time.Hour))
	if removed != 1 {
		t.Fatalf("Sweep removed %d, want 1", removed)
	}
	dumps := a.Dumps("tenant-alpha")
	if len(dumps) != 2 {
		t.Fatalf("remaining dumps = %d, want 2", len(dumps))
	}
	if dumps[0].Size != 20 || dumps[1].Size != 30 {
		t.Fatalf("remaining sizes = %d,%d, want 20,30", dumps[0].Size, dumps[1].Size)
	}
}

func TestSnapshotRestoreKeepsDumpsAndRejectsCorrupt(t *testing.T) {
	a := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	a.SetNow(coredumpNow)
	if err := a.Track(coredumpProc()); err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	ticket, err := a.Reserve("tenant-alpha", 512)
	if err != nil {
		t.Fatalf("Reserve failed: %v", err)
	}
	if err := a.Commit(ticket, 512); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	b := impl.NewCoredumpPolicyArbiter(coredumpLimits())
	if err := b.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	dumps := b.Dumps("tenant-alpha")
	if len(dumps) != 1 || dumps[0].Written != 512 {
		t.Fatalf("restored dumps = %+v, want one 512-byte record", dumps)
	}

	if err := b.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if dumps := b.Dumps("tenant-alpha"); len(dumps) != 1 {
		t.Fatalf("corrupt Restore destroyed dump state: %+v", dumps)
	}
}
