package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-other-03"
)

func newResidencyRouter() *impl.DataResidencyRouter {
	return impl.NewDataResidencyRouter(impl.RouterConfig{
		MaxRegions:           4,
		MaxDatasetsPerTenant: 2,
		MaxExceptions:        2,
	})
}

func defineCoreRegions(t *testing.T, r *impl.DataResidencyRouter) {
	t.Helper()
	regions := []impl.Region{
		{ID: "eu", Adequate: true},
		{ID: "us", Adequate: true},
		{ID: "in", Adequate: false},
	}
	for _, region := range regions {
		if err := r.DefineRegion(region.ID, region); err != nil {
			t.Fatalf("DefineRegion(%s) failed: %v", region.ID, err)
		}
	}
}

func TestDefineRegionRejectsBlankAndDuplicate(t *testing.T) {
	r := newResidencyRouter()

	if err := r.DefineRegion(" ", impl.Region{ID: " "}); !errors.Is(err, impl.ErrBlankRegion) {
		t.Fatalf("blank region error = %v, want ErrBlankRegion", err)
	}
	if err := r.DefineRegion("eu", impl.Region{ID: "eu", Adequate: true}); err != nil {
		t.Fatalf("DefineRegion(eu) failed: %v", err)
	}
	if err := r.DefineRegion("eu", impl.Region{ID: "eu", Adequate: true}); !errors.Is(err, impl.ErrRegionExists) {
		t.Fatalf("duplicate region error = %v, want ErrRegionExists", err)
	}
}

func TestDefineRegionHonoursRegionCap(t *testing.T) {
	r := impl.NewDataResidencyRouter(impl.RouterConfig{MaxRegions: 2, MaxDatasetsPerTenant: 2, MaxExceptions: 2})

	if err := r.DefineRegion("a", impl.Region{ID: "a"}); err != nil {
		t.Fatalf("DefineRegion(a) failed: %v", err)
	}
	if err := r.DefineRegion("b", impl.Region{ID: "b"}); err != nil {
		t.Fatalf("DefineRegion(b) failed: %v", err)
	}
	if err := r.DefineRegion("c", impl.Region{ID: "c"}); !errors.Is(err, impl.ErrRegionLimit) {
		t.Fatalf("third region error = %v, want ErrRegionLimit", err)
	}
}

func TestPinRejectsUnknownRegionAndDuplicatePin(t *testing.T) {
	r := newResidencyRouter()

	if err := r.Pin("tenant-a", "eu"); !errors.Is(err, impl.ErrUnknownRegion) {
		t.Fatalf("pin unknown region error = %v, want ErrUnknownRegion", err)
	}
	defineCoreRegions(t, r)
	if err := r.Pin(" ", "eu"); !errors.Is(err, impl.ErrBlankTenant) {
		t.Fatalf("blank tenant error = %v, want ErrBlankTenant", err)
	}
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("first Pin failed: %v", err)
	}
	if err := r.Pin("tenant-a", "us"); !errors.Is(err, impl.ErrPinExists) {
		t.Fatalf("second Pin error = %v, want ErrPinExists", err)
	}
}

func TestUnpinRequiresReasonAndAllowsRepin(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)

	if err := r.Unpin("tenant-a", " "); !errors.Is(err, impl.ErrBlankReason) {
		t.Fatalf("blank unpin reason error = %v, want ErrBlankReason", err)
	}
	if err := r.Unpin("tenant-a", "rotate"); !errors.Is(err, impl.ErrNoPin) {
		t.Fatalf("unpin without pin error = %v, want ErrNoPin", err)
	}
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}
	if err := r.Unpin("tenant-a", "compliance rotation"); err != nil {
		t.Fatalf("Unpin failed: %v", err)
	}
	if err := r.Pin("tenant-a", "us"); err != nil {
		t.Fatalf("repin after unpin failed: %v", err)
	}
}

func TestResolveInheritsTenantPin(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}

	region, err := r.Resolve("tenant-a", "logs")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if region.ID != "eu" || !region.Adequate {
		t.Fatalf("resolved region = %+v, want adequate eu", region)
	}
}

func TestResolveWithoutPinFails(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)

	if _, err := r.Resolve("tenant-a", "logs"); !errors.Is(err, impl.ErrNoPin) {
		t.Fatalf("resolve without pin error = %v, want ErrNoPin", err)
	}
}

func TestAssignOverridesPinAndEnforcesDatasetCap(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}

	if err := r.Assign("tenant-a", "ds-0", "zz"); !errors.Is(err, impl.ErrUnknownRegion) {
		t.Fatalf("assign unknown region error = %v, want ErrUnknownRegion", err)
	}
	if err := r.Assign("tenant-a", "ds-1", "eu"); err != nil {
		t.Fatalf("Assign(ds-1) failed: %v", err)
	}
	region, err := r.Resolve("tenant-a", "ds-1")
	if err != nil {
		t.Fatalf("Resolve(ds-1) failed: %v", err)
	}
	if region.ID != "eu" {
		t.Fatalf("assigned region = %q, want eu", region.ID)
	}
	if err := r.Assign("tenant-a", "ds-1", "us"); !errors.Is(err, impl.ErrDatasetExists) {
		t.Fatalf("duplicate assign error = %v, want ErrDatasetExists", err)
	}
	if err := r.Assign("tenant-a", "ds-2", "eu"); err != nil {
		t.Fatalf("Assign(ds-2) failed: %v", err)
	}
	if err := r.Assign("tenant-a", "ds-3", "eu"); !errors.Is(err, impl.ErrDatasetLimit) {
		t.Fatalf("third dataset error = %v, want ErrDatasetLimit", err)
	}
}

func TestAllowTransferValidatesRegionsAndPurpose(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)

	if err := r.AllowTransfer("eu", "in", " "); !errors.Is(err, impl.ErrBlankPurpose) {
		t.Fatalf("blank purpose error = %v, want ErrBlankPurpose", err)
	}
	if err := r.AllowTransfer("zz", "in", "analytics"); !errors.Is(err, impl.ErrUnknownRegion) {
		t.Fatalf("unknown source region error = %v, want ErrUnknownRegion", err)
	}
	if err := r.AllowTransfer("eu", "zz", "analytics"); !errors.Is(err, impl.ErrUnknownRegion) {
		t.Fatalf("unknown target region error = %v, want ErrUnknownRegion", err)
	}
	if err := r.AllowTransfer("eu", "in", "analytics"); err != nil {
		t.Fatalf("AllowTransfer failed: %v", err)
	}
}

func TestAllowTransferHonoursExceptionCap(t *testing.T) {
	r := impl.NewDataResidencyRouter(impl.RouterConfig{MaxRegions: 4, MaxDatasetsPerTenant: 2, MaxExceptions: 1})
	defineCoreRegions(t, r)

	if err := r.AllowTransfer("eu", "in", "analytics"); err != nil {
		t.Fatalf("first exception failed: %v", err)
	}
	if err := r.AllowTransfer("eu", "in", "analytics"); err != nil {
		t.Fatalf("duplicate exception failed: %v", err)
	}
	if err := r.AllowTransfer("eu", "in", "backup"); !errors.Is(err, impl.ErrExceptionLimit) {
		t.Fatalf("second exception error = %v, want ErrExceptionLimit", err)
	}
}

func TestAuthorizeDeniesTransferWithoutBasis(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}
	if err := r.Assign("tenant-a", "ds-1", "eu"); err != nil {
		t.Fatalf("Assign failed: %v", err)
	}

	if _, err := r.Authorize("tenant-a", "ds-1", "in", "analytics"); !errors.Is(err, impl.ErrTransferDenied) {
		t.Fatalf("unauthorized transfer error = %v, want ErrTransferDenied", err)
	}
}

func TestAuthorizeAllowsAdequateDestination(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}
	if err := r.Assign("tenant-a", "ds-1", "eu"); err != nil {
		t.Fatalf("Assign failed: %v", err)
	}

	ticket, err := r.Authorize("tenant-a", "ds-1", "us", "migration")
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if ticket.ID == "" || ticket.From != "eu" || ticket.To != "us" || ticket.State != impl.TicketPending {
		t.Fatalf("ticket = %+v, want a pending eu to us ticket", ticket)
	}
	if got := r.Stats().Tickets; got != 1 {
		t.Fatalf("ticket count = %d, want 1", got)
	}
}

func TestAuthorizeIsIdempotentForSamePurpose(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}
	if err := r.Assign("tenant-a", "ds-1", "eu"); err != nil {
		t.Fatalf("Assign failed: %v", err)
	}
	first, err := r.Authorize("tenant-a", "ds-1", "us", "migration")
	if err != nil {
		t.Fatalf("first Authorize failed: %v", err)
	}
	second, err := r.Authorize("tenant-a", "ds-1", "us", "migration")
	if err != nil {
		t.Fatalf("second Authorize failed: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("second ticket = %q, want %q", second.ID, first.ID)
	}
	if got := r.Stats().Tickets; got != 1 {
		t.Fatalf("ticket count = %d, want 1", got)
	}
}

func TestMigrateRequiresAuthorizationThenMovesDataset(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}
	if err := r.Assign("tenant-a", "ds-1", "eu"); err != nil {
		t.Fatalf("Assign failed: %v", err)
	}

	if err := r.Migrate("tenant-a", "missing", "us"); !errors.Is(err, impl.ErrUnknownDataset) {
		t.Fatalf("migrate missing dataset error = %v, want ErrUnknownDataset", err)
	}
	if err := r.Migrate("tenant-a", "ds-1", "in"); !errors.Is(err, impl.ErrTransferDenied) {
		t.Fatalf("unauthorized migrate error = %v, want ErrTransferDenied", err)
	}
	if _, err := r.Authorize("tenant-a", "ds-1", "us", "migration"); err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if err := r.Migrate("tenant-a", "ds-1", "us"); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	region, err := r.Resolve("tenant-a", "ds-1")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if region.ID != "us" {
		t.Fatalf("region after migrate = %q, want us", region.ID)
	}
}

func TestConcurrentPinAllowsSingleWinner(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, existed, other := 0, 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := r.Pin("tenant-a", "eu")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrPinExists):
				existed++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if ok != 1 || existed != workers-1 || other != 0 {
		t.Fatalf("pin results ok=%d existed=%d other=%d, want 1/%d/0", ok, existed, other, workers-1)
	}
}

func TestSnapshotRestoreKeepsPinsTicketsAndRejectsCorrupt(t *testing.T) {
	r := newResidencyRouter()
	defineCoreRegions(t, r)
	if err := r.Pin("tenant-a", "eu"); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}
	if err := r.Assign("tenant-a", "ds-1", "us"); err != nil {
		t.Fatalf("Assign failed: %v", err)
	}
	if err := r.AllowTransfer("us", "eu", "analytics"); err != nil {
		t.Fatalf("AllowTransfer failed: %v", err)
	}
	ticket, err := r.Authorize("tenant-a", "ds-1", "eu", "analytics")
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}

	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	restored := newResidencyRouter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	region, err := restored.Resolve("tenant-a", "ds-1")
	if err != nil {
		t.Fatalf("restored Resolve failed: %v", err)
	}
	if region.ID != "us" {
		t.Fatalf("restored region = %q, want us", region.ID)
	}
	again, err := restored.Authorize("tenant-a", "ds-1", "eu", "analytics")
	if err != nil {
		t.Fatalf("restored Authorize failed: %v", err)
	}
	if again.ID != ticket.ID {
		t.Fatalf("restored ticket = %q, want %q", again.ID, ticket.ID)
	}
	if got := restored.Stats().Tickets; got != 1 {
		t.Fatalf("restored ticket count = %d, want 1", got)
	}

	if err := restored.Restore([]byte("{")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	after, err := restored.Resolve("tenant-a", "ds-1")
	if err != nil {
		t.Fatalf("Resolve after corrupt restore failed: %v", err)
	}
	if after.ID != "us" {
		t.Fatalf("corrupt restore changed region to %q, want us", after.ID)
	}
}
