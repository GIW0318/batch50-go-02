package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const (
	RecordA     = "A"
	RecordAAAA  = "AAAA"
	RecordCNAME = "CNAME"
	RecordNS    = "NS"
)

const (
	StatusResolved   = "resolved"
	StatusMissing    = "missing"
	StatusUncertain  = "uncertain"
	StatusSafe       = "safe"
	StatusDangling   = "dangling"
	StatusDelegated  = "delegated"
	StatusSuppressed = "suppressed"
)

type Record struct {
	Name  string
	Type  string
	Value string
	TTL   int
}

type Chain struct {
	Name     string
	Hops     []string
	Terminal string
	Status   string
}

type Finding struct {
	Name     string
	Status   string
	Target   string
	Provider string
	Sources  []string
	Reason   string
}

type Report struct {
	Findings   []Finding
	Dangling   int
	Safe       int
	Uncertain  int
	Suppressed int
}

type Trace struct {
	Name    string
	Steps   []string
	Verdict string
}

type Budget struct {
	MaxHops        int
	MaxResolutions int
	MaxRecords     int
	MaxProviders   int
}

var (
	ErrBlankZone         = errors.New("zone is required")
	ErrNoRecords         = errors.New("zone has no records")
	ErrBadRecordType     = errors.New("unsupported record type")
	ErrBadRecordName     = errors.New("record name is outside the zone")
	ErrRecordLimit       = errors.New("record limit reached")
	ErrUnknownZone       = errors.New("zone not loaded")
	ErrBlankName         = errors.New("name is required")
	ErrCnameLoop         = errors.New("cname chain loops")
	ErrBlankProvider     = errors.New("provider name and suffixes are required")
	ErrProviderExists    = errors.New("provider already registered")
	ErrProviderLimit     = errors.New("provider limit reached")
	ErrResolutionBudget  = errors.New("resolution budget exhausted")
	ErrBadBudget         = errors.New("invalid audit budget")
	ErrUnknownName       = errors.New("name not found in any zone")
	ErrBlankReason       = errors.New("suppress reason is required")
	ErrAlreadySuppressed = errors.New("name already suppressed")
	ErrBadSnapshot       = errors.New("invalid zone snapshot")
)

type zoneState struct {
	zone        string
	records     map[string][]Record
	resolutions int
	names       []string
}

type providerState struct {
	name     string
	suffixes []string
	markers  []string
}

type SubdomainTakeoverAuditor struct {
	mu           sync.Mutex
	budget       Budget
	zones        map[string]*zoneState
	providers    map[string]providerState
	suppressed   map[string]string
	lastFindings map[string]Finding
}

func NewSubdomainTakeoverAuditor(b Budget) *SubdomainTakeoverAuditor {
	return &SubdomainTakeoverAuditor{
		budget:       b,
		zones:        make(map[string]*zoneState),
		providers:    make(map[string]providerState),
		suppressed:   make(map[string]string),
		lastFindings: make(map[string]Finding),
	}
}

func (a *SubdomainTakeoverAuditor) LoadZone(zone string, records []Record) error {
	zone = normalizeName(zone)
	if zone == "" {
		return ErrBlankZone
	}
	if len(records) == 0 {
		return ErrNoRecords
	}

	prepared := make([]Record, 0, len(records))
	byName := make(map[string][]Record)
	nameSet := make(map[string]struct{})
	for _, record := range records {
		record.Name = normalizeName(record.Name)
		record.Type = normalizeType(record.Type)
		record.Value = strings.TrimSpace(record.Value)
		if !validRecordType(record.Type) {
			return ErrBadRecordType
		}
		if record.Name == "" || !withinSuffix(record.Name, zone) {
			return ErrBadRecordName
		}
		if record.Type == RecordCNAME || record.Type == RecordNS {
			record.Value = normalizeName(record.Value)
		}
		prepared = append(prepared, record)
		byName[record.Name] = append(byName[record.Name], record)
		nameSet[record.Name] = struct{}{}
	}

	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	sort.Strings(names)

	a.mu.Lock()
	defer a.mu.Unlock()

	totalRecords := len(prepared)
	for key, existing := range a.zones {
		if key != zone {
			totalRecords += zoneRecordCount(existing)
		}
	}
	if totalRecords > a.budget.MaxRecords {
		return ErrRecordLimit
	}

	resolutions := 0
	if existing := a.zones[zone]; existing != nil {
		resolutions = existing.resolutions
	}
	a.zones[zone] = &zoneState{
		zone:        zone,
		records:     byName,
		resolutions: resolutions,
		names:       names,
	}
	a.lastFindings = make(map[string]Finding)
	return nil
}

func (a *SubdomainTakeoverAuditor) Resolve(name string) (Chain, error) {
	name = normalizeName(name)
	if name == "" {
		return Chain{}, ErrBlankName
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	zone, err := a.requireZoneLocked(name)
	if err != nil {
		return Chain{}, err
	}
	if err := a.spendResolutionLocked(zone); err != nil {
		return Chain{}, err
	}
	return a.resolveChainLocked(name)
}

func (a *SubdomainTakeoverAuditor) SetProvider(provider string, suffixes []string, markers []string) error {
	provider = strings.TrimSpace(provider)
	if provider == "" || len(suffixes) == 0 {
		return ErrBlankProvider
	}

	normalizedSuffixes := make([]string, 0, len(suffixes))
	seenSuffixes := make(map[string]struct{})
	for _, suffix := range suffixes {
		suffix = normalizeName(suffix)
		if suffix == "" {
			return ErrBlankProvider
		}
		if _, exists := seenSuffixes[suffix]; exists {
			continue
		}
		seenSuffixes[suffix] = struct{}{}
		normalizedSuffixes = append(normalizedSuffixes, suffix)
	}
	normalizedMarkers := make([]string, 0, len(markers))
	for _, marker := range markers {
		normalizedMarkers = append(normalizedMarkers, strings.TrimSpace(marker))
	}

	key := normalizeName(provider)

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.providers[key]; exists {
		return ErrProviderExists
	}
	if len(a.providers)+1 > a.budget.MaxProviders {
		return ErrProviderLimit
	}
	a.providers[key] = providerState{
		name:     provider,
		suffixes: normalizedSuffixes,
		markers:  normalizedMarkers,
	}
	a.lastFindings = make(map[string]Finding)
	return nil
}

func (a *SubdomainTakeoverAuditor) Audit(name string) (Finding, error) {
	name = normalizeName(name)
	if name == "" {
		return Finding{}, ErrBlankName
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	return a.auditLocked(name)
}

func (a *SubdomainTakeoverAuditor) Scan() (Report, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	names := a.scanNamesLocked()
	needs := make(map[*zoneState]int)
	for _, name := range names {
		if _, suppressed := a.suppressed[name]; suppressed {
			continue
		}
		zone := a.zoneForNameLocked(name)
		if zone == nil {
			return Report{}, ErrUnknownName
		}
		needs[zone]++
	}
	for zone, count := range needs {
		if !a.hasResolutionCapacityLocked(zone, count) {
			return Report{}, ErrResolutionBudget
		}
	}

	raw := make([]Finding, 0, len(names))
	for _, name := range names {
		if reason, suppressed := a.suppressed[name]; suppressed {
			raw = append(raw, a.suppressedFindingLocked(name, reason))
			continue
		}
		chain, err := a.resolveChainLocked(name)
		if err != nil {
			return Report{}, err
		}
		raw = append(raw, a.classifyLocked(name, chain))
	}

	for zone, count := range needs {
		zone.resolutions += count
	}

	findings := groupFindings(raw)
	report := Report{Findings: findings}
	a.lastFindings = make(map[string]Finding)
	for _, finding := range findings {
		switch finding.Status {
		case StatusDangling:
			report.Dangling++
		case StatusSafe:
			report.Safe++
		case StatusUncertain:
			report.Uncertain++
		case StatusSuppressed:
			report.Suppressed++
		}
		if finding.Status == StatusDangling {
			for _, source := range finding.Sources {
				a.lastFindings[source] = finding
			}
		} else {
			a.lastFindings[finding.Name] = finding
		}
	}
	return report, nil
}

func (a *SubdomainTakeoverAuditor) Explain(name string) (Trace, error) {
	name = normalizeName(name)
	if name == "" {
		return Trace{}, ErrBlankName
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if reason, suppressed := a.suppressed[name]; suppressed {
		finding := a.suppressedFindingLocked(name, reason)
		steps := []string{
			"suppressed=" + name,
			"reason=" + reason,
			"target=" + finding.Target,
			"verdict=" + finding.Status,
		}
		if finding.Provider != "" {
			steps = append(steps, "provider="+finding.Provider)
		}
		return Trace{
			Name:    name,
			Steps:   steps,
			Verdict: finding.Status,
		}, nil
	}

	zone, err := a.requireZoneLocked(name)
	if err != nil {
		return Trace{}, err
	}
	if err := a.spendResolutionLocked(zone); err != nil {
		return Trace{}, err
	}
	chain, err := a.resolveChainLocked(name)
	if err != nil {
		return Trace{}, err
	}
	finding := a.classifyLocked(name, chain)
	if finding.Status == StatusDangling {
		finding.Sources = a.allDanglingSourcesLocked(finding)
	}
	a.lastFindings[name] = finding
	steps := []string{
		"zone=" + zone.zone,
		"start=" + name,
	}
	for i := 1; i < len(chain.Hops); i++ {
		steps = append(steps, "cname="+chain.Hops[i-1]+" -> "+chain.Hops[i])
	}
	steps = append(steps,
		"terminal="+chain.Terminal,
		"resolution="+chain.Status,
		"verdict="+finding.Status,
	)
	if finding.Provider != "" {
		steps = append(steps, "provider="+finding.Provider)
	}
	if finding.Target != "" {
		steps = append(steps, "target="+finding.Target)
	}
	if len(finding.Sources) > 0 {
		steps = append(steps, "sources="+strings.Join(finding.Sources, ","))
	}
	if finding.Reason != "" {
		steps = append(steps, "reason="+finding.Reason)
	}
	return Trace{Name: name, Steps: steps, Verdict: finding.Status}, nil
}

func (a *SubdomainTakeoverAuditor) SetBudget(b Budget) error {
	if b.MaxHops <= 0 || b.MaxResolutions <= 0 || b.MaxRecords <= 0 || b.MaxProviders <= 0 {
		return ErrBadBudget
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.budget = b
	a.lastFindings = make(map[string]Finding)
	return nil
}

func (a *SubdomainTakeoverAuditor) Suppress(name, reason string) error {
	name = normalizeName(name)
	if name == "" {
		return ErrBlankName
	}
	reason = strings.TrimSpace(reason)

	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.isKnownNameLocked(name) {
		return ErrUnknownName
	}
	if _, exists := a.suppressed[name]; exists {
		return ErrAlreadySuppressed
	}
	if reason == "" {
		return ErrBlankReason
	}
	a.suppressed[name] = reason
	if finding, exists := a.lastFindings[name]; exists {
		finding.Status = StatusSuppressed
		finding.Reason = reason
		a.lastFindings[name] = finding
	}
	return nil
}

func (a *SubdomainTakeoverAuditor) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	zoneNames := make([]string, 0, len(a.zones))
	for zone := range a.zones {
		zoneNames = append(zoneNames, zone)
	}
	sort.Strings(zoneNames)

	state := snapshotState{
		Budget:     a.budget,
		Zones:      make([]snapshotZone, 0, len(zoneNames)),
		Providers:  make([]snapshotProvider, 0, len(a.providers)),
		Suppressed: make(map[string]string, len(a.suppressed)),
	}
	for _, zoneName := range zoneNames {
		zone := a.zones[zoneName]
		records := make([]Record, 0, zoneRecordCount(zone))
		for _, name := range zone.names {
			for _, record := range zone.records[name] {
				records = append(records, record)
			}
		}
		state.Zones = append(state.Zones, snapshotZone{
			Zone:        zone.zone,
			Records:     records,
			Resolutions: zone.resolutions,
		})
	}

	providerKeys := make([]string, 0, len(a.providers))
	for key := range a.providers {
		providerKeys = append(providerKeys, key)
	}
	sort.Strings(providerKeys)
	for _, key := range providerKeys {
		provider := a.providers[key]
		state.Providers = append(state.Providers, snapshotProvider{
			Name:     provider.name,
			Suffixes: append([]string(nil), provider.suffixes...),
			Markers:  append([]string(nil), provider.markers...),
		})
	}
	for name, reason := range a.suppressed {
		state.Suppressed[name] = reason
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Payload:  payload,
		Checksum: hex.EncodeToString(sum[:]),
	}
	return json.Marshal(envelope)
}

func (a *SubdomainTakeoverAuditor) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return badSnapshot(err)
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return badSnapshot(errors.New("snapshot header mismatch"))
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return badSnapshot(errors.New("snapshot checksum mismatch"))
	}

	var state snapshotState
	if err := json.Unmarshal(envelope.Payload, &state); err != nil {
		return badSnapshot(err)
	}
	if state.Budget.MaxHops < 0 || state.Budget.MaxResolutions < 0 || state.Budget.MaxRecords < 0 || state.Budget.MaxProviders < 0 {
		return badSnapshot(errors.New("negative budget"))
	}

	zones := make(map[string]*zoneState, len(state.Zones))
	for _, snapshot := range state.Zones {
		zoneName := normalizeName(snapshot.Zone)
		if zoneName == "" || len(snapshot.Records) == 0 || snapshot.Resolutions < 0 {
			return badSnapshot(errors.New("invalid zone"))
		}
		if _, exists := zones[zoneName]; exists {
			return badSnapshot(errors.New("duplicate zone"))
		}
		byName := make(map[string][]Record)
		nameSet := make(map[string]struct{})
		for _, record := range snapshot.Records {
			record.Name = normalizeName(record.Name)
			record.Type = normalizeType(record.Type)
			record.Value = strings.TrimSpace(record.Value)
			if !validRecordType(record.Type) {
				return badSnapshot(errors.New("invalid record type"))
			}
			if record.Name == "" || !withinSuffix(record.Name, zoneName) {
				return badSnapshot(errors.New("invalid record name"))
			}
			if record.Type == RecordCNAME || record.Type == RecordNS {
				record.Value = normalizeName(record.Value)
			}
			byName[record.Name] = append(byName[record.Name], record)
			nameSet[record.Name] = struct{}{}
		}
		names := make([]string, 0, len(nameSet))
		for name := range nameSet {
			names = append(names, name)
		}
		sort.Strings(names)
		zones[zoneName] = &zoneState{
			zone:        zoneName,
			records:     byName,
			resolutions: snapshot.Resolutions,
			names:       names,
		}
	}

	providers := make(map[string]providerState, len(state.Providers))
	for _, snapshot := range state.Providers {
		name := strings.TrimSpace(snapshot.Name)
		if name == "" || len(snapshot.Suffixes) == 0 {
			return badSnapshot(errors.New("invalid provider"))
		}
		key := normalizeName(name)
		if _, exists := providers[key]; exists {
			return badSnapshot(errors.New("duplicate provider"))
		}
		suffixes := make([]string, 0, len(snapshot.Suffixes))
		seenSuffixes := make(map[string]struct{})
		for _, suffix := range snapshot.Suffixes {
			suffix = normalizeName(suffix)
			if suffix == "" {
				return badSnapshot(errors.New("blank provider suffix"))
			}
			if _, exists := seenSuffixes[suffix]; exists {
				continue
			}
			seenSuffixes[suffix] = struct{}{}
			suffixes = append(suffixes, suffix)
		}
		markers := make([]string, 0, len(snapshot.Markers))
		for _, marker := range snapshot.Markers {
			markers = append(markers, strings.TrimSpace(marker))
		}
		providers[key] = providerState{name: name, suffixes: suffixes, markers: markers}
	}

	suppressed := make(map[string]string, len(state.Suppressed))
	for name, reason := range state.Suppressed {
		name = normalizeName(name)
		reason = strings.TrimSpace(reason)
		if name == "" || reason == "" {
			return badSnapshot(errors.New("invalid suppression"))
		}
		suppressed[name] = reason
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.budget = state.Budget
	a.zones = zones
	a.providers = providers
	a.suppressed = suppressed
	a.lastFindings = make(map[string]Finding)
	return nil
}

const (
	snapshotMagic   = "subdomain-takeover-auditor"
	snapshotVersion = 1
)

type snapshotEnvelope struct {
	Magic    string `json:"magic"`
	Version  int    `json:"version"`
	Payload  []byte `json:"payload"`
	Checksum string `json:"checksum"`
}

type snapshotState struct {
	Budget     Budget             `json:"budget"`
	Zones      []snapshotZone     `json:"zones"`
	Providers  []snapshotProvider `json:"providers"`
	Suppressed map[string]string  `json:"suppressed"`
}

type snapshotZone struct {
	Zone        string   `json:"zone"`
	Records     []Record `json:"records"`
	Resolutions int      `json:"resolutions"`
}

type snapshotProvider struct {
	Name     string   `json:"name"`
	Suffixes []string `json:"suffixes"`
	Markers  []string `json:"markers"`
}

func badSnapshot(err error) error {
	return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
}

func normalizeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimRight(name, ".")
	return strings.ToLower(name)
}

func normalizeType(recordType string) string {
	return strings.ToUpper(strings.TrimSpace(recordType))
}

func validRecordType(recordType string) bool {
	switch recordType {
	case RecordA, RecordAAAA, RecordCNAME, RecordNS:
		return true
	default:
		return false
	}
}

func withinSuffix(name, suffix string) bool {
	return name == suffix || strings.HasSuffix(name, "."+suffix)
}

func zoneRecordCount(zone *zoneState) int {
	count := 0
	for _, records := range zone.records {
		count += len(records)
	}
	return count
}

func parentName(name string) string {
	index := strings.IndexByte(name, '.')
	if index < 0 || index == len(name)-1 {
		return ""
	}
	return name[index+1:]
}

func mergeSources(left, right []string) []string {
	seen := make(map[string]struct{}, len(left)+len(right))
	merged := make([]string, 0, len(left)+len(right))
	for _, source := range append(append([]string(nil), left...), right...) {
		if source == "" {
			continue
		}
		if _, exists := seen[source]; exists {
			continue
		}
		seen[source] = struct{}{}
		merged = append(merged, source)
	}
	sort.Strings(merged)
	return merged
}

func (a *SubdomainTakeoverAuditor) zoneForNameLocked(name string) *zoneState {
	var best *zoneState
	for _, zone := range a.zones {
		if !withinSuffix(name, zone.zone) {
			continue
		}
		if best == nil || len(zone.zone) > len(best.zone) {
			best = zone
		}
	}
	return best
}

func (a *SubdomainTakeoverAuditor) requireZoneLocked(name string) (*zoneState, error) {
	if len(a.zones) == 0 {
		return nil, ErrUnknownZone
	}
	zone := a.zoneForNameLocked(name)
	if zone == nil {
		return nil, ErrUnknownName
	}
	return zone, nil
}

func (a *SubdomainTakeoverAuditor) hasResolutionCapacityLocked(zone *zoneState, count int) bool {
	if count == 0 {
		return true
	}
	if a.budget.MaxResolutions < 0 || count > a.budget.MaxResolutions-zone.resolutions {
		return false
	}
	return true
}

func (a *SubdomainTakeoverAuditor) spendResolutionLocked(zone *zoneState) error {
	if !a.hasResolutionCapacityLocked(zone, 1) {
		return ErrResolutionBudget
	}
	zone.resolutions++
	return nil
}

func (a *SubdomainTakeoverAuditor) recordsForNameLocked(name string) []Record {
	zone := a.zoneForNameLocked(name)
	if zone == nil {
		return nil
	}
	return zone.records[name]
}

func (a *SubdomainTakeoverAuditor) hasAddressLocked(name string) bool {
	for _, record := range a.recordsForNameLocked(name) {
		if record.Type == RecordA || record.Type == RecordAAAA {
			return true
		}
	}
	return false
}

func (a *SubdomainTakeoverAuditor) hasRecordTypeLocked(name, recordType string) bool {
	for _, zone := range a.zones {
		for _, record := range zone.records[name] {
			if record.Type == recordType {
				return true
			}
		}
	}
	return false
}

func firstCname(records []Record) string {
	for _, record := range records {
		if record.Type == RecordCNAME && record.Value != "" {
			return record.Value
		}
	}
	return ""
}

func (a *SubdomainTakeoverAuditor) resolveChainLocked(name string) (Chain, error) {
	hops := []string{name}
	visited := map[string]bool{name: true}
	current := name

	for {
		target := firstCname(a.recordsForNameLocked(current))
		if target == "" {
			break
		}
		if visited[target] {
			return Chain{}, ErrCnameLoop
		}
		if len(hops)-1 >= a.budget.MaxHops {
			return Chain{
				Name:     name,
				Hops:     hops,
				Terminal: current,
				Status:   StatusUncertain,
			}, nil
		}
		visited[target] = true
		hops = append(hops, target)
		current = target
	}

	status := StatusMissing
	if a.hasAddressLocked(current) {
		status = StatusResolved
	}
	return Chain{
		Name:     name,
		Hops:     hops,
		Terminal: current,
		Status:   status,
	}, nil
}

func (a *SubdomainTakeoverAuditor) auditLocked(name string) (Finding, error) {
	if reason, suppressed := a.suppressed[name]; suppressed {
		return a.suppressedFindingLocked(name, reason), nil
	}

	zone, err := a.requireZoneLocked(name)
	if err != nil {
		return Finding{}, err
	}
	if err := a.spendResolutionLocked(zone); err != nil {
		return Finding{}, err
	}
	chain, err := a.resolveChainLocked(name)
	if err != nil {
		return Finding{}, err
	}
	finding := a.classifyLocked(name, chain)
	if finding.Status == StatusDangling {
		finding.Sources = a.allDanglingSourcesLocked(finding)
	}
	a.lastFindings[name] = finding
	return finding, nil
}

func (a *SubdomainTakeoverAuditor) suppressedFindingLocked(name, reason string) Finding {
	finding := Finding{
		Name:    name,
		Status:  StatusSuppressed,
		Target:  name,
		Sources: []string{name},
		Reason:  reason,
	}
	chain, err := a.resolveChainLocked(name)
	if err == nil {
		evidence := a.classifyLocked(name, chain)
		finding.Target = evidence.Target
		finding.Provider = evidence.Provider
	} else if cname := firstCname(a.recordsForNameLocked(name)); cname != "" {
		finding.Target = cname
	}
	return finding
}

func (a *SubdomainTakeoverAuditor) allDanglingSourcesLocked(finding Finding) []string {
	sources := []string{finding.Name}
	for _, name := range a.scanNamesLocked() {
		if _, suppressed := a.suppressed[name]; suppressed {
			continue
		}
		chain, err := a.resolveChainLocked(name)
		if err != nil {
			continue
		}
		candidate := a.classifyLocked(name, chain)
		if candidate.Status == StatusDangling && candidate.Provider == finding.Provider && candidate.Target == finding.Target {
			sources = append(sources, name)
		}
	}
	return mergeSources(sources, nil)
}

func (a *SubdomainTakeoverAuditor) classifyLocked(name string, chain Chain) Finding {
	finding := Finding{
		Name:    name,
		Target:  chain.Terminal,
		Sources: []string{name},
	}

	switch chain.Status {
	case StatusResolved:
		finding.Status = StatusSafe
		finding.Reason = "terminal has an address record"
		if wildcard, ok := a.wildcardEvidenceLocked(chain); ok {
			finding.Reason += "; cname chain traverses in-zone wildcard record " + wildcard
		}
		return finding
	case StatusUncertain:
		finding.Status = StatusUncertain
		finding.Reason = "cname chain exceeded the hop budget"
		return finding
	case StatusMissing:
		// Continue below. A missing terminal can still be explained by a
		// delegation, an in-zone wildcard, or a known provider.
	default:
		finding.Status = StatusUncertain
		finding.Reason = "unrecognized resolution state"
		return finding
	}

	if delegation, ok := a.delegationTargetLocked(chain.Terminal); ok {
		finding.Target = delegation
		if zone, registered := a.zones[delegation]; registered {
			if zoneHasAddress(zone) {
				finding.Status = StatusSafe
				finding.Reason = "NS delegation targets a registered zone with address records"
			} else {
				finding.Status = StatusUncertain
				finding.Reason = "NS delegation targets a registered zone without address records"
			}
		} else {
			finding.Status = StatusDelegated
			finding.Reason = "NS delegation targets an unregistered zone"
		}
		return finding
	}

	if wildcard, ok := a.wildcardEvidenceLocked(chain); ok {
		finding.Status = StatusUncertain
		finding.Reason = "cname chain reaches in-zone wildcard record " + wildcard
		return finding
	}

	if provider, suffix, ok := a.matchProviderLocked(chain.Terminal); ok {
		finding.Status = StatusDangling
		finding.Provider = provider.name
		finding.Target = chain.Terminal
		finding.Reason = fmt.Sprintf("missing terminal matches provider %s suffix %s", provider.name, suffix)
		if len(provider.markers) > 0 {
			finding.Reason += "; markers: " + strings.Join(provider.markers, ",")
		}
		return finding
	}

	finding.Status = StatusUncertain
	finding.Reason = "missing terminal does not match a known provider fingerprint"
	return finding
}

func zoneHasAddress(zone *zoneState) bool {
	for _, records := range zone.records {
		for _, record := range records {
			if record.Type == RecordA || record.Type == RecordAAAA {
				return true
			}
		}
	}
	return false
}

func (a *SubdomainTakeoverAuditor) delegationTargetLocked(name string) (string, bool) {
	if a.hasRecordTypeLocked(name, RecordNS) {
		return name, true
	}

	zone := a.zoneForNameLocked(name)
	if zone == nil {
		return "", false
	}
	current := name
	for {
		parent := parentName(current)
		if parent == "" || parent == current || parent == zone.zone {
			return "", false
		}
		if !withinSuffix(parent, zone.zone) {
			return "", false
		}
		if a.hasRecordTypeLocked(parent, RecordNS) {
			return parent, true
		}
		current = parent
	}
}

func (a *SubdomainTakeoverAuditor) wildcardEvidenceLocked(chain Chain) (string, bool) {
	for _, hop := range chain.Hops {
		if strings.HasPrefix(hop, "*.") {
			return hop, true
		}
	}

	terminal := chain.Terminal
	if len(a.recordsForNameLocked(terminal)) > 0 {
		return "", false
	}
	zone := a.zoneForNameLocked(terminal)
	if zone == nil {
		return "", false
	}

	current := terminal
	for {
		if current != zone.zone {
			candidate := "*." + current
			if len(zone.records[candidate]) > 0 {
				return candidate, true
			}
		}
		if current == zone.zone {
			return "", false
		}
		parent := parentName(current)
		if parent == "" || !withinSuffix(parent, zone.zone) {
			return "", false
		}
		current = parent
	}
}

func (a *SubdomainTakeoverAuditor) matchProviderLocked(name string) (providerState, string, bool) {
	var best providerState
	bestSuffix := ""
	bestKey := ""
	found := false

	for key, provider := range a.providers {
		for _, suffix := range provider.suffixes {
			if !withinSuffix(name, suffix) {
				continue
			}
			if !found || len(suffix) > len(bestSuffix) || (len(suffix) == len(bestSuffix) && key < bestKey) {
				best = provider
				bestSuffix = suffix
				bestKey = key
				found = true
			}
		}
	}
	return best, bestSuffix, found
}

func (a *SubdomainTakeoverAuditor) isKnownNameLocked(name string) bool {
	if _, exists := a.zones[name]; exists {
		return true
	}
	for _, zone := range a.zones {
		if len(zone.records[name]) > 0 {
			return true
		}
	}
	return false
}

func (a *SubdomainTakeoverAuditor) scanNamesLocked() []string {
	names := make(map[string]struct{})
	for _, zone := range a.zones {
		for _, name := range zone.names {
			names[name] = struct{}{}
		}
	}
	for name := range a.suppressed {
		names[name] = struct{}{}
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

func groupFindings(raw []Finding) []Finding {
	findings := make([]Finding, 0, len(raw))
	danglingGroups := make(map[string]int)
	for _, finding := range raw {
		if finding.Status != StatusDangling {
			findings = append(findings, finding)
			continue
		}
		key := finding.Provider + "\x00" + finding.Target
		index, exists := danglingGroups[key]
		if !exists {
			danglingGroups[key] = len(findings)
			findings = append(findings, finding)
			continue
		}
		findings[index].Sources = mergeSources(findings[index].Sources, finding.Sources)
	}

	for index := range findings {
		findings[index].Sources = mergeSources(findings[index].Sources, nil)
		if findings[index].Status == StatusDangling && len(findings[index].Sources) > 0 {
			findings[index].Name = findings[index].Sources[0]
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Name != findings[j].Name {
			return findings[i].Name < findings[j].Name
		}
		if findings[i].Status != findings[j].Status {
			return findings[i].Status < findings[j].Status
		}
		if findings[i].Target != findings[j].Target {
			return findings[i].Target < findings[j].Target
		}
		return strings.Join(findings[i].Sources, "\x00") < strings.Join(findings[j].Sources, "\x00")
	})
	return findings
}
