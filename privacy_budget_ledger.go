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
	errNotImplemented = errors.New("not implemented")

	ErrBlankDataset    = errors.New("dataset name is required")
	ErrInvalidCost     = errors.New("budget must be positive")
	ErrDatasetExists   = errors.New("dataset already registered")
	ErrDatasetLimit    = errors.New("dataset limit reached")
	ErrUnknownDataset  = errors.New("unknown dataset")
	ErrBlankQuery      = errors.New("query id is required")
	ErrBudgetExhausted = errors.New("privacy budget exhausted")
	ErrTicketNotFound  = errors.New("ticket not found")
	ErrTicketClosed    = errors.New("ticket already closed")
	ErrBlankReason     = errors.New("refund reason is required")
	ErrTicketMismatch  = errors.New("ticket belongs to another dataset")
	ErrBlankGroup      = errors.New("parallel group name is required")
	ErrActiveTickets   = errors.New("dataset still has open reservations")
	ErrBadSnapshot     = errors.New("invalid ledger snapshot")
	ErrTicketLimit     = fmt.Errorf("%w: ticket limit reached", ErrBudgetExhausted)
)

const (
	TicketReserved  = "reserved"
	TicketCommitted = "committed"
	TicketRefunded  = "refunded"
	TicketExpired   = "expired"
)

type Budget struct {
	Milli int64 `json:"milli"`
}

type Ticket struct {
	ID      string `json:"id"`
	Dataset string `json:"dataset"`
	Query   string `json:"query"`
	Cost    Budget `json:"cost"`
	Group   string `json:"group"`
	State   string `json:"state"`
}

type LedgerConfig struct {
	MaxDatasets          int
	MaxTicketsPerDataset int
	ReservationTTL       int64
}

type LedgerStats struct {
	Datasets  int `json:"datasets"`
	Reserved  int `json:"reserved"`
	Committed int `json:"committed"`
	Refunded  int `json:"refunded"`
	Rejected  int `json:"rejected"`
	Expired   int `json:"expired"`
	Resets    int `json:"resets"`
}

type ledgerDataset struct {
	total       Budget
	remaining   Budget
	group       string
	tickets     map[string]*ledgerTicket
	openQueries map[string]string
}

type ledgerTicket struct {
	ticket     Ticket
	reservedAt int64
}

type PrivacyBudgetLedger struct {
	mu       sync.Mutex
	cfg      LedgerConfig
	now      int64
	nextID   int64
	datasets map[string]*ledgerDataset
	stats    LedgerStats
}

func NewPrivacyBudgetLedger(cfg LedgerConfig) *PrivacyBudgetLedger {
	return &PrivacyBudgetLedger{
		cfg:      cfg,
		nextID:   1,
		datasets: make(map[string]*ledgerDataset),
	}
}

func (l *PrivacyBudgetLedger) SetNow(now int64) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.now = now
	l.expireLocked()
}

func (l *PrivacyBudgetLedger) Register(dataset string, total Budget) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	if isBlank(dataset) {
		return ErrBlankDataset
	}
	if total.Milli <= 0 {
		return ErrInvalidCost
	}
	if _, ok := l.datasets[dataset]; ok {
		return ErrDatasetExists
	}
	if l.cfg.MaxDatasets > 0 && len(l.datasets) >= l.cfg.MaxDatasets {
		return ErrDatasetLimit
	}

	l.datasets[dataset] = &ledgerDataset{
		total:       total,
		remaining:   total,
		tickets:     make(map[string]*ledgerTicket),
		openQueries: make(map[string]string),
	}
	l.stats.Datasets = len(l.datasets)
	return nil
}

func (l *PrivacyBudgetLedger) Reserve(dataset, query string, cost Budget) (Ticket, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	ds, ok := l.datasets[dataset]
	if !ok {
		return Ticket{}, l.reject(ErrUnknownDataset)
	}
	if isBlank(query) {
		return Ticket{}, l.reject(ErrBlankQuery)
	}
	if cost.Milli <= 0 {
		return Ticket{}, l.reject(ErrInvalidCost)
	}
	if id, ok := ds.openQueries[query]; ok {
		if rec, ok := ds.tickets[id]; ok && rec.ticket.State == TicketReserved {
			return rec.ticket, nil
		}
		delete(ds.openQueries, query)
	}
	if l.cfg.MaxTicketsPerDataset > 0 && len(ds.tickets) >= l.cfg.MaxTicketsPerDataset {
		return Ticket{}, l.reject(ErrTicketLimit)
	}
	if cost.Milli > ds.remaining.Milli {
		return Ticket{}, l.reject(ErrBudgetExhausted)
	}

	ticket := Ticket{
		ID:      l.newTicketIDLocked(),
		Dataset: dataset,
		Query:   query,
		Cost:    cost,
		Group:   ds.group,
		State:   TicketReserved,
	}
	ds.remaining.Milli -= cost.Milli
	ds.tickets[ticket.ID] = &ledgerTicket{ticket: ticket, reservedAt: l.now}
	ds.openQueries[query] = ticket.ID
	l.stats.Reserved++
	return ticket, nil
}

func (l *PrivacyBudgetLedger) Commit(t Ticket) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	ds, rec := l.findTicketLocked(t.ID)
	if rec == nil {
		return ErrTicketNotFound
	}
	if rec.ticket.State != TicketReserved {
		return ErrTicketClosed
	}

	rec.ticket.State = TicketCommitted
	if ds.openQueries[rec.ticket.Query] == rec.ticket.ID {
		delete(ds.openQueries, rec.ticket.Query)
	}
	l.stats.Committed++
	return nil
}

func (l *PrivacyBudgetLedger) Refund(t Ticket, reason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	if isBlank(reason) {
		return ErrBlankReason
	}
	ds, rec := l.findTicketLocked(t.ID)
	if rec == nil {
		return ErrTicketNotFound
	}
	if rec.ticket.State != TicketReserved {
		return ErrTicketClosed
	}

	ds.remaining.Milli += rec.ticket.Cost.Milli
	rec.ticket.State = TicketRefunded
	if ds.openQueries[rec.ticket.Query] == rec.ticket.ID {
		delete(ds.openQueries, rec.ticket.Query)
	}
	l.stats.Refunded++
	return nil
}

func (l *PrivacyBudgetLedger) Remaining(dataset string) (Budget, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	ds, ok := l.datasets[dataset]
	if !ok {
		return Budget{}, ErrUnknownDataset
	}
	return ds.remaining, nil
}

func (l *PrivacyBudgetLedger) Compose(dataset string, tickets []Ticket) (Budget, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	ds, ok := l.datasets[dataset]
	if !ok {
		return Budget{}, ErrUnknownDataset
	}

	seen := make(map[string]struct{}, len(tickets))
	groupCosts := make(map[string]int64)
	total := int64(0)
	addCost := func(cost int64) error {
		if cost > ds.total.Milli-total {
			return ErrBudgetExhausted
		}
		total += cost
		return nil
	}
	for _, candidate := range tickets {
		if _, ok := seen[candidate.ID]; ok {
			continue
		}
		_, rec := l.findTicketLocked(candidate.ID)
		if rec == nil {
			return Budget{}, ErrTicketNotFound
		}
		if rec.ticket.Dataset != dataset {
			return Budget{}, ErrTicketMismatch
		}
		seen[candidate.ID] = struct{}{}

		switch rec.ticket.State {
		case TicketReserved, TicketCommitted:
			if rec.ticket.Group == "" {
				if err := addCost(rec.ticket.Cost.Milli); err != nil {
					return Budget{}, err
				}
			} else if rec.ticket.Cost.Milli > groupCosts[rec.ticket.Group] {
				groupCosts[rec.ticket.Group] = rec.ticket.Cost.Milli
			}
		case TicketRefunded, TicketExpired:
			continue
		default:
			return Budget{}, ErrTicketNotFound
		}
	}

	for _, cost := range groupCosts {
		if err := addCost(cost); err != nil {
			return Budget{}, err
		}
	}
	return Budget{Milli: total}, nil
}

func (l *PrivacyBudgetLedger) SetParallelGroup(dataset, group string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	if isBlank(dataset) {
		return ErrBlankDataset
	}
	ds, ok := l.datasets[dataset]
	if !ok {
		return ErrUnknownDataset
	}
	if isBlank(group) {
		return ErrBlankGroup
	}
	ds.group = group
	return nil
}

func (l *PrivacyBudgetLedger) Reset(dataset string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	if isBlank(dataset) {
		return ErrBlankDataset
	}
	ds, ok := l.datasets[dataset]
	if !ok {
		return ErrUnknownDataset
	}
	for _, rec := range ds.tickets {
		if rec.ticket.State == TicketReserved {
			return ErrActiveTickets
		}
	}

	ds.remaining = ds.total
	l.stats.Resets++
	return nil
}

func (l *PrivacyBudgetLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	stats := l.stats
	stats.Datasets = len(l.datasets)
	return stats
}

func (l *PrivacyBudgetLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.expireLocked()
	snapshot := ledgerSnapshot{
		Version:      ledgerSnapshotVersion,
		Config:       l.cfg,
		Now:          l.now,
		NextTicketID: l.nextID,
		Stats:        l.stats,
		Datasets:     make([]snapshotDataset, 0, len(l.datasets)),
	}
	snapshot.Stats.Datasets = len(l.datasets)

	names := make([]string, 0, len(l.datasets))
	for name := range l.datasets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		ds := l.datasets[name]
		out := snapshotDataset{
			Name:          name,
			Total:         ds.total,
			Remaining:     ds.remaining,
			ParallelGroup: ds.group,
			Tickets:       make([]snapshotTicket, 0, len(ds.tickets)),
		}
		ids := make([]string, 0, len(ds.tickets))
		for id := range ds.tickets {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			rec := ds.tickets[id]
			out.Tickets = append(out.Tickets, snapshotTicket{
				Ticket:     rec.ticket,
				ReservedAt: rec.reservedAt,
			})
		}
		snapshot.Datasets = append(snapshot.Datasets, out)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *PrivacyBudgetLedger) Restore(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	datasets, err := l.buildRestoredState(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	l.cfg = snapshot.Config
	l.now = snapshot.Now
	l.nextID = snapshot.NextTicketID
	l.datasets = datasets
	l.stats = snapshot.Stats
	return nil
}

func (l *PrivacyBudgetLedger) buildRestoredState(snapshot ledgerSnapshot) (map[string]*ledgerDataset, error) {
	if snapshot.Version != ledgerSnapshotVersion || snapshot.NextTicketID <= 0 {
		return nil, ErrBadSnapshot
	}
	if snapshot.Stats.Datasets != len(snapshot.Datasets) || hasNegativeStats(snapshot.Stats) {
		return nil, ErrBadSnapshot
	}
	if snapshot.Config.MaxDatasets > 0 && len(snapshot.Datasets) > snapshot.Config.MaxDatasets {
		return nil, ErrBadSnapshot
	}

	datasets := make(map[string]*ledgerDataset, len(snapshot.Datasets))
	allIDs := make(map[string]struct{})
	stateCounts := make(map[string]int)
	totalTickets := 0
	maxTicketID := int64(0)
	for _, source := range snapshot.Datasets {
		if isBlank(source.Name) || source.Total.Milli <= 0 || source.Remaining.Milli < 0 || source.Remaining.Milli > source.Total.Milli {
			return nil, ErrBadSnapshot
		}
		if _, exists := datasets[source.Name]; exists {
			return nil, ErrBadSnapshot
		}
		if snapshot.Config.MaxTicketsPerDataset > 0 && len(source.Tickets) > snapshot.Config.MaxTicketsPerDataset {
			return nil, ErrBadSnapshot
		}

		ds := &ledgerDataset{
			total:       source.Total,
			remaining:   source.Remaining,
			group:       source.ParallelGroup,
			tickets:     make(map[string]*ledgerTicket, len(source.Tickets)),
			openQueries: make(map[string]string),
		}
		for _, item := range source.Tickets {
			ticket := item.Ticket
			if isBlank(ticket.ID) || ticket.Dataset != source.Name || isBlank(ticket.Query) || ticket.Cost.Milli <= 0 {
				return nil, ErrBadSnapshot
			}
			if !validTicketState(ticket.State) {
				return nil, ErrBadSnapshot
			}
			if _, exists := allIDs[ticket.ID]; exists {
				return nil, ErrBadSnapshot
			}
			allIDs[ticket.ID] = struct{}{}

			if ticket.State == TicketReserved {
				if _, exists := ds.openQueries[ticket.Query]; exists {
					return nil, ErrBadSnapshot
				}
				ds.openQueries[ticket.Query] = ticket.ID
			}
			ds.tickets[ticket.ID] = &ledgerTicket{ticket: ticket, reservedAt: item.ReservedAt}
			stateCounts[ticket.State]++
			totalTickets++
			if sequence, ok := ticketSequence(ticket.ID); ok && sequence > maxTicketID {
				maxTicketID = sequence
			}
		}
		datasets[source.Name] = ds
	}

	if snapshot.NextTicketID <= maxTicketID ||
		snapshot.Stats.Reserved != totalTickets ||
		snapshot.Stats.Committed != stateCounts[TicketCommitted] ||
		snapshot.Stats.Refunded != stateCounts[TicketRefunded] ||
		snapshot.Stats.Expired != stateCounts[TicketExpired] {
		return nil, ErrBadSnapshot
	}
	return datasets, nil
}

func hasNegativeStats(stats LedgerStats) bool {
	return stats.Datasets < 0 || stats.Reserved < 0 || stats.Committed < 0 || stats.Refunded < 0 ||
		stats.Rejected < 0 || stats.Expired < 0 || stats.Resets < 0
}

func validTicketState(state string) bool {
	switch state {
	case TicketReserved, TicketCommitted, TicketRefunded, TicketExpired:
		return true
	default:
		return false
	}
}

func ticketSequence(id string) (int64, bool) {
	if !strings.HasPrefix(id, "ticket-") {
		return 0, false
	}
	sequence, err := strconv.ParseInt(strings.TrimPrefix(id, "ticket-"), 10, 64)
	if err != nil || sequence <= 0 {
		return 0, false
	}
	return sequence, true
}

const ledgerSnapshotVersion = 1

type ledgerSnapshot struct {
	Version      int               `json:"version"`
	Config       LedgerConfig      `json:"config"`
	Now          int64             `json:"now"`
	NextTicketID int64             `json:"next_ticket_id"`
	Datasets     []snapshotDataset `json:"datasets"`
	Stats        LedgerStats       `json:"stats"`
}

type snapshotDataset struct {
	Name          string           `json:"name"`
	Total         Budget           `json:"total"`
	Remaining     Budget           `json:"remaining"`
	ParallelGroup string           `json:"parallel_group"`
	Tickets       []snapshotTicket `json:"tickets"`
}

type snapshotTicket struct {
	Ticket     Ticket `json:"ticket"`
	ReservedAt int64  `json:"reserved_at"`
}

func (l *PrivacyBudgetLedger) newTicketIDLocked() string {
	id := "ticket-" + strconv.FormatInt(l.nextID, 10)
	l.nextID++
	return id
}

func (l *PrivacyBudgetLedger) reject(err error) error {
	l.stats.Rejected++
	return err
}

func (l *PrivacyBudgetLedger) expireLocked() {
	if l.cfg.ReservationTTL <= 0 {
		return
	}
	for _, ds := range l.datasets {
		for _, rec := range ds.tickets {
			if rec.ticket.State != TicketReserved || !exceedsTTL(l.now, rec.reservedAt, l.cfg.ReservationTTL) {
				continue
			}

			ds.remaining.Milli += rec.ticket.Cost.Milli
			rec.ticket.State = TicketExpired
			if ds.openQueries[rec.ticket.Query] == rec.ticket.ID {
				delete(ds.openQueries, rec.ticket.Query)
			}
			l.stats.Expired++
		}
	}
}

func exceedsTTL(now, reservedAt, ttl int64) bool {
	if now <= reservedAt || ttl <= 0 {
		return false
	}
	return uint64(now)-uint64(reservedAt) > uint64(ttl)
}

func (l *PrivacyBudgetLedger) findTicketLocked(id string) (*ledgerDataset, *ledgerTicket) {
	if id == "" {
		return nil, nil
	}
	for _, ds := range l.datasets {
		if rec, ok := ds.tickets[id]; ok {
			return ds, rec
		}
	}
	return nil, nil
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}
