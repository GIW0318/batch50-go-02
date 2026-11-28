package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch50-go-game-dev2-04"
)

var bankClock = time.Date(2026, 9, 1, 23, 0, 0, 0, time.UTC)

const bankGuild = "guild-ember"

func bankConfig() impl.BankConfig {
	return impl.BankConfig{
		TabCapacity:           10,
		MaxTabs:               4,
		MaxAuditEntries:       50,
		MaxPending:            3,
		MaxWithdrawPerRequest: 3,
		OfficerRank:           "officer",
	}
}

func newBank() *impl.GuildBankLedger {
	ledger := impl.NewGuildBankLedger(bankConfig())
	ledger.SetNow(bankClock)
	return ledger
}

func bankItem(id, rarity string, qty, tab int) impl.Item {
	return impl.Item{ID: id, Name: id, Rarity: rarity, Qty: qty, Tab: tab}
}

func grantRank(t *testing.T, ledger *impl.GuildBankLedger, rank string, tab, daily int) {
	t.Helper()
	if err := ledger.SetRankLimit(bankGuild, rank, tab, daily); err != nil {
		t.Fatalf("SetRankLimit %s tab %d: %v", rank, tab, err)
	}
}

func setupMember(t *testing.T, ledger *impl.GuildBankLedger, rank string, daily int) {
	t.Helper()
	grantRank(t, ledger, rank, 0, daily)
	if err := ledger.SetMemberRank(bankGuild, "member-1", rank); err != nil {
		t.Fatalf("SetMemberRank %s: %v", rank, err)
	}
}

func TestSetRankLimitValidatesMembersAndTab(t *testing.T) {
	ledger := newBank()

	if err := ledger.SetRankLimit("", "member", 0, 3); !errors.Is(err, impl.ErrInvalidGuild) {
		t.Fatalf("blank guild error = %v, want ErrInvalidGuild", err)
	}
	if err := ledger.SetRankLimit(bankGuild, "  ", 0, 3); !errors.Is(err, impl.ErrInvalidRank) {
		t.Fatalf("blank rank error = %v, want ErrInvalidRank", err)
	}
	if err := ledger.SetRankLimit(bankGuild, "member", -1, 3); !errors.Is(err, impl.ErrTabLimit) {
		t.Fatalf("negative tab error = %v, want ErrTabLimit", err)
	}
	if err := ledger.SetRankLimit(bankGuild, "member", 4, 3); !errors.Is(err, impl.ErrTabLimit) {
		t.Fatalf("tab beyond limit error = %v, want ErrTabLimit", err)
	}
	if err := ledger.SetRankLimit(bankGuild, "member", 0, 3); err != nil {
		t.Fatalf("valid SetRankLimit: %v", err)
	}
	tabs := ledger.Tabs(bankGuild)
	if len(tabs) != 1 || tabs[0].Index != 0 || tabs[0].Capacity != 10 {
		t.Fatalf("tabs after limit = %+v, want one tab with capacity 10", tabs)
	}
}

func TestSetMemberRankRequiresKnownRank(t *testing.T) {
	ledger := newBank()

	if err := ledger.SetMemberRank(bankGuild, "member-1", "ghost"); !errors.Is(err, impl.ErrInvalidRank) {
		t.Fatalf("unknown rank error = %v, want ErrInvalidRank", err)
	}
	if err := ledger.SetMemberRank(bankGuild, " ", "ghost"); !errors.Is(err, impl.ErrInvalidMember) {
		t.Fatalf("blank member error = %v, want ErrInvalidMember", err)
	}
	grantRank(t, ledger, "veteran", 0, 3)
	if err := ledger.SetMemberRank(bankGuild, "member-1", "veteran"); err != nil {
		t.Fatalf("SetMemberRank veteran: %v", err)
	}
	if err := ledger.SetMemberRank(bankGuild, "boss-1", "officer"); err != nil {
		t.Fatalf("SetMemberRank officer: %v", err)
	}
}

func TestDepositStoresItemAndAudits(t *testing.T) {
	ledger := newBank()

	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 2, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	tabs := ledger.Tabs(bankGuild)
	if len(tabs) != 1 || tabs[0].Used != 2 {
		t.Fatalf("tabs after deposit = %+v, want used 2", tabs)
	}
	if len(tabs[0].Items) != 1 || tabs[0].Items[0].ID != "iron-ore" || tabs[0].Items[0].Qty != 2 {
		t.Fatalf("tab items = %+v, want one iron-ore stack of 2", tabs[0].Items)
	}
	audit := ledger.Audit(bankGuild, 1)
	if len(audit) != 1 || audit[0].Action != impl.ActionDeposit || audit[0].Seq != 1 {
		t.Fatalf("audit = %+v, want deposit at seq 1", audit)
	}
}

func TestDepositHonoursTabCapacity(t *testing.T) {
	cfg := bankConfig()
	cfg.TabCapacity = 2
	ledger := impl.NewGuildBankLedger(cfg)
	ledger.SetNow(bankClock)

	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 2, 0)); err != nil {
		t.Fatalf("Deposit to capacity: %v", err)
	}
	err := ledger.Deposit(bankGuild, "member-1", bankItem("moon-shard", impl.RarityCommon, 1, 0))
	if !errors.Is(err, impl.ErrTabFull) {
		t.Fatalf("over capacity error = %v, want ErrTabFull", err)
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 2 {
		t.Fatalf("tab used after reject = %d, want 2", tabs[0].Used)
	}
}

func TestDepositRejectsInvalidItem(t *testing.T) {
	ledger := newBank()

	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 0, 0)); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidItem", err)
	}
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("", impl.RarityCommon, 1, 0)); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("blank item error = %v, want ErrInvalidItem", err)
	}
	if err := ledger.Deposit(bankGuild, " ", bankItem("iron-ore", impl.RarityCommon, 1, 0)); !errors.Is(err, impl.ErrInvalidMember) {
		t.Fatalf("blank member error = %v, want ErrInvalidMember", err)
	}
}

func TestWithdrawRejectsDeniedTab(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	grantRank(t, ledger, "officer", 1, 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 2, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	_, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 1, ItemID: "iron-ore", Qty: 1})
	if !errors.Is(err, impl.ErrTabDenied) {
		t.Fatalf("denied tab error = %v, want ErrTabDenied", err)
	}
	if quota := ledger.Quota(bankGuild, "member-1"); quota.Used != 0 {
		t.Fatalf("quota used after denied tab = %d, want 0", quota.Used)
	}
}

func TestWithdrawHonoursQtyLimit(t *testing.T) {
	cfg := bankConfig()
	cfg.MaxWithdrawPerRequest = 2
	ledger := impl.NewGuildBankLedger(cfg)
	ledger.SetNow(bankClock)
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 5, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 3}); !errors.Is(err, impl.ErrQtyLimit) {
		t.Fatalf("over quantity error = %v, want ErrQtyLimit", err)
	}
	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 0}); !errors.Is(err, impl.ErrQtyLimit) {
		t.Fatalf("zero quantity error = %v, want ErrQtyLimit", err)
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 5 {
		t.Fatalf("tab used after rejects = %d, want 5", tabs[0].Used)
	}
}

func TestWithdrawDecrementsQuotaAndItem(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 3, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	receipt, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 2})
	if err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	if !receipt.Approved {
		t.Fatalf("receipt = %+v, want approved", receipt)
	}
	if receipt.RequestID == "" || receipt.AuditSeq != 2 {
		t.Fatalf("receipt identifiers = %+v, want request id and audit seq 2", receipt)
	}
	if receipt.Qty != 2 || receipt.ItemID != "iron-ore" {
		t.Fatalf("receipt body = %+v, want two iron-ore", receipt)
	}
	quota := ledger.Quota(bankGuild, "member-1")
	if quota.Used != 2 || quota.Remaining != 1 || quota.Limit != 3 {
		t.Fatalf("quota = %+v, want used 2 of 3", quota)
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 1 {
		t.Fatalf("tab used after withdraw = %d, want 1", tabs[0].Used)
	}
}

func TestWithdrawQuotaExceededAcrossTabs(t *testing.T) {
	ledger := newBank()
	grantRank(t, ledger, "veteran", 0, 3)
	grantRank(t, ledger, "veteran", 1, 2)
	if err := ledger.SetMemberRank(bankGuild, "member-1", "veteran"); err != nil {
		t.Fatalf("SetMemberRank: %v", err)
	}
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 5, 0)); err != nil {
		t.Fatalf("Deposit tab 0: %v", err)
	}
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("moon-shard", impl.RarityCommon, 5, 1)); err != nil {
		t.Fatalf("Deposit tab 1: %v", err)
	}
	if quota := ledger.Quota(bankGuild, "member-1"); quota.Limit != 5 {
		t.Fatalf("quota limit = %d, want 5 from both tabs", quota.Limit)
	}

	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 3}); err != nil {
		t.Fatalf("first Withdraw: %v", err)
	}
	_, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 1, ItemID: "moon-shard", Qty: 3})
	if !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("over quota error = %v, want ErrQuotaExceeded", err)
	}
	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 1, ItemID: "moon-shard", Qty: 2}); err != nil {
		t.Fatalf("second Withdraw: %v", err)
	}
	quota := ledger.Quota(bankGuild, "member-1")
	if quota.Used != 5 || quota.Remaining != 0 {
		t.Fatalf("quota after two tabs = %+v, want used 5 and nothing left", quota)
	}
}

func TestWithdrawConcurrentSingleWinner(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 1, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed, unavailable, other := 0, 0, 0
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 1})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				allowed++
			case errors.Is(err, impl.ErrItemUnavailable):
				unavailable++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if allowed != 1 || unavailable != 1 || other != 0 {
		t.Fatalf("withdraw results allowed=%d unavailable=%d other=%d, want 1/1/0", allowed, unavailable, other)
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 0 {
		t.Fatalf("tab used after concurrent withdraw = %d, want 0", tabs[0].Used)
	}
}

func TestRareWithdrawRequiresApproval(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("dragon-eye", impl.RarityRare, 2, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	if err := ledger.SetMemberRank(bankGuild, "boss-1", "officer"); err != nil {
		t.Fatalf("SetMemberRank officer: %v", err)
	}

	receipt, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "dragon-eye", Qty: 1})
	if err != nil {
		t.Fatalf("Withdraw rare: %v", err)
	}
	if receipt.Approved {
		t.Fatalf("rare receipt = %+v, want pending approval", receipt)
	}
	if receipt.RequestID == "" {
		t.Fatal("rare withdraw returned empty request id")
	}
	if pending := ledger.Pending(bankGuild); len(pending) != 1 || pending[0].ID != receipt.RequestID {
		t.Fatalf("pending = %+v, want one matching request", pending)
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 2 {
		t.Fatalf("tab used before approval = %d, want 2", tabs[0].Used)
	}

	if err := ledger.Approve(bankGuild, "boss-1", receipt.RequestID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if pending := ledger.Pending(bankGuild); len(pending) != 0 {
		t.Fatalf("pending after approval = %+v, want empty", pending)
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 1 {
		t.Fatalf("tab used after approval = %d, want 1", tabs[0].Used)
	}
	audit := ledger.Audit(bankGuild, 1)
	if len(audit) != 1 || audit[0].Action != impl.ActionApprove {
		t.Fatalf("audit tail = %+v, want approve entry", audit)
	}
	if quota := ledger.Quota(bankGuild, "member-1"); quota.Used != 1 {
		t.Fatalf("quota used after approval = %d, want 1", quota.Used)
	}
}

func TestApproveRejectsNonOfficer(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("dragon-eye", impl.RarityRare, 2, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	receipt, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "dragon-eye", Qty: 1})
	if err != nil {
		t.Fatalf("Withdraw rare: %v", err)
	}

	if err := ledger.Approve(bankGuild, "member-1", receipt.RequestID); !errors.Is(err, impl.ErrNotOfficer) {
		t.Fatalf("non officer approve error = %v, want ErrNotOfficer", err)
	}
	if pending := ledger.Pending(bankGuild); len(pending) != 1 {
		t.Fatalf("pending after rejected approval = %d, want 1", len(pending))
	}
	if tabs := ledger.Tabs(bankGuild); tabs[0].Used != 2 {
		t.Fatalf("tab used after rejected approval = %d, want 2", tabs[0].Used)
	}
}

func TestQuotaResetsNextDay(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 3, 0)); err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 2}); err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	before := ledger.Quota(bankGuild, "member-1")
	if before.Day != "2026-09-01" || before.Used != 2 {
		t.Fatalf("same day quota = %+v, want used 2 on 2026-09-01", before)
	}

	ledger.SetNow(bankClock.Add(2 * time.Hour))
	after := ledger.Quota(bankGuild, "member-1")
	if after.Day != "2026-09-02" || after.Used != 0 || after.Remaining != 3 {
		t.Fatalf("next day quota = %+v, want fresh 3 of 3 on 2026-09-02", after)
	}
	wantReset := time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)
	if !after.ResetAt.Equal(wantReset) {
		t.Fatalf("reset deadline = %v, want %v", after.ResetAt, wantReset)
	}
}

func TestAuditReturnsTailOrdered(t *testing.T) {
	ledger := newBank()
	for i, id := range []string{"iron-ore", "moon-shard", "sun-crystal"} {
		if err := ledger.Deposit(bankGuild, "member-1", bankItem(id, impl.RarityCommon, i+1, 0)); err != nil {
			t.Fatalf("Deposit %s: %v", id, err)
		}
	}

	tail := ledger.Audit(bankGuild, 2)
	if len(tail) != 2 {
		t.Fatalf("audit tail length = %d, want 2", len(tail))
	}
	if tail[0].Seq != 2 || tail[1].Seq != 3 {
		t.Fatalf("audit tail seqs = %d,%d, want 2,3", tail[0].Seq, tail[1].Seq)
	}
	if tail[0].Action != impl.ActionDeposit || tail[1].Action != impl.ActionDeposit {
		t.Fatalf("audit tail actions = %q,%q, want deposits", tail[0].Action, tail[1].Action)
	}
	if all := ledger.Audit(bankGuild, 0); len(all) != 3 {
		t.Fatalf("full audit length = %d, want 3", len(all))
	}
}

func TestSnapshotRestoreAndCorrupt(t *testing.T) {
	ledger := newBank()
	setupMember(t, ledger, "member", 3)
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("iron-ore", impl.RarityCommon, 3, 0)); err != nil {
		t.Fatalf("Deposit common: %v", err)
	}
	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "iron-ore", Qty: 1}); err != nil {
		t.Fatalf("Withdraw common: %v", err)
	}
	if err := ledger.Deposit(bankGuild, "member-1", bankItem("dragon-eye", impl.RarityRare, 1, 0)); err != nil {
		t.Fatalf("Deposit rare: %v", err)
	}
	if _, err := ledger.Withdraw(bankGuild, "member-1", impl.Request{Tab: 0, ItemID: "dragon-eye", Qty: 1}); err != nil {
		t.Fatalf("Withdraw rare: %v", err)
	}

	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := newBank()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	if tabs := restored.Tabs(bankGuild); len(tabs) != 1 || tabs[0].Used != 3 {
		t.Fatalf("restored tabs = %+v, want one tab with used 3", tabs)
	}
	if pending := restored.Pending(bankGuild); len(pending) != 1 {
		t.Fatalf("restored pending = %d, want 1", len(pending))
	}
	if quota := restored.Quota(bankGuild, "member-1"); quota.Used != 1 {
		t.Fatalf("restored quota used = %d, want 1", quota.Used)
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if tabs := restored.Tabs(bankGuild); tabs[0].Used != 3 {
		t.Fatalf("tab used after corrupt restore = %d, want 3", tabs[0].Used)
	}
}
