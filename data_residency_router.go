package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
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

const (
	TicketPending = "pending"

	ticketMigrated  = "migrated"
	snapshotVersion = 1
)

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

type transferKey struct {
	from    string
	to      string
	purpose string
}

type ticketKey struct {
	tenant  string
	dataset string
	to      string
	purpose string
}

type DataResidencyRouter struct {
	mu sync.RWMutex

	cfg         RouterConfig
	regions     map[string]Region
	retiring    map[string]bool
	pins        map[string]string
	datasets    map[string]map[string]string
	exceptions  map[transferKey]struct{}
	tickets     map[ticketKey]Ticket
	ticketOrder []ticketKey

	nextTicketID uint64
	migrated     int
	blocked      int
}

func NewDataResidencyRouter(cfg RouterConfig) *DataResidencyRouter {
	return &DataResidencyRouter{
		cfg:        cfg,
		regions:    make(map[string]Region),
		retiring:   make(map[string]bool),
		pins:       make(map[string]string),
		datasets:   make(map[string]map[string]string),
		exceptions: make(map[transferKey]struct{}),
		tickets:    make(map[ticketKey]Ticket),
	}
}

func (r *DataResidencyRouter) DefineRegion(id string, region Region) error {
	if strings.TrimSpace(id) == "" {
		return ErrBlankRegion
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.regions[id]; ok {
		return ErrRegionExists
	}
	if len(r.regions) >= r.cfg.MaxRegions {
		return ErrRegionLimit
	}

	region.ID = id
	r.regions[id] = region
	return nil
}

func (r *DataResidencyRouter) Pin(tenant, region string) error {
	if strings.TrimSpace(tenant) == "" {
		return ErrBlankTenant
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.regions[region]; !ok {
		return ErrUnknownRegion
	}
	if _, ok := r.pins[tenant]; ok {
		return ErrPinExists
	}
	if r.retiring[region] {
		return ErrRetiring
	}

	r.pins[tenant] = region
	return nil
}

func (r *DataResidencyRouter) Unpin(tenant, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return ErrBlankReason
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.pins[tenant]; !ok {
		return ErrNoPin
	}
	delete(r.pins, tenant)
	return nil
}

func (r *DataResidencyRouter) Assign(tenant, dataset, region string) error {
	if strings.TrimSpace(tenant) == "" {
		return ErrBlankTenant
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.regions[region]; !ok {
		return ErrUnknownRegion
	}

	tenantDatasets := r.datasets[tenant]
	if _, ok := tenantDatasets[dataset]; ok {
		return ErrDatasetExists
	}
	if len(tenantDatasets) >= r.cfg.MaxDatasetsPerTenant {
		return ErrDatasetLimit
	}
	if tenantDatasets == nil {
		tenantDatasets = make(map[string]string)
		r.datasets[tenant] = tenantDatasets
	}

	tenantDatasets[dataset] = region
	return nil
}

func (r *DataResidencyRouter) Resolve(tenant, dataset string) (Region, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if tenantDatasets, ok := r.datasets[tenant]; ok {
		if regionID, ok := tenantDatasets[dataset]; ok {
			region, ok := r.regions[regionID]
			if !ok {
				return Region{}, ErrUnknownRegion
			}
			return region, nil
		}
	}

	regionID, ok := r.pins[tenant]
	if !ok {
		return Region{}, ErrNoPin
	}
	region, ok := r.regions[regionID]
	if !ok {
		return Region{}, ErrUnknownRegion
	}
	return region, nil
}

func (r *DataResidencyRouter) AllowTransfer(from, to, purpose string) error {
	if strings.TrimSpace(purpose) == "" {
		return ErrBlankPurpose
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.regions[from]; !ok {
		return ErrUnknownRegion
	}
	if _, ok := r.regions[to]; !ok {
		return ErrUnknownRegion
	}

	key := transferKey{from: from, to: to, purpose: purpose}
	if _, ok := r.exceptions[key]; ok {
		return nil
	}
	if len(r.exceptions) >= r.cfg.MaxExceptions {
		return ErrExceptionLimit
	}

	r.exceptions[key] = struct{}{}
	return nil
}

func (r *DataResidencyRouter) Authorize(tenant, dataset, to, purpose string) (Ticket, error) {
	if strings.TrimSpace(tenant) == "" {
		return Ticket{}, ErrBlankTenant
	}
	if strings.TrimSpace(purpose) == "" {
		return Ticket{}, ErrBlankPurpose
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	target, ok := r.regions[to]
	if !ok {
		return Ticket{}, ErrUnknownRegion
	}

	key := ticketKey{tenant: tenant, dataset: dataset, to: to, purpose: purpose}
	if ticket, ok := r.tickets[key]; ok {
		return ticket, nil
	}

	from, ok := r.resolveLocked(tenant, dataset)
	if !ok {
		return Ticket{}, ErrNoPin
	}

	_, hasException := r.exceptions[transferKey{from: from.ID, to: to, purpose: purpose}]
	if !target.Adequate && !hasException {
		return Ticket{}, ErrTransferDenied
	}

	r.nextTicketID++
	ticket := Ticket{
		ID:      fmt.Sprintf("ticket-%d", r.nextTicketID),
		Tenant:  tenant,
		Dataset: dataset,
		From:    from.ID,
		To:      to,
		Purpose: purpose,
		State:   TicketPending,
	}
	r.tickets[key] = ticket
	r.ticketOrder = append(r.ticketOrder, key)
	return ticket, nil
}

func (r *DataResidencyRouter) Migrate(tenant, dataset, to string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	from, ok := r.datasetRegionLocked(tenant, dataset)
	if !ok {
		return ErrUnknownDataset
	}
	if _, ok := r.regions[to]; !ok {
		return ErrUnknownRegion
	}

	key, ok := r.pendingTicketLocked(tenant, dataset, from, to)
	if !ok {
		return ErrTransferDenied
	}

	r.datasets[tenant][dataset] = to
	ticket := r.tickets[key]
	ticket.State = ticketMigrated
	r.tickets[key] = ticket
	r.migrated++
	return nil
}

func (r *DataResidencyRouter) Retire(region string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.regions[region]; !ok {
		return ErrUnknownRegion
	}
	if r.retiring[region] {
		return nil
	}
	r.retiring[region] = true

	type datasetRef struct {
		tenant  string
		dataset string
	}
	var inRegion []datasetRef
	for tenant, tenantDatasets := range r.datasets {
		for dataset, assignedRegion := range tenantDatasets {
			if assignedRegion == region {
				inRegion = append(inRegion, datasetRef{tenant: tenant, dataset: dataset})
			}
		}
	}
	sort.Slice(inRegion, func(i, j int) bool {
		if inRegion[i].tenant != inRegion[j].tenant {
			return inRegion[i].tenant < inRegion[j].tenant
		}
		return inRegion[i].dataset < inRegion[j].dataset
	})

	for _, ref := range inRegion {
		key, ok := r.firstPendingTicketForDatasetLocked(ref.tenant, ref.dataset, region)
		if !ok {
			r.blocked++
			continue
		}

		ticket := r.tickets[key]
		if ticket.To == region {
			r.blocked++
			continue
		}
		if _, ok := r.regions[ticket.To]; !ok {
			r.blocked++
			continue
		}
		if r.retiring[ticket.To] {
			r.blocked++
			continue
		}

		r.datasets[ref.tenant][ref.dataset] = ticket.To
		ticket.State = ticketMigrated
		r.tickets[key] = ticket
		r.migrated++
	}
	return nil
}

func (r *DataResidencyRouter) Stats() RouterStats {
	r.mu.RLock()
	defer r.mu.RUnlock()

	datasets := 0
	for _, tenantDatasets := range r.datasets {
		datasets += len(tenantDatasets)
	}
	return RouterStats{
		Regions:       len(r.regions),
		PinnedTenants: len(r.pins),
		Datasets:      datasets,
		Tickets:       len(r.tickets),
		Exceptions:    len(r.exceptions),
		Migrated:      r.migrated,
		Blocked:       r.blocked,
	}
}

type snapshotException struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Purpose string `json:"purpose"`
}

type routerSnapshot struct {
	Version      int                          `json:"version"`
	Regions      map[string]Region            `json:"regions"`
	Pins         map[string]string            `json:"pins"`
	Datasets     map[string]map[string]string `json:"datasets"`
	Exceptions   []snapshotException          `json:"exceptions"`
	Tickets      []Ticket                     `json:"tickets"`
	Retiring     []string                     `json:"retiring"`
	NextTicketID uint64                       `json:"next_ticket_id"`
	Migrated     int                          `json:"migrated"`
	Blocked      int                          `json:"blocked"`
}

func (r *DataResidencyRouter) Snapshot() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := routerSnapshot{
		Version:      snapshotVersion,
		Regions:      make(map[string]Region, len(r.regions)),
		Pins:         make(map[string]string, len(r.pins)),
		Datasets:     make(map[string]map[string]string, len(r.datasets)),
		Tickets:      make([]Ticket, 0, len(r.ticketOrder)),
		Retiring:     make([]string, 0, len(r.retiring)),
		NextTicketID: r.nextTicketID,
		Migrated:     r.migrated,
		Blocked:      r.blocked,
	}

	for id, region := range r.regions {
		snapshot.Regions[id] = region
	}
	for tenant, region := range r.pins {
		snapshot.Pins[tenant] = region
	}
	for tenant, tenantDatasets := range r.datasets {
		copied := make(map[string]string, len(tenantDatasets))
		for dataset, region := range tenantDatasets {
			copied[dataset] = region
		}
		snapshot.Datasets[tenant] = copied
	}

	exceptionKeys := make([]transferKey, 0, len(r.exceptions))
	for key := range r.exceptions {
		exceptionKeys = append(exceptionKeys, key)
	}
	sort.Slice(exceptionKeys, func(i, j int) bool {
		if exceptionKeys[i].from != exceptionKeys[j].from {
			return exceptionKeys[i].from < exceptionKeys[j].from
		}
		if exceptionKeys[i].to != exceptionKeys[j].to {
			return exceptionKeys[i].to < exceptionKeys[j].to
		}
		return exceptionKeys[i].purpose < exceptionKeys[j].purpose
	})
	for _, key := range exceptionKeys {
		snapshot.Exceptions = append(snapshot.Exceptions, snapshotException{
			From:    key.from,
			To:      key.to,
			Purpose: key.purpose,
		})
	}

	for _, key := range r.ticketOrder {
		snapshot.Tickets = append(snapshot.Tickets, r.tickets[key])
	}
	for id := range r.retiring {
		snapshot.Retiring = append(snapshot.Retiring, id)
	}
	sort.Strings(snapshot.Retiring)

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (r *DataResidencyRouter) Restore(data []byte) error {
	var snapshot *routerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot == nil || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	regions := make(map[string]Region, len(snapshot.Regions))
	for id, region := range snapshot.Regions {
		if strings.TrimSpace(id) == "" {
			return ErrBadSnapshot
		}
		region.ID = id
		regions[id] = region
	}
	if len(regions) > r.cfg.MaxRegions {
		return ErrBadSnapshot
	}

	pins := make(map[string]string, len(snapshot.Pins))
	for tenant, regionID := range snapshot.Pins {
		if strings.TrimSpace(tenant) == "" {
			return ErrBadSnapshot
		}
		if _, ok := regions[regionID]; !ok {
			return ErrBadSnapshot
		}
		pins[tenant] = regionID
	}

	datasets := make(map[string]map[string]string, len(snapshot.Datasets))
	for tenant, tenantDatasets := range snapshot.Datasets {
		if strings.TrimSpace(tenant) == "" || len(tenantDatasets) > r.cfg.MaxDatasetsPerTenant {
			return ErrBadSnapshot
		}
		copied := make(map[string]string, len(tenantDatasets))
		for dataset, regionID := range tenantDatasets {
			if _, ok := regions[regionID]; !ok {
				return ErrBadSnapshot
			}
			copied[dataset] = regionID
		}
		datasets[tenant] = copied
	}

	if len(snapshot.Exceptions) > r.cfg.MaxExceptions {
		return ErrBadSnapshot
	}
	exceptions := make(map[transferKey]struct{}, len(snapshot.Exceptions))
	for _, exception := range snapshot.Exceptions {
		if strings.TrimSpace(exception.Purpose) == "" {
			return ErrBadSnapshot
		}
		if _, ok := regions[exception.From]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := regions[exception.To]; !ok {
			return ErrBadSnapshot
		}
		key := transferKey{from: exception.From, to: exception.To, purpose: exception.Purpose}
		if _, ok := exceptions[key]; ok {
			return ErrBadSnapshot
		}
		exceptions[key] = struct{}{}
	}

	retiring := make(map[string]bool, len(snapshot.Retiring))
	for _, regionID := range snapshot.Retiring {
		if _, ok := regions[regionID]; !ok {
			return ErrBadSnapshot
		}
		retiring[regionID] = true
	}

	tickets := make(map[ticketKey]Ticket, len(snapshot.Tickets))
	ticketOrder := make([]ticketKey, 0, len(snapshot.Tickets))
	ticketIDs := make(map[string]struct{}, len(snapshot.Tickets))
	maxTicketID := uint64(0)
	for _, ticket := range snapshot.Tickets {
		if strings.TrimSpace(ticket.ID) == "" || strings.TrimSpace(ticket.Tenant) == "" ||
			strings.TrimSpace(ticket.Purpose) == "" || ticket.State == "" {
			return ErrBadSnapshot
		}
		if ticket.State != TicketPending && ticket.State != ticketMigrated {
			return ErrBadSnapshot
		}
		if _, ok := regions[ticket.From]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := regions[ticket.To]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := ticketIDs[ticket.ID]; ok {
			return ErrBadSnapshot
		}
		ticketIDs[ticket.ID] = struct{}{}
		if strings.HasPrefix(ticket.ID, "ticket-") {
			if number, err := strconv.ParseUint(strings.TrimPrefix(ticket.ID, "ticket-"), 10, 64); err == nil && number > maxTicketID {
				maxTicketID = number
			}
		}

		key := ticketKey{tenant: ticket.Tenant, dataset: ticket.Dataset, to: ticket.To, purpose: ticket.Purpose}
		if _, ok := tickets[key]; ok {
			return ErrBadSnapshot
		}
		tickets[key] = ticket
		ticketOrder = append(ticketOrder, key)
	}
	if snapshot.NextTicketID > maxTicketID {
		maxTicketID = snapshot.NextTicketID
	}
	if snapshot.Migrated < 0 || snapshot.Blocked < 0 {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.regions = regions
	r.retiring = retiring
	r.pins = pins
	r.datasets = datasets
	r.exceptions = exceptions
	r.tickets = tickets
	r.ticketOrder = ticketOrder
	r.nextTicketID = maxTicketID
	r.migrated = snapshot.Migrated
	r.blocked = snapshot.Blocked
	return nil
}

func (r *DataResidencyRouter) resolveLocked(tenant, dataset string) (Region, bool) {
	if tenantDatasets, ok := r.datasets[tenant]; ok {
		if regionID, ok := tenantDatasets[dataset]; ok {
			region, ok := r.regions[regionID]
			return region, ok
		}
	}
	regionID, ok := r.pins[tenant]
	if !ok {
		return Region{}, false
	}
	region, ok := r.regions[regionID]
	return region, ok
}

func (r *DataResidencyRouter) datasetRegionLocked(tenant, dataset string) (string, bool) {
	tenantDatasets, ok := r.datasets[tenant]
	if !ok {
		return "", false
	}
	region, ok := tenantDatasets[dataset]
	return region, ok
}

func (r *DataResidencyRouter) pendingTicketLocked(tenant, dataset, from, to string) (ticketKey, bool) {
	for _, key := range r.ticketOrder {
		ticket := r.tickets[key]
		if ticket.State == TicketPending && ticket.Tenant == tenant && ticket.Dataset == dataset &&
			ticket.From == from && ticket.To == to {
			return key, true
		}
	}
	return ticketKey{}, false
}

func (r *DataResidencyRouter) firstPendingTicketForDatasetLocked(tenant, dataset, from string) (ticketKey, bool) {
	for _, key := range r.ticketOrder {
		ticket := r.tickets[key]
		if ticket.State == TicketPending && ticket.Tenant == tenant && ticket.Dataset == dataset && ticket.From == from {
			return key, true
		}
	}
	return ticketKey{}, false
}
