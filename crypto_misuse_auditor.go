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
	"unicode"
)

const (
	KindNonceReuse    = "nonce_reuse"
	KindShortTag      = "short_tag"
	KindECB           = "ecb_mode"
	KindStaticIV      = "static_iv"
	KindWeakSalt      = "weak_salt"
	KindLowIterations = "low_iterations"
)

const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
)

var (
	ErrUnknownKind       = errors.New("unknown finding kind")
	ErrNegativeThreshold = errors.New("threshold must not be negative")
	ErrBlankKeyID        = errors.New("key id is required")
	ErrBlankFile         = errors.New("file name is required")
	ErrSitesPerKeyLimit  = errors.New("linked site limit reached")
	ErrBadSnapshot       = errors.New("invalid auditor snapshot")
)

const (
	defaultShortTagBits = 96
	defaultSaltBytes    = 16
	defaultIterations   = 100000

	snapshotMagic = "crypto-misuse-auditor/v1"
)

var supportedKinds = map[string]struct{}{
	KindNonceReuse:    {},
	KindShortTag:      {},
	KindECB:           {},
	KindStaticIV:      {},
	KindWeakSalt:      {},
	KindLowIterations: {},
}

var defaultThresholds = map[string]int{
	KindNonceReuse:    0,
	KindShortTag:      defaultShortTagBits,
	KindECB:           0,
	KindStaticIV:      0,
	KindWeakSalt:      defaultSaltBytes,
	KindLowIterations: defaultIterations,
}

type AuditConfig struct {
	MaxSitesPerRound   int
	MaxFindingsPerFile int
	MaxSitesPerKey     int
}

type CallSite struct {
	File       string
	Line       int
	Mode       string
	IV         string
	Nonce      string
	KeyID      string
	TagBits    int
	SaltBytes  int
	Iterations int
}

type Finding struct {
	Kind     string
	Severity string
	File     string
	Line     int
	KeyID    string
	Evidence []string
}

type Report struct {
	Scope      string
	Sites      int
	Findings   int
	Partial    int
	BySeverity map[string]int
}

type Coverage struct {
	Scanned int
	Partial int
	Skipped int
}

type siteRef struct {
	File string
	Line int
}

type siteState struct {
	File    string
	Line    int
	Scanned bool
	Keys    map[string]struct{}
}

type findingState struct {
	ID      string
	Finding Finding
	Files   map[string]struct{}
	Keys    map[string]struct{}
}

type keyState struct {
	Sites  map[siteRef]struct{}
	Nonces map[string]map[siteRef]struct{}
}

type CryptoMisuseAuditor struct {
	mu         sync.RWMutex
	cfg        AuditConfig
	thresholds map[string]int
	sites      map[siteRef]*siteState
	findings   map[string]*findingState
	keys       map[string]*keyState
	skipped    map[siteRef]struct{}
	overflow   map[string]struct{}
}

func NewCryptoMisuseAuditor(cfg AuditConfig) *CryptoMisuseAuditor {
	return &CryptoMisuseAuditor{
		cfg:        cfg,
		thresholds: cloneThresholds(defaultThresholds),
		sites:      make(map[siteRef]*siteState),
		findings:   make(map[string]*findingState),
		keys:       make(map[string]*keyState),
		skipped:    make(map[siteRef]struct{}),
		overflow:   make(map[string]struct{}),
	}
}

func (a *CryptoMisuseAuditor) SetThreshold(kind string, v int) error {
	kind = strings.TrimSpace(kind)
	if _, ok := supportedKinds[kind]; !ok {
		return ErrUnknownKind
	}
	if v < 0 {
		return ErrNegativeThreshold
	}
	a.mu.Lock()
	a.thresholds[kind] = v
	a.mu.Unlock()
	return nil
}

func (a *CryptoMisuseAuditor) Threshold(kind string) int {
	kind = strings.TrimSpace(kind)
	a.mu.RLock()
	value, ok := a.thresholds[kind]
	a.mu.RUnlock()
	if !ok {
		return 0
	}
	return value
}

func (a *CryptoMisuseAuditor) ScanSite(site CallSite) []Finding {
	site.File = strings.TrimSpace(site.File)
	if site.File == "" {
		panic(ErrBlankFile)
	}

	cfg, thresholds := a.roundState()
	candidate := detectSiteFinding(site, thresholds)
	ref := siteRef{File: site.File, Line: site.Line}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.markScannedLocked(ref, site.KeyID)
	delete(a.skipped, ref)
	if candidate == nil {
		return nil
	}

	accepted := a.mergeIncomingFindingsLocked(site.File, []Finding{*candidate}, cfg.MaxFindingsPerFile)
	if len(accepted) == 0 {
		return nil
	}
	return []Finding{copyFinding(accepted[0])}
}

func (a *CryptoMisuseAuditor) ScanFile(path string, sites []CallSite) []Finding {
	path = strings.TrimSpace(path)
	if path == "" {
		panic(ErrBlankFile)
	}

	cfg, thresholds := a.roundState()
	ordered := normalizeFileSites(path, sites)

	maxSites := cfg.MaxSitesPerRound
	if maxSites <= 0 || maxSites > len(ordered) {
		maxSites = len(ordered)
	}
	processed := ordered[:maxSites]
	skipped := ordered[maxSites:]

	incoming := make([]Finding, 0, len(processed))
	for _, site := range processed {
		if finding := detectSiteFinding(site, thresholds); finding != nil {
			incoming = append(incoming, *finding)
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	for _, site := range processed {
		ref := siteRef{File: site.File, Line: site.Line}
		a.markScannedLocked(ref, site.KeyID)
		delete(a.skipped, ref)
	}
	for _, site := range skipped {
		ref := siteRef{File: site.File, Line: site.Line}
		a.touchSiteLocked(ref, site.KeyID, false)
		a.skipped[ref] = struct{}{}
	}

	accepted := a.mergeIncomingFindingsLocked(path, incoming, cfg.MaxFindingsPerFile)
	sort.Slice(accepted, func(i, j int) bool {
		if accepted[i].Line != accepted[j].Line {
			return accepted[i].Line < accepted[j].Line
		}
		if accepted[i].Kind != accepted[j].Kind {
			return accepted[i].Kind < accepted[j].Kind
		}
		return accepted[i].KeyID < accepted[j].KeyID
	})
	if len(accepted) == 0 {
		return nil
	}
	out := make([]Finding, len(accepted))
	for i := range accepted {
		out[i] = copyFinding(accepted[i])
	}
	return out
}

func (a *CryptoMisuseAuditor) LinkKey(keyID string, sites []CallSite) error {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return ErrBlankKeyID
	}

	normalized := normalizeKeySites(keyID, sites)
	for _, site := range normalized {
		if site.File == "" {
			return ErrBlankFile
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	existing := a.keys[keyID]
	added := make([]CallSite, 0, len(normalized))
	newRefs := make(map[siteRef]struct{})
	for _, site := range normalized {
		ref := siteRef{File: site.File, Line: site.Line}
		if existing != nil {
			if _, ok := existing.Sites[ref]; ok {
				continue
			}
		}
		if _, ok := newRefs[ref]; ok {
			continue
		}
		newRefs[ref] = struct{}{}
		added = append(added, site)
	}

	count := len(added)
	if existing != nil {
		count += len(existing.Sites)
	}
	if a.cfg.MaxSitesPerKey > 0 && count > a.cfg.MaxSitesPerKey {
		return ErrSitesPerKeyLimit
	}

	if existing == nil {
		existing = &keyState{
			Sites:  make(map[siteRef]struct{}),
			Nonces: make(map[string]map[siteRef]struct{}),
		}
		a.keys[keyID] = existing
	}
	if existing.Nonces == nil {
		existing.Nonces = make(map[string]map[siteRef]struct{})
	}

	touchedNonces := make(map[string]struct{})
	for _, site := range added {
		ref := siteRef{File: site.File, Line: site.Line}
		existing.Sites[ref] = struct{}{}
		a.touchSiteLocked(ref, keyID, false)

		nonce := strings.TrimSpace(site.Nonce)
		if nonce == "" {
			continue
		}
		group := existing.Nonces[nonce]
		if group == nil {
			group = make(map[siteRef]struct{})
			existing.Nonces[nonce] = group
		}
		group[ref] = struct{}{}
		touchedNonces[nonce] = struct{}{}
	}

	for nonce := range touchedNonces {
		a.refreshNonceFindingLocked(keyID, nonce, existing.Nonces[nonce])
	}
	return nil
}

func (a *CryptoMisuseAuditor) LinkedSites(keyID string) []string {
	keyID = strings.TrimSpace(keyID)
	a.mu.RLock()
	state := a.keys[keyID]
	if state == nil {
		a.mu.RUnlock()
		return nil
	}
	refs := make([]siteRef, 0, len(state.Sites))
	for ref := range state.Sites {
		refs = append(refs, ref)
	}
	a.mu.RUnlock()

	sortSiteRefs(refs)
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = formatSiteRef(ref)
	}
	return out
}

func (a *CryptoMisuseAuditor) Dedupe(findings []Finding) []Finding {
	return dedupeFindings(findings)
}

func (a *CryptoMisuseAuditor) Report(scope string) Report {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.reportLocked(scope)
}

func (a *CryptoMisuseAuditor) Coverage() Coverage {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.coverageLocked()
}

func (a *CryptoMisuseAuditor) Snapshot() ([]byte, error) {
	a.mu.RLock()
	state := a.snapshotLocked()
	a.mu.RUnlock()

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  payload,
	}
	return json.Marshal(envelope)
}

func (a *CryptoMisuseAuditor) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Checksum == "" || len(envelope.Payload) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if !strings.EqualFold(envelope.Checksum, hex.EncodeToString(sum[:])) {
		return ErrBadSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(envelope.Payload, &state); err != nil {
		return ErrBadSnapshot
	}
	restored, err := restoreSnapshotState(state)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	a.cfg = restored.cfg
	a.thresholds = restored.thresholds
	a.sites = restored.sites
	a.findings = restored.findings
	a.keys = restored.keys
	a.skipped = restored.skipped
	a.overflow = restored.overflow
	a.mu.Unlock()
	return nil
}

func (a *CryptoMisuseAuditor) roundState() (AuditConfig, map[string]int) {
	a.mu.RLock()
	cfg := a.cfg
	thresholds := cloneThresholds(a.thresholds)
	a.mu.RUnlock()
	return cfg, thresholds
}

func (a *CryptoMisuseAuditor) touchSiteLocked(ref siteRef, keyID string, scanned bool) {
	state := a.sites[ref]
	if state == nil {
		state = &siteState{
			File: ref.File,
			Line: ref.Line,
			Keys: make(map[string]struct{}),
		}
		a.sites[ref] = state
	}
	if state.Keys == nil {
		state.Keys = make(map[string]struct{})
	}
	if scanned {
		state.Scanned = true
	}
	keyID = strings.TrimSpace(keyID)
	if keyID != "" {
		state.Keys[keyID] = struct{}{}
	}
}

func (a *CryptoMisuseAuditor) markScannedLocked(ref siteRef, keyID string) {
	a.touchSiteLocked(ref, keyID, true)
}

func (a *CryptoMisuseAuditor) mergeIncomingFindingsLocked(path string, incoming []Finding, maxFindings int) []Finding {
	if len(incoming) == 0 {
		return nil
	}

	deduped := make([]Finding, 0, len(incoming))
	byID := make(map[string]Finding)
	for _, finding := range incoming {
		finding.File = path
		id := scanFindingID(finding.Kind, finding.File)
		if previous, ok := byID[id]; ok {
			merged := mergeFinding(previous, finding)
			byID[id] = merged
			continue
		}
		finding = copyFinding(finding)
		sortEvidence(finding.Evidence)
		byID[id] = finding
	}
	for _, finding := range byID {
		deduped = append(deduped, finding)
	}
	sort.Slice(deduped, func(i, j int) bool {
		r1, r2 := severityRank(deduped[i].Severity), severityRank(deduped[j].Severity)
		if r1 != r2 {
			return r1 > r2
		}
		if kindRank(deduped[i].Kind) != kindRank(deduped[j].Kind) {
			return kindRank(deduped[i].Kind) < kindRank(deduped[j].Kind)
		}
		if deduped[i].Line != deduped[j].Line {
			return deduped[i].Line < deduped[j].Line
		}
		return deduped[i].KeyID < deduped[j].KeyID
	})

	accepted := make([]Finding, 0, len(deduped))
	for _, finding := range deduped {
		id := scanFindingID(finding.Kind, finding.File)
		if record, ok := a.findings[id]; ok {
			mergeFindingState(record, finding)
			accepted = append(accepted, record.Finding)
			continue
		}
		if maxFindings > 0 && a.findingCountForFileLocked(path) >= maxFindings {
			a.overflow[path] = struct{}{}
			continue
		}

		record := &findingState{
			ID:      id,
			Finding: copyFinding(finding),
			Files:   make(map[string]struct{}),
			Keys:    make(map[string]struct{}),
		}
		record.Files[path] = struct{}{}
		if keyID := strings.TrimSpace(finding.KeyID); keyID != "" {
			record.Keys[keyID] = struct{}{}
		}
		a.findings[id] = record
		accepted = append(accepted, record.Finding)
	}
	return accepted
}

func (a *CryptoMisuseAuditor) findingCountForFileLocked(path string) int {
	count := 0
	for _, record := range a.findings {
		if record.Finding.File == path {
			count++
		}
	}
	return count
}

func (a *CryptoMisuseAuditor) refreshNonceFindingLocked(keyID, nonce string, group map[siteRef]struct{}) {
	if len(group) < 2 {
		return
	}
	refs := make([]siteRef, 0, len(group))
	for ref := range group {
		refs = append(refs, ref)
	}
	sortSiteRefs(refs)
	first := refs[0]

	evidence := make([]string, 0, len(refs)+1)
	evidence = append(evidence, "nonce="+nonce)
	for _, ref := range refs {
		evidence = append(evidence, "site="+formatSiteRef(ref))
	}
	sortEvidence(evidence)
	finding := Finding{
		Kind:     KindNonceReuse,
		Severity: SeverityCritical,
		File:     first.File,
		Line:     first.Line,
		KeyID:    keyID,
		Evidence: evidence,
	}
	id := nonceFindingID(keyID, nonce)

	record := a.findings[id]
	if record == nil {
		record = &findingState{
			ID:      id,
			Finding: copyFinding(finding),
			Files:   make(map[string]struct{}),
			Keys:    make(map[string]struct{}),
		}
		a.findings[id] = record
	} else {
		mergeFindingState(record, finding)
	}
	record.Keys[keyID] = struct{}{}
	for _, ref := range refs {
		record.Files[ref.File] = struct{}{}
	}
}

func (a *CryptoMisuseAuditor) reportLocked(scope string) Report {
	trimmed := strings.TrimSpace(scope)
	report := Report{
		Scope:      scope,
		BySeverity: map[string]int{SeverityCritical: 0, SeverityHigh: 0, SeverityMedium: 0},
	}

	for _, site := range a.sites {
		if siteMatchesScope(site, trimmed) {
			report.Sites++
		}
	}
	for _, record := range a.findings {
		if !findingMatchesScope(record, trimmed) {
			continue
		}
		report.Findings++
		report.BySeverity[record.Finding.Severity]++
	}
	report.Partial = a.partialCountForScopeLocked(trimmed)
	return report
}

func (a *CryptoMisuseAuditor) coverageLocked() Coverage {
	scanned := 0
	for _, site := range a.sites {
		if site.Scanned {
			scanned++
		}
	}
	return Coverage{
		Scanned: scanned,
		Partial: len(a.partialFilesLocked()),
		Skipped: len(a.skipped),
	}
}

func (a *CryptoMisuseAuditor) partialFilesLocked() map[string]struct{} {
	files := make(map[string]struct{})
	for ref := range a.skipped {
		files[ref.File] = struct{}{}
	}
	for file := range a.overflow {
		files[file] = struct{}{}
	}
	return files
}

func (a *CryptoMisuseAuditor) partialCountForScopeLocked(scope string) int {
	files := a.partialFilesLocked()
	if scope == "" {
		return len(files)
	}
	count := 0
	for file := range files {
		if scopeMatchesFile(scope, file) || a.fileHasKeyLocked(file, scope) {
			count++
		}
	}
	return count
}

func (a *CryptoMisuseAuditor) fileHasKeyLocked(file, keyID string) bool {
	for _, site := range a.sites {
		if site.File != file {
			continue
		}
		if _, ok := site.Keys[keyID]; ok {
			return true
		}
	}
	for _, record := range a.findings {
		if _, ok := record.Keys[keyID]; !ok {
			continue
		}
		if _, ok := record.Files[file]; ok {
			return true
		}
	}
	return false
}

type misuseCandidate struct {
	Kind     string
	Severity string
	Evidence []string
}

func detectSiteFinding(site CallSite, thresholds map[string]int) *Finding {
	candidates := make([]misuseCandidate, 0, 5)

	if modeHasToken(site.Mode, "ECB") {
		candidates = append(candidates, misuseCandidate{
			Kind:     KindECB,
			Severity: SeverityCritical,
			Evidence: []string{"mode=" + site.Mode},
		})
	}

	tagThreshold := thresholdValue(thresholds, KindShortTag)
	if site.TagBits > 0 && tagThreshold > 0 && site.TagBits < tagThreshold {
		candidates = append(candidates, misuseCandidate{
			Kind:     KindShortTag,
			Severity: SeverityHigh,
			Evidence: []string{fmt.Sprintf("tag_bits=%d", site.TagBits)},
		})
	}

	if isStaticIV(site.IV) {
		candidates = append(candidates, misuseCandidate{
			Kind:     KindStaticIV,
			Severity: SeverityHigh,
			Evidence: []string{"iv=" + site.IV},
		})
	}

	saltThreshold := thresholdValue(thresholds, KindWeakSalt)
	if saltThreshold > 0 && (site.SaltBytes > 0 && site.SaltBytes < saltThreshold || site.SaltBytes == 0 && isKDFMode(site.Mode)) {
		candidates = append(candidates, misuseCandidate{
			Kind:     KindWeakSalt,
			Severity: SeverityMedium,
			Evidence: []string{fmt.Sprintf("salt_bytes=%d", site.SaltBytes)},
		})
	}

	iterationThreshold := thresholdValue(thresholds, KindLowIterations)
	if iterationThreshold > 0 && (site.Iterations > 0 && site.Iterations < iterationThreshold || site.Iterations == 0 && isKDFMode(site.Mode)) {
		candidates = append(candidates, misuseCandidate{
			Kind:     KindLowIterations,
			Severity: SeverityHigh,
			Evidence: []string{fmt.Sprintf("iterations=%d", site.Iterations)},
		})
	}

	if len(candidates) == 0 {
		return nil
	}
	selected := candidates[0]
	for _, candidate := range candidates[1:] {
		if severityRank(candidate.Severity) > severityRank(selected.Severity) ||
			severityRank(candidate.Severity) == severityRank(selected.Severity) && kindRank(candidate.Kind) < kindRank(selected.Kind) {
			selected = candidate
		}
	}

	evidence := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		evidence = append(evidence, candidate.Evidence...)
	}
	sortEvidence(evidence)
	return &Finding{
		Kind:     selected.Kind,
		Severity: selected.Severity,
		File:     site.File,
		Line:     site.Line,
		KeyID:    strings.TrimSpace(site.KeyID),
		Evidence: evidence,
	}
}

func normalizeFileSites(path string, sites []CallSite) []CallSite {
	ordered := make([]CallSite, len(sites))
	for i, site := range sites {
		site.File = path
		ordered[i] = site
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Line != ordered[j].Line {
			return ordered[i].Line < ordered[j].Line
		}
		if ordered[i].Mode != ordered[j].Mode {
			return ordered[i].Mode < ordered[j].Mode
		}
		if ordered[i].IV != ordered[j].IV {
			return ordered[i].IV < ordered[j].IV
		}
		if ordered[i].Nonce != ordered[j].Nonce {
			return ordered[i].Nonce < ordered[j].Nonce
		}
		if ordered[i].KeyID != ordered[j].KeyID {
			return ordered[i].KeyID < ordered[j].KeyID
		}
		if ordered[i].TagBits != ordered[j].TagBits {
			return ordered[i].TagBits < ordered[j].TagBits
		}
		if ordered[i].SaltBytes != ordered[j].SaltBytes {
			return ordered[i].SaltBytes < ordered[j].SaltBytes
		}
		return ordered[i].Iterations < ordered[j].Iterations
	})

	unique := ordered[:0]
	seen := make(map[siteRef]struct{})
	for _, site := range ordered {
		ref := siteRef{File: site.File, Line: site.Line}
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		unique = append(unique, site)
	}
	return unique
}

func normalizeKeySites(keyID string, sites []CallSite) []CallSite {
	normalized := make([]CallSite, len(sites))
	for i, site := range sites {
		site.File = strings.TrimSpace(site.File)
		site.KeyID = keyID
		normalized[i] = site
	}
	sort.SliceStable(normalized, func(i, j int) bool {
		if normalized[i].File != normalized[j].File {
			return normalized[i].File < normalized[j].File
		}
		if normalized[i].Line != normalized[j].Line {
			return normalized[i].Line < normalized[j].Line
		}
		if normalized[i].Nonce != normalized[j].Nonce {
			return normalized[i].Nonce < normalized[j].Nonce
		}
		if normalized[i].Mode != normalized[j].Mode {
			return normalized[i].Mode < normalized[j].Mode
		}
		if normalized[i].IV != normalized[j].IV {
			return normalized[i].IV < normalized[j].IV
		}
		return normalized[i].KeyID < normalized[j].KeyID
	})
	return normalized
}

func dedupeFindings(findings []Finding) []Finding {
	if len(findings) == 0 {
		return nil
	}
	byID := make(map[string]Finding)
	for _, finding := range findings {
		id := scanFindingID(finding.Kind, finding.File)
		if previous, ok := byID[id]; ok {
			byID[id] = mergeFinding(previous, finding)
			continue
		}
		finding = copyFinding(finding)
		sortEvidence(finding.Evidence)
		byID[id] = finding
	}
	out := make([]Finding, 0, len(byID))
	for _, finding := range byID {
		out = append(out, finding)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].KeyID < out[j].KeyID
	})
	return out
}

func mergeFinding(left, right Finding) Finding {
	merged := copyFinding(left)
	if merged.File == "" {
		merged.File = right.File
	}
	if right.Line < merged.Line || merged.Line == 0 {
		merged.Line = right.Line
	}
	if severityRank(right.Severity) > severityRank(merged.Severity) {
		merged.Severity = right.Severity
	}
	if merged.KeyID == "" || right.KeyID != "" && right.KeyID < merged.KeyID {
		merged.KeyID = right.KeyID
	}
	merged.Evidence = mergeEvidence(merged.Evidence, right.Evidence)
	return merged
}

func mergeFindingState(record *findingState, incoming Finding) {
	record.Finding = mergeFinding(record.Finding, incoming)
	record.Files[incoming.File] = struct{}{}
	if keyID := strings.TrimSpace(incoming.KeyID); keyID != "" {
		record.Keys[keyID] = struct{}{}
	}
}

func mergeEvidence(left, right []string) []string {
	seen := make(map[string]struct{}, len(left)+len(right))
	out := make([]string, 0, len(left)+len(right))
	for _, value := range left {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	for _, value := range right {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func sortEvidence(evidence []string) {
	if len(evidence) == 0 {
		return
	}
	unique := mergeEvidence(evidence, nil)
	copy(evidence[:len(unique)], unique)
	if len(unique) < len(evidence) {
		evidence = evidence[:len(unique)]
	}
	sort.Strings(evidence)
}

func copyFinding(finding Finding) Finding {
	out := finding
	if finding.Evidence != nil {
		out.Evidence = append([]string(nil), finding.Evidence...)
	}
	return out
}

func thresholdValue(thresholds map[string]int, kind string) int {
	if value, ok := thresholds[kind]; ok {
		return value
	}
	return defaultThresholds[kind]
}

func cloneThresholds(source map[string]int) map[string]int {
	clone := make(map[string]int, len(source))
	for kind, value := range source {
		clone[kind] = value
	}
	return clone
}

func severityRank(severity string) int {
	switch severity {
	case SeverityCritical:
		return 3
	case SeverityHigh:
		return 2
	case SeverityMedium:
		return 1
	default:
		return 0
	}
}

func kindRank(kind string) int {
	switch kind {
	case KindECB:
		return 1
	case KindNonceReuse:
		return 2
	case KindShortTag:
		return 3
	case KindStaticIV:
		return 4
	case KindLowIterations:
		return 5
	case KindWeakSalt:
		return 6
	default:
		return 99
	}
}

func isStaticIV(iv string) bool {
	iv = strings.TrimSpace(iv)
	if iv == "" {
		return false
	}
	runes := []rune(iv)
	first := runes[0]
	for _, r := range runes[1:] {
		if r != first {
			return false
		}
	}
	return true
}

func isKDFMode(mode string) bool {
	for _, token := range modeTokens(mode) {
		switch token {
		case "PBKDF2", "SCRYPT", "BCRYPT", "ARGON2", "ARGON2ID", "YESCRYPT", "KDF", "HKDF":
			return true
		}
	}
	return false
}

func modeHasToken(mode, wanted string) bool {
	for _, token := range modeTokens(mode) {
		if token == wanted {
			return true
		}
	}
	return false
}

func modeTokens(mode string) []string {
	fields := strings.FieldsFunc(mode, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		out = append(out, strings.ToUpper(field))
	}
	return out
}

func scanFindingID(kind, file string) string {
	return "scan\x00" + kind + "\x00" + file
}

func nonceFindingID(keyID, nonce string) string {
	return "nonce\x00" + keyID + "\x00" + nonce
}

func formatSiteRef(ref siteRef) string {
	return fmt.Sprintf("%s:%d", ref.File, ref.Line)
}

func sortSiteRefs(refs []siteRef) {
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].File != refs[j].File {
			return refs[i].File < refs[j].File
		}
		return refs[i].Line < refs[j].Line
	})
}

func siteMatchesScope(site *siteState, scope string) bool {
	if scope == "" {
		return true
	}
	if scopeMatchesFile(scope, site.File) {
		return true
	}
	_, ok := site.Keys[scope]
	return ok
}

func findingMatchesScope(record *findingState, scope string) bool {
	if scope == "" {
		return true
	}
	if _, ok := record.Keys[scope]; ok {
		return true
	}
	if scopeMatchesFile(scope, record.Finding.File) {
		return true
	}
	for file := range record.Files {
		if scopeMatchesFile(scope, file) {
			return true
		}
	}
	return false
}

func scopeMatchesFile(scope, file string) bool {
	if scope == "" {
		return false
	}
	if scope == file {
		return true
	}
	base := strings.TrimRight(scope, "/")
	return base != "" && strings.HasPrefix(file, base+"/")
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type snapshotState struct {
	Config     AuditConfig       `json:"config"`
	Thresholds map[string]int    `json:"thresholds"`
	Sites      []snapshotSite    `json:"sites"`
	Findings   []snapshotFinding `json:"findings"`
	Keys       []snapshotKey     `json:"keys"`
	Skipped    []snapshotSiteRef `json:"skipped"`
	Overflow   []string          `json:"overflow"`
}

type snapshotSite struct {
	File    string   `json:"file"`
	Line    int      `json:"line"`
	Scanned bool     `json:"scanned"`
	Keys    []string `json:"keys"`
}

type snapshotFinding struct {
	ID      string   `json:"id"`
	Finding Finding  `json:"finding"`
	Files   []string `json:"files"`
	Keys    []string `json:"keys"`
}

type snapshotKey struct {
	ID     string                       `json:"id"`
	Sites  []snapshotSiteRef            `json:"sites"`
	Nonces map[string][]snapshotSiteRef `json:"nonces"`
}

type snapshotSiteRef struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

type restoredAuditor struct {
	cfg        AuditConfig
	thresholds map[string]int
	sites      map[siteRef]*siteState
	findings   map[string]*findingState
	keys       map[string]*keyState
	skipped    map[siteRef]struct{}
	overflow   map[string]struct{}
}

func (a *CryptoMisuseAuditor) snapshotLocked() snapshotState {
	state := snapshotState{
		Config:     a.cfg,
		Thresholds: cloneThresholds(a.thresholds),
		Sites:      make([]snapshotSite, 0, len(a.sites)),
		Findings:   make([]snapshotFinding, 0, len(a.findings)),
		Keys:       make([]snapshotKey, 0, len(a.keys)),
		Skipped:    make([]snapshotSiteRef, 0, len(a.skipped)),
		Overflow:   make([]string, 0, len(a.overflow)),
	}
	for ref, site := range a.sites {
		keys := make([]string, 0, len(site.Keys))
		for keyID := range site.Keys {
			keys = append(keys, keyID)
		}
		sort.Strings(keys)
		state.Sites = append(state.Sites, snapshotSite{
			File:    ref.File,
			Line:    ref.Line,
			Scanned: site.Scanned,
			Keys:    keys,
		})
	}
	sort.Slice(state.Sites, func(i, j int) bool {
		if state.Sites[i].File != state.Sites[j].File {
			return state.Sites[i].File < state.Sites[j].File
		}
		return state.Sites[i].Line < state.Sites[j].Line
	})
	for _, record := range a.findings {
		files := make([]string, 0, len(record.Files))
		for file := range record.Files {
			files = append(files, file)
		}
		sort.Strings(files)
		keys := make([]string, 0, len(record.Keys))
		for keyID := range record.Keys {
			keys = append(keys, keyID)
		}
		sort.Strings(keys)
		state.Findings = append(state.Findings, snapshotFinding{
			ID:      record.ID,
			Finding: copyFinding(record.Finding),
			Files:   files,
			Keys:    keys,
		})
	}
	sort.Slice(state.Findings, func(i, j int) bool {
		return state.Findings[i].ID < state.Findings[j].ID
	})
	for keyID, key := range a.keys {
		refs := make([]siteRef, 0, len(key.Sites))
		for ref := range key.Sites {
			refs = append(refs, ref)
		}
		sortSiteRefs(refs)
		nonces := make(map[string][]snapshotSiteRef, len(key.Nonces))
		for nonce, group := range key.Nonces {
			groupRefs := make([]siteRef, 0, len(group))
			for ref := range group {
				groupRefs = append(groupRefs, ref)
			}
			sortSiteRefs(groupRefs)
			nonces[nonce] = snapshotSiteRefs(groupRefs)
		}
		state.Keys = append(state.Keys, snapshotKey{
			ID:     keyID,
			Sites:  snapshotSiteRefs(refs),
			Nonces: nonces,
		})
	}
	sort.Slice(state.Keys, func(i, j int) bool {
		return state.Keys[i].ID < state.Keys[j].ID
	})
	for ref := range a.skipped {
		state.Skipped = append(state.Skipped, snapshotSiteRef{File: ref.File, Line: ref.Line})
	}
	sort.Slice(state.Skipped, func(i, j int) bool {
		if state.Skipped[i].File != state.Skipped[j].File {
			return state.Skipped[i].File < state.Skipped[j].File
		}
		return state.Skipped[i].Line < state.Skipped[j].Line
	})
	for file := range a.overflow {
		state.Overflow = append(state.Overflow, file)
	}
	sort.Strings(state.Overflow)
	return state
}

func restoreSnapshotState(state snapshotState) (*restoredAuditor, error) {
	for kind, value := range state.Thresholds {
		if _, ok := supportedKinds[kind]; !ok || value < 0 {
			return nil, ErrBadSnapshot
		}
	}
	thresholds := cloneThresholds(defaultThresholds)
	for kind, value := range state.Thresholds {
		thresholds[kind] = value
	}

	restored := &restoredAuditor{
		cfg:        state.Config,
		thresholds: thresholds,
		sites:      make(map[siteRef]*siteState, len(state.Sites)),
		findings:   make(map[string]*findingState, len(state.Findings)),
		keys:       make(map[string]*keyState, len(state.Keys)),
		skipped:    make(map[siteRef]struct{}, len(state.Skipped)),
		overflow:   make(map[string]struct{}, len(state.Overflow)),
	}
	for _, site := range state.Sites {
		ref := siteRef{File: site.File, Line: site.Line}
		keys := make(map[string]struct{}, len(site.Keys))
		for _, keyID := range site.Keys {
			keys[keyID] = struct{}{}
		}
		restored.sites[ref] = &siteState{
			File:    site.File,
			Line:    site.Line,
			Scanned: site.Scanned,
			Keys:    keys,
		}
	}
	for _, item := range state.Findings {
		if item.ID == "" || item.Finding.Kind == "" || item.Finding.File == "" {
			return nil, ErrBadSnapshot
		}
		if _, ok := supportedKinds[item.Finding.Kind]; !ok {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.findings[item.ID]; exists {
			return nil, ErrBadSnapshot
		}
		files := make(map[string]struct{}, len(item.Files))
		for _, file := range item.Files {
			files[file] = struct{}{}
		}
		keys := make(map[string]struct{}, len(item.Keys))
		for _, keyID := range item.Keys {
			keys[keyID] = struct{}{}
		}
		restored.findings[item.ID] = &findingState{
			ID:      item.ID,
			Finding: copyFinding(item.Finding),
			Files:   files,
			Keys:    keys,
		}
	}
	for _, key := range state.Keys {
		if key.ID == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.keys[key.ID]; exists {
			return nil, ErrBadSnapshot
		}
		sites := make(map[siteRef]struct{}, len(key.Sites))
		for _, ref := range key.Sites {
			sites[siteRef{File: ref.File, Line: ref.Line}] = struct{}{}
		}
		nonces := make(map[string]map[siteRef]struct{}, len(key.Nonces))
		for nonce, refs := range key.Nonces {
			if nonce == "" {
				return nil, ErrBadSnapshot
			}
			group := make(map[siteRef]struct{}, len(refs))
			for _, ref := range refs {
				siteRefValue := siteRef{File: ref.File, Line: ref.Line}
				group[siteRefValue] = struct{}{}
				sites[siteRefValue] = struct{}{}
			}
			nonces[nonce] = group
		}
		restored.keys[key.ID] = &keyState{Sites: sites, Nonces: nonces}
	}
	for _, ref := range state.Skipped {
		if ref.File == "" {
			return nil, ErrBadSnapshot
		}
		restored.skipped[siteRef{File: ref.File, Line: ref.Line}] = struct{}{}
	}
	for _, file := range state.Overflow {
		if file == "" {
			return nil, ErrBadSnapshot
		}
		restored.overflow[file] = struct{}{}
	}
	return restored, nil
}

func snapshotSiteRefs(refs []siteRef) []snapshotSiteRef {
	out := make([]snapshotSiteRef, len(refs))
	for i, ref := range refs {
		out[i] = snapshotSiteRef{File: ref.File, Line: ref.Line}
	}
	return out
}
