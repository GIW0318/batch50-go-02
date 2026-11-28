package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrBlankTenant    = errors.New("tenant is required")
	ErrBlankRegion    = errors.New("region id is required")
	ErrRegionExists   = errors.New("region already defined")
	ErrRegionLimit    = errors.New("region limit reached")
	ErrUnknownRegion  = errors.New("unknown region")
	ErrPinExists      = errors.New("tenant already pinned to a region")
	ErrNoPin          = errors.New("tenant has no pinned region")
	ErrBlankReason    = errors.New("reason is required")
	ErrRetiring       = errors.New("region is retiring")
	ErrDatasetExists  = errors.New("dataset already assigned")
	ErrDatasetLimit   = errors.New("tenant dataset limit reached")
	ErrUnknownDataset = errors.New("unknown dataset")
	ErrBlankPurpose   = errors.New("transfer purpose is required")
	ErrExceptionLimit = errors.New("transfer exception limit reached")
	ErrTransferDenied = errors.New("transfer is not authorized")
	ErrBadSnapshot    = errors.New("invalid router snapshot")
)

const TicketPending = "pending"

type Region struct {
	ID       string `json:"id"`
	Adequate bool   `json:"adequate"`
}

type Ticket struct {
	ID      string `json:"id"`
	Tenant  string `json:"tenant"`
	Dataset string `json:"dataset"`
	From    string `json:"from"`
	To      string `json:"to"`
	Purpose string `json:"purpose"`
	State   string `json:"state"`
}

type RouterConfig struct {
	MaxRegions           int
	MaxDatasetsPerTenant int
	MaxExceptions        int
}

type RouterStats struct {
	Regions       int `json:"regions"`
	PinnedTenants int `json:"pinned_tenants"`
	Datasets      int `json:"datasets"`
	Tickets       int `json:"tickets"`
	Exceptions    int `json:"exceptions"`
	Migrated      int `json:"migrated"`
	Blocked       int `json:"blocked"`
}

type DataResidencyRouter struct {
	cfg RouterConfig
}

func NewDataResidencyRouter(cfg RouterConfig) *DataResidencyRouter {
	return &DataResidencyRouter{cfg: cfg}
}

func (r *DataResidencyRouter) DefineRegion(id string, region Region) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Pin(tenant, region string) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Unpin(tenant, reason string) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Assign(tenant, dataset, region string) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Resolve(tenant, dataset string) (Region, error) {
	return Region{}, errNotImplemented
}

func (r *DataResidencyRouter) AllowTransfer(from, to, purpose string) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Authorize(tenant, dataset, to, purpose string) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

func (r *DataResidencyRouter) Migrate(tenant, dataset, to string) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Retire(region string) error {
	return errNotImplemented
}

func (r *DataResidencyRouter) Stats() RouterStats {
	return RouterStats{}
}

func (r *DataResidencyRouter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *DataResidencyRouter) Restore(data []byte) error {
	return errNotImplemented
}
