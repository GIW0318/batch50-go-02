package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch50-go-infra-sre-02"
)

func newPlanner() *impl.OncallShiftPlanner {
	return impl.NewOncallShiftPlanner(impl.Limits{MaxMembers: 8, MaxShifts: 16, MaxPending: 4})
}

func shift(id string, start, end int64, weight int) impl.Shift {
	return impl.Shift{ID: id, Start: start, End: end, Weight: weight}
}

func seedMembers(t *testing.T, p *impl.OncallShiftPlanner, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := p.AddMember(impl.Member{ID: id, Name: id}); err != nil {
			t.Fatalf("AddMember(%s): %v", id, err)
		}
	}
}

func seedShifts(t *testing.T, p *impl.OncallShiftPlanner, shifts ...impl.Shift) {
	t.Helper()
	for _, s := range shifts {
		if err := p.AddShift(s); err != nil {
			t.Fatalf("AddShift(%s): %v", s.ID, err)
		}
	}
}

func assignAll(t *testing.T, p *impl.OncallShiftPlanner, from, to int64) []impl.Slot {
	t.Helper()
	slots, err := p.Assign(from, to)
	if err != nil {
		t.Fatalf("Assign(%d,%d): %v", from, to, err)
	}
	return slots
}

func twoShiftPlanner(t *testing.T) *impl.OncallShiftPlanner {
	t.Helper()
	p := newPlanner()
	if err := p.SetNow(1000); err != nil {
		t.Fatalf("SetNow: %v", err)
	}
	seedMembers(t, p, "alice", "bob")
	seedShifts(t, p, shift("s1", 0, 10, 1), shift("s2", 10, 20, 1))
	return p
}

func memberOf(slots []impl.Slot, shiftID string) string {
	for _, s := range slots {
		if s.ShiftID == shiftID {
			return s.Member
		}
	}
	return ""
}

func TestAddMemberRejectsBlankAndDuplicate(t *testing.T) {
	p := newPlanner()
	if err := p.AddMember(impl.Member{ID: "  ", Name: "nobody"}); !errors.Is(err, impl.ErrBlankMember) {
		t.Fatalf("blank id error = %v, want ErrBlankMember", err)
	}
	seedMembers(t, p, "alice")
	if err := p.AddMember(impl.Member{ID: "alice", Name: "Alice"}); !errors.Is(err, impl.ErrMemberExists) {
		t.Fatalf("duplicate error = %v, want ErrMemberExists", err)
	}
	if members := p.Members(); len(members) != 1 || members[0].Name != "alice" {
		t.Fatalf("members = %+v, want one unchanged entry", members)
	}
}

func TestAddMemberEnforcesLimit(t *testing.T) {
	p := impl.NewOncallShiftPlanner(impl.Limits{MaxMembers: 2, MaxShifts: 4, MaxPending: 2})
	seedMembers(t, p, "alice", "bob")
	if err := p.AddMember(impl.Member{ID: "carol", Name: "carol"}); !errors.Is(err, impl.ErrMemberLimit) {
		t.Fatalf("third member error = %v, want ErrMemberLimit", err)
	}
	if members := p.Members(); len(members) != 2 {
		t.Fatalf("members = %+v, want two entries", members)
	}
}

func TestAddShiftRejectsInvalidInterval(t *testing.T) {
	p := newPlanner()
	if err := p.AddShift(shift(" ", 0, 10, 1)); !errors.Is(err, impl.ErrBlankShift) {
		t.Fatalf("blank id error = %v, want ErrBlankShift", err)
	}
	if err := p.AddShift(shift("s1", 10, 10, 1)); !errors.Is(err, impl.ErrInvalidShift) {
		t.Fatalf("empty interval error = %v, want ErrInvalidShift", err)
	}
	if err := p.AddShift(shift("s2", 20, 10, 1)); !errors.Is(err, impl.ErrInvalidShift) {
		t.Fatalf("reversed interval error = %v, want ErrInvalidShift", err)
	}
	if err := p.AddShift(shift("s3", -10, 10, 1)); !errors.Is(err, impl.ErrInvalidShift) {
		t.Fatalf("negative start error = %v, want ErrInvalidShift", err)
	}
}

func TestAddShiftRejectsDuplicateAndLimit(t *testing.T) {
	p := impl.NewOncallShiftPlanner(impl.Limits{MaxMembers: 4, MaxShifts: 1, MaxPending: 2})
	seedShifts(t, p, shift("s1", 0, 10, 1))
	if err := p.AddShift(shift("s1", 10, 20, 1)); !errors.Is(err, impl.ErrShiftExists) {
		t.Fatalf("duplicate error = %v, want ErrShiftExists", err)
	}
	if err := p.AddShift(shift("s2", 20, 30, 1)); !errors.Is(err, impl.ErrShiftLimit) {
		t.Fatalf("limit error = %v, want ErrShiftLimit", err)
	}
}

func TestAssignFillsEveryShift(t *testing.T) {
	p := newPlanner()
	seedMembers(t, p, "alice", "bob", "carol")
	seedShifts(t, p, shift("s1", 0, 10, 1), shift("s2", 10, 20, 1), shift("s3", 20, 30, 1))
	slots := assignAll(t, p, 0, 30)
	if len(slots) != 3 {
		t.Fatalf("got %d slots, want 3", len(slots))
	}
	for i, s := range slots {
		if s.ShiftID != fmt.Sprintf("s%d", i+1) {
			t.Fatalf("slot %d = %+v, want shifts ordered by start", i, s)
		}
		if s.Member == "" {
			t.Fatalf("slot %+v has no member", s)
		}
	}
	load, err := p.Load(0, 30)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	total := 0
	for _, n := range load {
		total += n
	}
	if total != 3 {
		t.Fatalf("load = %v, want three weighted units", load)
	}
}

func TestAssignBalancesWeightedLoad(t *testing.T) {
	p := newPlanner()
	seedMembers(t, p, "alice", "bob")
	seedShifts(t, p,
		shift("s1", 0, 10, 1),
		shift("s2", 10, 20, 1),
		shift("s3", 20, 30, 3),
		shift("s4", 30, 40, 3),
	)
	assignAll(t, p, 0, 40)
	load, err := p.Load(0, 40)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if load["alice"] != 4 || load["bob"] != 4 {
		t.Fatalf("load = %v, want alice 4 and bob 4", load)
	}
}

func TestAssignKeepsAdjacentShiftsApart(t *testing.T) {
	p := newPlanner()
	seedMembers(t, p, "alice", "bob")
	seedShifts(t, p, shift("s1", 0, 10, 1), shift("s2", 10, 20, 1))
	slots := assignAll(t, p, 0, 20)
	first := memberOf(slots, "s1")
	second := memberOf(slots, "s2")
	if first == "" || second == "" {
		t.Fatalf("slots = %+v, want both filled", slots)
	}
	if first == second {
		t.Fatalf("adjacent shifts both assigned to %q", first)
	}
}

func TestAssignRejectsInvalidRange(t *testing.T) {
	p := twoShiftPlanner(t)
	if _, err := p.Assign(20, 20); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("empty range error = %v, want ErrInvalidRange", err)
	}
	if _, err := p.Assign(20, 10); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("reversed range error = %v, want ErrInvalidRange", err)
	}
}

func TestAssignLeavesExistingSlotsUntouched(t *testing.T) {
	p := twoShiftPlanner(t)
	first := assignAll(t, p, 0, 20)
	second := assignAll(t, p, 0, 20)
	if len(first) != len(second) {
		t.Fatalf("first run %d slots, second run %d slots", len(first), len(second))
	}
	for _, s := range first {
		if got := memberOf(second, s.ShiftID); got != s.Member {
			t.Fatalf("shift %s reassigned from %q to %q", s.ShiftID, s.Member, got)
		}
	}
}

func TestSetFairnessRejectsInvalidSettings(t *testing.T) {
	p := newPlanner()
	if err := p.SetFairness(impl.Fairness{MaxConsecutive: 0, HolidayFactor: 1}); !errors.Is(err, impl.ErrInvalidFairness) {
		t.Fatalf("zero consecutive error = %v, want ErrInvalidFairness", err)
	}
	if err := p.SetFairness(impl.Fairness{MaxConsecutive: 1, HolidayFactor: 0}); !errors.Is(err, impl.ErrInvalidFairness) {
		t.Fatalf("zero holiday factor error = %v, want ErrInvalidFairness", err)
	}
	if err := p.SetFairness(impl.Fairness{MaxConsecutive: 1, HolidayFactor: 2}); err != nil {
		t.Fatalf("valid fairness rejected: %v", err)
	}
}

func TestSwapCreatesPendingRequest(t *testing.T) {
	p := twoShiftPlanner(t)
	slots := assignAll(t, p, 0, 20)
	preview, err := p.Swap(impl.SlotRef{ShiftID: "s1", Index: 0}, impl.SlotRef{ShiftID: "s2", Index: 0})
	if err != nil {
		t.Fatalf("Swap: %v", err)
	}
	if len(preview) != 2 {
		t.Fatalf("preview = %+v, want two slots", preview)
	}
	if preview[0].ShiftID != "s1" || preview[1].ShiftID != "s2" {
		t.Fatalf("preview = %+v, want slots in argument order", preview)
	}
	if preview[0].Member != slots[1].Member || preview[1].Member != slots[0].Member {
		t.Fatalf("preview = %+v, want members exchanged", preview)
	}
	pending := p.PendingSwaps()
	if len(pending) != 1 || pending[0].ID == "" {
		t.Fatalf("pending = %+v, want one identified request", pending)
	}
	current := assignAll(t, p, 0, 20)
	if memberOf(current, "s1") != slots[0].Member {
		t.Fatalf("slot changed before approval: %+v", current)
	}
}

func TestApproveAppliesSwap(t *testing.T) {
	p := twoShiftPlanner(t)
	slots := assignAll(t, p, 0, 20)
	if _, err := p.Swap(impl.SlotRef{ShiftID: "s1", Index: 0}, impl.SlotRef{ShiftID: "s2", Index: 0}); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	pending := p.PendingSwaps()
	if len(pending) != 1 {
		t.Fatalf("pending = %+v, want one request", pending)
	}
	if err := p.Approve(pending[0].ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	after := assignAll(t, p, 0, 20)
	if memberOf(after, "s1") != slots[1].Member || memberOf(after, "s2") != slots[0].Member {
		t.Fatalf("slots after approval = %+v, want members exchanged", after)
	}
	if len(p.PendingSwaps()) != 0 {
		t.Fatalf("pending not cleared after approval")
	}
	if err := p.Approve("swap-missing"); !errors.Is(err, impl.ErrSwapNotFound) {
		t.Fatalf("unknown approval error = %v, want ErrSwapNotFound", err)
	}
}

func TestCancelDropsPendingWithoutTouchingSlots(t *testing.T) {
	p := twoShiftPlanner(t)
	slots := assignAll(t, p, 0, 20)
	if _, err := p.Swap(impl.SlotRef{ShiftID: "s1", Index: 0}, impl.SlotRef{ShiftID: "s2", Index: 0}); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	id := p.PendingSwaps()[0].ID
	if err := p.Cancel(id); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if len(p.PendingSwaps()) != 0 {
		t.Fatalf("pending not cleared after cancel")
	}
	after := assignAll(t, p, 0, 20)
	if memberOf(after, "s1") != slots[0].Member || memberOf(after, "s2") != slots[1].Member {
		t.Fatalf("slots changed by cancel: %+v", after)
	}
	if err := p.Approve(id); !errors.Is(err, impl.ErrSwapNotFound) {
		t.Fatalf("approve after cancel error = %v, want ErrSwapNotFound", err)
	}
}

func TestHandoffBindsSlotAndReceiver(t *testing.T) {
	p := twoShiftPlanner(t)
	slots := assignAll(t, p, 0, 20)
	if err := p.Handoff(impl.SlotRef{ShiftID: "s1", Index: 0}, "   "); !errors.Is(err, impl.ErrBlankNote) {
		t.Fatalf("blank note error = %v, want ErrBlankNote", err)
	}
	if err := p.Handoff(impl.SlotRef{ShiftID: "ghost", Index: 0}, "pager pass"); !errors.Is(err, impl.ErrSlotNotFound) {
		t.Fatalf("unknown slot error = %v, want ErrSlotNotFound", err)
	}
	if err := p.Handoff(impl.SlotRef{ShiftID: "s1", Index: 0}, "pager pass"); err != nil {
		t.Fatalf("Handoff: %v", err)
	}
	records := p.Handoffs()
	if len(records) != 1 {
		t.Fatalf("handoffs = %+v, want one record", records)
	}
	got := records[0]
	if got.ShiftID != "s1" || got.Index != 0 {
		t.Fatalf("handoff = %+v, want s1 slot 0", got)
	}
	if got.Member != slots[0].Member || got.Note != "pager pass" || got.At != 1000 {
		t.Fatalf("handoff = %+v, want receiver %q at 1000", got, slots[0].Member)
	}
}

func TestSnapshotRestoreKeepsAssignmentsAndPending(t *testing.T) {
	p := twoShiftPlanner(t)
	slots := assignAll(t, p, 0, 20)
	if err := p.Handoff(impl.SlotRef{ShiftID: "s2", Index: 0}, "shift note"); err != nil {
		t.Fatalf("Handoff: %v", err)
	}
	if _, err := p.Swap(impl.SlotRef{ShiftID: "s1", Index: 0}, impl.SlotRef{ShiftID: "s2", Index: 0}); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	if err := p.SetFairness(impl.Fairness{MaxConsecutive: 1, HolidayFactor: 2}); err != nil {
		t.Fatalf("SetFairness: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	other := newPlanner()
	if err := other.SetNow(1000); err != nil {
		t.Fatalf("SetNow: %v", err)
	}
	if err := other.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(other.Members()) != 2 {
		t.Fatalf("members after restore = %+v", other.Members())
	}
	load, err := other.Load(0, 20)
	if err != nil {
		t.Fatalf("Load after restore: %v", err)
	}
	if load["alice"]+load["bob"] != 2 {
		t.Fatalf("load after restore = %v, want two units", load)
	}
	if len(other.PendingSwaps()) != 1 {
		t.Fatalf("pending after restore = %+v, want one request", other.PendingSwaps())
	}
	if len(other.Handoffs()) != 1 || other.Handoffs()[0].Member != memberOf(slots, "s2") {
		t.Fatalf("handoffs after restore = %+v", other.Handoffs())
	}
	if err := other.Restore([]byte("not a planner")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	if len(other.PendingSwaps()) != 1 {
		t.Fatalf("corrupt restore dropped pending swaps")
	}
}
