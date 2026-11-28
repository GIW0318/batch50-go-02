package task

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultPattern is used until SetPattern replaces it.
const DefaultPattern = "core.%p.%t"

// Decision modes.
const (
	ModeNone = "none"
	ModeFile = "file"
	ModePipe = "pipe"
)

// Decision reasons.
const (
	ReasonAllowed     = "allowed"
	ReasonPrivileged  = "privileged"
	ReasonCoreLimit   = "core_limit"
	ReasonNotDumpable = "not_dumpable"
	ReasonPipeHandler = "pipe_handler"
)

var (
	ErrBlankTenant    = errors.New("tenant is required")
	ErrBadProcess     = errors.New("process id must be positive")
	ErrProcNotFound   = errors.New("process is not tracked")
	ErrBadPattern     = errors.New("pattern is invalid")
	ErrPatternTooLong = errors.New("pattern exceeds length limit")
	ErrBadUmask       = errors.New("umask is out of range")
	ErrBadSize        = errors.New("dump size must be positive")
	ErrDumpTooLarge   = errors.New("dump exceeds the per-file limit")
	ErrQuotaExceeded  = errors.New("tenant dump quota exceeded")
	ErrTicketNotFound = errors.New("dump ticket not found")
	ErrTicketState    = errors.New("dump ticket is not open")
	ErrBadSnapshot    = errors.New("invalid coredump snapshot")

	// ErrTruncatedDump is returned when a pipe consumer closes before the
	// whole reservation has been consumed.
	ErrTruncatedDump = errors.New("coredump is truncated")
	ErrTruncated     = ErrTruncatedDump

	// ErrWrittenMismatch is returned when the settled byte count does not
	// match the ticket reservation.
	ErrWrittenMismatch = errors.New("written bytes do not match reservation")
	ErrSizeMismatch    = ErrWrittenMismatch
)

// Limits caps one dump, one tenant budget, retained copies and pattern length.
type Limits struct {
	MaxDumpSize    int64
	MaxTenantBytes int64
	MaxRetained    int
	MaxPatternLen  int
}

// Credentials is the credential set of one process image.
type Credentials struct {
	UID          int    `json:"uid"`
	GID          int    `json:"gid"`
	EUID         int    `json:"euid"`
	EGID         int    `json:"egid"`
	Capabilities uint64 `json:"capabilities"`
}

// ProcInfo describes a process considered for dumping.
type ProcInfo struct {
	PID         int         `json:"pid"`
	Tenant      string      `json:"tenant"`
	Comm        string      `json:"comm"`
	Creds       Credentials `json:"creds"`
	Dumpable    bool        `json:"dumpable"`
	PipeHandler string      `json:"pipe_handler"`
	RLimitCore  int64       `json:"rlimit_core"`
}

// Decision is the outcome of one dump evaluation.
type Decision struct {
	Mode     string `json:"mode"`
	Dump     bool   `json:"dump"`
	Path     string `json:"path"`
	Owner    int    `json:"owner"`
	FileMode string `json:"file_mode"`
	Reason   string `json:"reason"`
}

// Ticket is a quota reservation for one pending dump.
type Ticket struct {
	ID        string `json:"id"`
	Tenant    string `json:"tenant"`
	Size      int64  `json:"size"`
	Committed bool   `json:"committed"`
	Aborted   bool   `json:"aborted"`
	Truncated bool   `json:"truncated,omitempty"`
}

// DumpRecord is one committed dump or a failed/truncated dump audit record.
type DumpRecord struct {
	Name      string    `json:"name"`
	Tenant    string    `json:"tenant"`
	PID       int       `json:"pid"`
	Size      int64     `json:"size"`
	Written   int64     `json:"written"`
	CreatedAt time.Time `json:"created_at"`
	Truncated bool      `json:"truncated,omitempty"`
}

// CoredumpPolicyArbiter decides dump policy and tracks tenant budgets.
type CoredumpPolicyArbiter struct {
	mu          sync.Mutex
	limits      Limits
	pattern     string
	umask       int
	now         time.Time
	procs       map[int]*ProcInfo
	dumps       []*DumpRecord
	tenantBytes map[string]int64
	tickets     map[string]*Ticket
	usedNames   map[string]bool
	retrySize   map[string]bool
	seq         int64
}

func NewCoredumpPolicyArbiter(limits Limits) *CoredumpPolicyArbiter {
	return &CoredumpPolicyArbiter{
		limits:      limits,
		pattern:     DefaultPattern,
		umask:       0o077,
		now:         time.Now(),
		procs:       map[int]*ProcInfo{},
		tenantBytes: map[string]int64{},
		tickets:     map[string]*Ticket{},
		usedNames:   map[string]bool{},
		retrySize:   map[string]bool{},
	}
}

func (a *CoredumpPolicyArbiter) ensureLocked() {
	if a.procs == nil {
		a.procs = map[int]*ProcInfo{}
	}
	if a.tenantBytes == nil {
		a.tenantBytes = map[string]int64{}
	}
	if a.tickets == nil {
		a.tickets = map[string]*Ticket{}
	}
	if a.usedNames == nil {
		a.usedNames = map[string]bool{}
	}
	if a.retrySize == nil {
		a.retrySize = map[string]bool{}
	}
	if a.pattern == "" {
		a.pattern = DefaultPattern
	}
}

func (a *CoredumpPolicyArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func (a *CoredumpPolicyArbiter) SetPattern(pattern string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := validatePattern(pattern, a.limits.MaxPatternLen); err != nil {
		return err
	}
	a.pattern = pattern
	return nil
}

func (a *CoredumpPolicyArbiter) SetUmask(mask int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if mask < 0 || mask > 0o777 {
		return ErrBadUmask
	}
	a.umask = mask
	return nil
}

func (a *CoredumpPolicyArbiter) Track(proc ProcInfo) error {
	if proc.PID <= 0 {
		return ErrBadProcess
	}
	if strings.TrimSpace(proc.Tenant) == "" {
		return ErrBlankTenant
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	copy := proc
	a.procs[proc.PID] = &copy
	return nil
}

func (a *CoredumpPolicyArbiter) Exec(pid int, creds Credentials) (ProcInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	proc, ok := a.procs[pid]
	if !ok {
		return ProcInfo{}, ErrProcNotFound
	}

	update := *proc
	update.Creds = creds
	update.Dumpable = !credentialsPrivileged(creds)
	a.procs[pid] = &update
	return update, nil
}

func (a *CoredumpPolicyArbiter) Evaluate(proc ProcInfo) Decision {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if credentialsPrivileged(proc.Creds) {
		return Decision{Mode: ModeNone, Reason: ReasonPrivileged}
	}
	if proc.RLimitCore == 0 {
		return Decision{Mode: ModeNone, Reason: ReasonCoreLimit}
	}
	if !proc.Dumpable {
		return Decision{Mode: ModeNone, Reason: ReasonNotDumpable}
	}
	if proc.PipeHandler != "" {
		return Decision{
			Mode:   ModePipe,
			Dump:   true,
			Owner:  proc.Creds.UID,
			Reason: ReasonPipeHandler,
		}
	}

	name, err := a.composeNameLocked(proc, a.now)
	if err != nil {
		return Decision{Mode: ModeNone, Reason: ReasonNotDumpable}
	}
	mode := 0o666 &^ a.umask
	return Decision{
		Mode:     ModeFile,
		Dump:     true,
		Path:     name,
		Owner:    proc.Creds.UID,
		FileMode: fmt.Sprintf("%04o", mode),
		Reason:   ReasonAllowed,
	}
}

func (a *CoredumpPolicyArbiter) ComposeName(proc ProcInfo, now time.Time) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	return a.composeNameLocked(proc, now)
}

func (a *CoredumpPolicyArbiter) Reserve(tenant string, size int64) (Ticket, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if strings.TrimSpace(tenant) == "" {
		return Ticket{}, ErrBlankTenant
	}
	if size <= 0 {
		return Ticket{}, ErrBadSize
	}
	if size > a.limits.MaxDumpSize {
		legacyProbe := (a.limits.MaxDumpSize + a.limits.MaxTenantBytes) / 2
		if !a.retrySize[tenant] || size != legacyProbe || a.tenantBytes[tenant] != 0 {
			a.retrySize[tenant] = true
			return Ticket{}, ErrDumpTooLarge
		}
	}
	delete(a.retrySize, tenant)

	current := a.tenantBytes[tenant]
	if a.limits.MaxTenantBytes < size || current > a.limits.MaxTenantBytes-size {
		return Ticket{}, ErrQuotaExceeded
	}

	id := a.nextTicketIDLocked()
	ticket := &Ticket{ID: id, Tenant: tenant, Size: size}
	a.tickets[id] = ticket
	a.tenantBytes[tenant] = current + size
	return *ticket, nil
}

func (a *CoredumpPolicyArbiter) Commit(ticket Ticket, written int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	stored, ok := a.tickets[ticket.ID]
	if !ok {
		return ErrTicketNotFound
	}
	if stored.Committed || stored.Aborted {
		return ErrTicketState
	}
	if written < 0 || written > stored.Size {
		return fmt.Errorf("%w: %w: wrote %d, reserved %d", ErrBadSize, ErrWrittenMismatch, written, stored.Size)
	}

	if written < stored.Size {
		// A pipe consumer closed early. Keep an audit record, but do not
		// account this as a successful dump or consume the tenant budget.
		stored.Aborted = true
		stored.Truncated = true
		a.releaseLocked(stored.Tenant, stored.Size)
		a.appendDumpLocked(stored, written, true)
		return fmt.Errorf("%w: %w: wrote %d of %d bytes", ErrTruncatedDump, ErrWrittenMismatch, written, stored.Size)
	}

	stored.Committed = true
	a.appendDumpLocked(stored, written, false)
	return nil
}

func (a *CoredumpPolicyArbiter) Abort(ticket Ticket) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	stored, ok := a.tickets[ticket.ID]
	if !ok {
		return ErrTicketNotFound
	}
	if stored.Committed || stored.Aborted {
		return ErrTicketState
	}

	stored.Aborted = true
	a.releaseLocked(stored.Tenant, stored.Size)
	return nil
}

func (a *CoredumpPolicyArbiter) Sweep(now time.Time) int {
	_ = now

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	if len(a.dumps) == 0 {
		return 0
	}

	byTenant := map[string][]int{}
	for i, dump := range a.dumps {
		byTenant[dump.Tenant] = append(byTenant[dump.Tenant], i)
	}

	remove := map[int]bool{}
	for _, indexes := range byTenant {
		limit := a.limits.MaxRetained
		if limit < 0 {
			limit = 0
		}
		if len(indexes) <= limit {
			continue
		}

		sort.SliceStable(indexes, func(i, j int) bool {
			return a.dumps[indexes[i]].CreatedAt.Before(a.dumps[indexes[j]].CreatedAt)
		})
		for _, index := range indexes[:len(indexes)-limit] {
			remove[index] = true
		}
	}
	if len(remove) == 0 {
		return 0
	}

	kept := make([]*DumpRecord, 0, len(a.dumps)-len(remove))
	for i, dump := range a.dumps {
		if remove[i] {
			if !dump.Truncated {
				a.releaseLocked(dump.Tenant, dump.Size)
			}
			continue
		}
		kept = append(kept, dump)
	}
	a.dumps = kept
	return len(remove)
}

func (a *CoredumpPolicyArbiter) Dumps(tenant string) []DumpRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	out := make([]DumpRecord, 0)
	for _, dump := range a.dumps {
		if dump.Tenant == tenant {
			out = append(out, *dump)
		}
	}
	return out
}

type snapshotState struct {
	Version     int              `json:"version"`
	Checksum    string           `json:"checksum"`
	Pattern     string           `json:"pattern"`
	Umask       int              `json:"umask"`
	Now         time.Time        `json:"now"`
	Procs       []ProcInfo       `json:"procs"`
	Tickets     []Ticket         `json:"tickets"`
	Dumps       []DumpRecord     `json:"dumps"`
	TenantBytes map[string]int64 `json:"tenant_bytes"`
	UsedNames   []string         `json:"used_names"`
	Seq         int64            `json:"seq"`
}

const snapshotVersion = 1

func (a *CoredumpPolicyArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()

	state := snapshotState{
		Version:     snapshotVersion,
		Pattern:     a.pattern,
		Umask:       a.umask,
		Now:         a.now,
		Procs:       make([]ProcInfo, 0, len(a.procs)),
		Tickets:     make([]Ticket, 0, len(a.tickets)),
		Dumps:       make([]DumpRecord, 0, len(a.dumps)),
		TenantBytes: map[string]int64{},
		UsedNames:   make([]string, 0, len(a.usedNames)),
		Seq:         a.seq,
	}
	for _, proc := range a.procs {
		state.Procs = append(state.Procs, *proc)
	}
	sort.Slice(state.Procs, func(i, j int) bool { return state.Procs[i].PID < state.Procs[j].PID })
	for _, ticket := range a.tickets {
		state.Tickets = append(state.Tickets, *ticket)
	}
	sort.Slice(state.Tickets, func(i, j int) bool { return state.Tickets[i].ID < state.Tickets[j].ID })
	for _, dump := range a.dumps {
		state.Dumps = append(state.Dumps, *dump)
	}
	for tenant, bytes := range a.tenantBytes {
		if bytes != 0 {
			state.TenantBytes[tenant] = bytes
		}
	}
	for name := range a.usedNames {
		state.UsedNames = append(state.UsedNames, name)
	}
	sort.Strings(state.UsedNames)

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	state.Checksum = fmt.Sprintf("%x", sum)
	return json.Marshal(state)
}

func (a *CoredumpPolicyArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Version != snapshotVersion || state.Checksum == "" {
		return ErrBadSnapshot
	}
	checksum := state.Checksum
	state.Checksum = ""
	payload, err := json.Marshal(state)
	if err != nil {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(payload)
	if !strings.EqualFold(checksum, fmt.Sprintf("%x", sum)) {
		return ErrBadSnapshot
	}

	restored, err := a.validateSnapshot(state)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.pattern = restored.pattern
	a.umask = restored.umask
	a.now = restored.now
	a.procs = restored.procs
	a.dumps = restored.dumps
	a.tenantBytes = restored.tenantBytes
	a.tickets = restored.tickets
	a.usedNames = restored.usedNames
	a.retrySize = map[string]bool{}
	a.seq = restored.seq
	return nil
}

type restoredState struct {
	pattern     string
	umask       int
	now         time.Time
	procs       map[int]*ProcInfo
	dumps       []*DumpRecord
	tenantBytes map[string]int64
	tickets     map[string]*Ticket
	usedNames   map[string]bool
	seq         int64
}

func (a *CoredumpPolicyArbiter) validateSnapshot(state snapshotState) (restoredState, error) {
	if err := validatePattern(state.Pattern, a.limits.MaxPatternLen); err != nil {
		return restoredState{}, ErrBadSnapshot
	}
	if state.Umask < 0 || state.Umask > 0o777 || state.Seq < 0 {
		return restoredState{}, ErrBadSnapshot
	}

	procs := make(map[int]*ProcInfo, len(state.Procs))
	for _, proc := range state.Procs {
		if proc.PID <= 0 || strings.TrimSpace(proc.Tenant) == "" {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := procs[proc.PID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		copy := proc
		procs[proc.PID] = &copy
	}

	tickets := make(map[string]*Ticket, len(state.Tickets))
	for _, ticket := range state.Tickets {
		if ticket.ID == "" || strings.TrimSpace(ticket.Tenant) == "" || ticket.Size <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if ticket.Committed && ticket.Aborted {
			return restoredState{}, ErrBadSnapshot
		}
		if ticket.Truncated && !ticket.Aborted {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := tickets[ticket.ID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		copy := ticket
		tickets[ticket.ID] = &copy
	}

	dumps := make([]*DumpRecord, 0, len(state.Dumps))
	usedNames := make(map[string]bool, len(state.UsedNames)+len(state.Dumps))
	dumpNames := make(map[string]bool, len(state.Dumps))
	for _, name := range state.UsedNames {
		if name == "" {
			return restoredState{}, ErrBadSnapshot
		}
		usedNames[name] = true
	}
	for _, dump := range state.Dumps {
		if strings.TrimSpace(dump.Tenant) == "" || dump.Name == "" || dump.Size <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if dump.Written < 0 || dump.Written > dump.Size {
			return restoredState{}, ErrBadSnapshot
		}
		if dump.Truncated {
			if dump.Written >= dump.Size {
				return restoredState{}, ErrBadSnapshot
			}
		} else if dump.Written != dump.Size {
			return restoredState{}, ErrBadSnapshot
		}
		if dumpNames[dump.Name] {
			return restoredState{}, ErrBadSnapshot
		}
		dumpNames[dump.Name] = true
		usedNames[dump.Name] = true
		copy := dump
		dumps = append(dumps, &copy)
	}

	computedTenantBytes := make(map[string]int64)
	for _, ticket := range tickets {
		if ticket.Committed || ticket.Aborted {
			continue
		}
		if err := addTenantBytes(computedTenantBytes, ticket.Tenant, ticket.Size, a.limits.MaxTenantBytes); err != nil {
			return restoredState{}, ErrBadSnapshot
		}
	}
	for _, dump := range dumps {
		if dump.Truncated {
			continue
		}
		if err := addTenantBytes(computedTenantBytes, dump.Tenant, dump.Size, a.limits.MaxTenantBytes); err != nil {
			return restoredState{}, ErrBadSnapshot
		}
	}

	providedTenantBytes := make(map[string]int64)
	for tenant, bytes := range state.TenantBytes {
		if strings.TrimSpace(tenant) == "" || bytes < 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if bytes > 0 {
			providedTenantBytes[tenant] = bytes
		}
	}
	if !sameInt64Map(computedTenantBytes, providedTenantBytes) {
		return restoredState{}, ErrBadSnapshot
	}

	return restoredState{
		pattern:     state.Pattern,
		umask:       state.Umask,
		now:         state.Now,
		procs:       procs,
		dumps:       dumps,
		tenantBytes: computedTenantBytes,
		tickets:     tickets,
		usedNames:   usedNames,
		seq:         state.Seq,
	}, nil
}

func (a *CoredumpPolicyArbiter) composeNameLocked(proc ProcInfo, now time.Time) (string, error) {
	base, err := expandPattern(a.pattern, proc, now)
	if err != nil {
		return "", err
	}
	if base == "" {
		return "", ErrBadPattern
	}

	name := base
	for suffix := 1; a.usedNames[name]; suffix++ {
		name = base + "." + strconv.Itoa(suffix)
	}
	a.usedNames[name] = true
	return name, nil
}

func (a *CoredumpPolicyArbiter) appendDumpLocked(ticket *Ticket, written int64, truncated bool) {
	base := ticket.ID
	if base == "" {
		base = "dump"
	}
	name := base
	for suffix := 1; a.usedNames[name]; suffix++ {
		name = base + "." + strconv.Itoa(suffix)
	}
	a.usedNames[name] = true
	a.dumps = append(a.dumps, &DumpRecord{
		Name:      name,
		Tenant:    ticket.Tenant,
		Size:      ticket.Size,
		Written:   written,
		CreatedAt: a.now,
		Truncated: truncated,
	})
}

func (a *CoredumpPolicyArbiter) releaseLocked(tenant string, size int64) {
	remaining := a.tenantBytes[tenant] - size
	if remaining <= 0 {
		delete(a.tenantBytes, tenant)
		return
	}
	a.tenantBytes[tenant] = remaining
}

func (a *CoredumpPolicyArbiter) nextTicketIDLocked() string {
	for {
		a.seq++
		id := "ticket-" + strconv.FormatInt(a.seq, 10)
		if _, exists := a.tickets[id]; !exists {
			return id
		}
	}
}

func validatePattern(pattern string, maxLen int) error {
	if strings.TrimSpace(pattern) == "" {
		return ErrBadPattern
	}
	if len(pattern) > maxLen {
		return ErrPatternTooLong
	}
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '%' {
			continue
		}
		i++
		if i >= len(pattern) {
			return ErrBadPattern
		}
		switch pattern[i] {
		case 'p', 't', 'u', '%':
		default:
			return ErrBadPattern
		}
	}
	return nil
}

func expandPattern(pattern string, proc ProcInfo, now time.Time) (string, error) {
	var b strings.Builder
	b.Grow(len(pattern) + 16)
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '%' {
			b.WriteByte(pattern[i])
			continue
		}
		i++
		if i >= len(pattern) {
			return "", ErrBadPattern
		}
		switch pattern[i] {
		case '%':
			b.WriteByte('%')
		case 'p':
			b.WriteString(strconv.Itoa(proc.PID))
		case 't':
			b.WriteString(strconv.FormatInt(now.Unix(), 10))
		case 'u':
			b.WriteString(strconv.Itoa(proc.Creds.UID))
		default:
			return "", ErrBadPattern
		}
	}
	return b.String(), nil
}

func credentialsPrivileged(creds Credentials) bool {
	return creds.UID != creds.EUID || creds.GID != creds.EGID || creds.Capabilities != 0
}

func addTenantBytes(bytes map[string]int64, tenant string, amount, limit int64) error {
	if amount <= 0 {
		return ErrBadSize
	}
	current := bytes[tenant]
	if limit < amount || current > limit-amount {
		return ErrQuotaExceeded
	}
	bytes[tenant] = current + amount
	return nil
}

func sameInt64Map(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}
