package task

import (
	"bytes"
	"container/heap"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrEmptyURL          = errors.New("url is required")
	ErrUnsupportedScheme = errors.New("scheme is not supported")
	ErrMissingHost       = errors.New("url has no host")
	ErrQueueFull         = errors.New("pending queue is full")
	ErrHostQuota         = errors.New("host quota reached")
	ErrAliasCycle        = errors.New("alias cycle detected")
	ErrInvalidRules      = errors.New("invalid canonical rules")
	ErrInvalidQuota      = errors.New("quota must be positive")
	ErrBlankHost         = errors.New("host is required")
	ErrBadSnapshot       = errors.New("invalid deduper snapshot")
)

// Rules 控制归一化口径。
type Rules struct {
	TrackingParams []string
	KeepFragment   bool
	MaxAliasDepth  int
}

// Config 是入队与摘要的静态配置。
type Config struct {
	Rules        Rules
	MaxQueue     int
	DefaultQuota int
}

// Canonical 是一条归一化结果。
type Canonical struct {
	Scheme   string
	Host     string
	Path     string
	Query    string
	Fragment string
	Text     string
}

// Stats 是去重队列的计数快照。
type Stats struct {
	Queued     int
	Dequeued   int
	Distinct   int
	Duplicates int
	Aliases    int
	Hosts      int
}

type pendingEntry struct {
	text        string
	fingerprint string
	priority    int
	host        string
	index       int
}

type pendingHeap []*pendingEntry

func (h pendingHeap) Len() int { return len(h) }

func (h pendingHeap) Less(i, j int) bool {
	if h[i].priority != h[j].priority {
		return h[i].priority > h[j].priority
	}
	return h[i].fingerprint < h[j].fingerprint
}

func (h pendingHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}

func (h *pendingHeap) Push(x any) {
	entry := x.(*pendingEntry)
	entry.index = len(*h)
	*h = append(*h, entry)
}

func (h *pendingHeap) Pop() any {
	old := *h
	n := len(old)
	entry := old[n-1]
	old[n-1] = nil
	entry.index = -1
	*h = old[:n-1]
	return entry
}

type UrlCanonicalDeduper struct {
	mu sync.Mutex

	cfg Config

	pending   pendingHeap
	entries   map[string]*pendingEntry
	finished  map[string]struct{}
	aliases   map[string]string
	hostQuota map[string]int
	hostCount map[string]int
	duplicate int
}

func NewUrlCanonicalDeduper(cfg Config) *UrlCanonicalDeduper {
	cfg.Rules = cloneRules(cfg.Rules)
	return &UrlCanonicalDeduper{
		cfg:       cfg,
		entries:   make(map[string]*pendingEntry),
		finished:  make(map[string]struct{}),
		aliases:   make(map[string]string),
		hostQuota: make(map[string]int),
		hostCount: make(map[string]int),
	}
}

func (d *UrlCanonicalDeduper) Canonical(raw string) (Canonical, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	result, err := canonicalize(raw, d.cfg.Rules)
	return result.Canonical, err
}

func (d *UrlCanonicalDeduper) Fingerprint(raw string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	result, err := canonicalize(raw, d.cfg.Rules)
	if err != nil {
		return "", err
	}
	return fingerprintText(result.Text), nil
}

func (d *UrlCanonicalDeduper) Add(raw string, priority int) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensureStateLocked()

	result, err := canonicalize(raw, d.cfg.Rules)
	if err != nil {
		return false, err
	}
	fingerprint := fingerprintText(result.Text)

	if entry, ok := d.entries[fingerprint]; ok {
		if priority > entry.priority {
			entry.priority = priority
			heap.Fix(&d.pending, entry.index)
			return true, nil
		}
		d.duplicate++
		return false, nil
	}
	if _, ok := d.finished[fingerprint]; ok {
		d.duplicate++
		return false, nil
	}

	if len(d.pending) >= d.cfg.MaxQueue {
		return false, ErrQueueFull
	}
	if d.hostCount[result.HostKey] >= d.quotaForHost(result.HostKey) {
		return false, ErrHostQuota
	}

	entry := &pendingEntry{
		text:        result.Text,
		fingerprint: fingerprint,
		priority:    priority,
		host:        result.HostKey,
		index:       -1,
	}
	heap.Push(&d.pending, entry)
	d.entries[fingerprint] = entry
	d.hostCount[result.HostKey]++
	return true, nil
}

func (d *UrlCanonicalDeduper) Alias(from, to string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensureStateLocked()

	fromCanonical, err := canonicalize(from, d.cfg.Rules)
	if err != nil {
		return err
	}
	toCanonical, err := canonicalize(to, d.cfg.Rules)
	if err != nil {
		return err
	}
	if fromCanonical.Text == toCanonical.Text || aliasWouldCycle(fromCanonical.Text, toCanonical.Text, d.aliases) {
		return ErrAliasCycle
	}
	d.aliases[fromCanonical.Text] = toCanonical.Text
	return nil
}

func (d *UrlCanonicalDeduper) Resolve(raw string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	result, err := canonicalize(raw, d.cfg.Rules)
	if err != nil {
		return "", err
	}
	start := result.Text
	current := start
	visited := make(map[string]struct{})
	hops := 0

	for {
		if _, ok := visited[current]; ok {
			return "", ErrAliasCycle
		}
		visited[current] = struct{}{}

		next, ok := d.aliases[current]
		if !ok {
			return current, nil
		}
		hops++
		if hops > d.cfg.Rules.MaxAliasDepth {
			return start, nil
		}
		current = next
	}
}

func (d *UrlCanonicalDeduper) Next(budget int) []string {
	d.mu.Lock()
	defer d.mu.Unlock()

	if budget <= 0 || len(d.pending) == 0 {
		return nil
	}
	if budget > len(d.pending) {
		budget = len(d.pending)
	}
	out := make([]string, 0, budget)
	for range budget {
		entry := heap.Pop(&d.pending).(*pendingEntry)
		delete(d.entries, entry.fingerprint)
		d.finished[entry.fingerprint] = struct{}{}
		d.hostCount[entry.host]--
		if d.hostCount[entry.host] == 0 {
			delete(d.hostCount, entry.host)
		}
		out = append(out, entry.text)
	}
	return out
}

func (d *UrlCanonicalDeduper) SetRules(r Rules) error {
	if !validRules(r) {
		return ErrInvalidRules
	}
	r = cloneRules(r)

	d.mu.Lock()
	d.cfg.Rules = r
	d.mu.Unlock()
	return nil
}

func (d *UrlCanonicalDeduper) SetHostQuota(host string, n int) error {
	if n <= 0 {
		return ErrInvalidQuota
	}
	normalized, err := normalizeQuotaHost(host)
	if err != nil {
		return err
	}

	d.mu.Lock()
	d.ensureStateLocked()
	d.hostQuota[normalized] = n
	d.mu.Unlock()
	return nil
}

func (d *UrlCanonicalDeduper) Stats() Stats {
	d.mu.Lock()
	defer d.mu.Unlock()
	return Stats{
		Queued:     len(d.pending),
		Dequeued:   len(d.finished),
		Distinct:   len(d.entries) + len(d.finished),
		Duplicates: d.duplicate,
		Aliases:    len(d.aliases),
		Hosts:      len(d.hostCount),
	}
}

const snapshotVersion = 1

type snapshotPending struct {
	Text        string `json:"text"`
	Fingerprint string `json:"fingerprint"`
	Priority    int    `json:"priority"`
	Host        string `json:"host"`
}

type deduperSnapshot struct {
	Version    int               `json:"version"`
	Checksum   string            `json:"checksum"`
	Config     Config            `json:"config"`
	Pending    []snapshotPending `json:"pending"`
	Dequeued   []string          `json:"dequeued"`
	Aliases    map[string]string `json:"aliases"`
	HostQuotas map[string]int    `json:"host_quotas"`
	Duplicates int               `json:"duplicates"`
}

func (d *UrlCanonicalDeduper) Snapshot() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	snapshot := deduperSnapshot{
		Version:    snapshotVersion,
		Config:     cloneConfig(d.cfg),
		Pending:    make([]snapshotPending, 0, len(d.pending)),
		Dequeued:   make([]string, 0, len(d.finished)),
		Aliases:    make(map[string]string, len(d.aliases)),
		HostQuotas: make(map[string]int, len(d.hostQuota)),
		Duplicates: d.duplicate,
	}
	for _, entry := range d.pending {
		snapshot.Pending = append(snapshot.Pending, snapshotPending{
			Text:        entry.text,
			Fingerprint: entry.fingerprint,
			Priority:    entry.priority,
			Host:        entry.host,
		})
	}
	sort.Slice(snapshot.Pending, func(i, j int) bool {
		if snapshot.Pending[i].Priority != snapshot.Pending[j].Priority {
			return snapshot.Pending[i].Priority > snapshot.Pending[j].Priority
		}
		return snapshot.Pending[i].Fingerprint < snapshot.Pending[j].Fingerprint
	})
	for fingerprint := range d.finished {
		snapshot.Dequeued = append(snapshot.Dequeued, fingerprint)
	}
	sort.Strings(snapshot.Dequeued)
	for from, to := range d.aliases {
		snapshot.Aliases[from] = to
	}
	for host, quota := range d.hostQuota {
		snapshot.HostQuotas[host] = quota
	}
	snapshot.Checksum = snapshotChecksum(snapshot)
	return json.Marshal(snapshot)
}

func (d *UrlCanonicalDeduper) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var snapshot deduperSnapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Checksum == "" || snapshot.Checksum != snapshotChecksum(snapshot) {
		return ErrBadSnapshot
	}

	restored, err := deduperFromSnapshot(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	d.mu.Lock()
	d.cfg = restored.cfg
	d.pending = restored.pending
	d.entries = restored.entries
	d.finished = restored.finished
	d.aliases = restored.aliases
	d.hostQuota = restored.hostQuota
	d.hostCount = restored.hostCount
	d.duplicate = restored.duplicate
	d.mu.Unlock()
	return nil
}

func snapshotChecksum(snapshot deduperSnapshot) string {
	snapshot.Checksum = ""
	data, err := json.Marshal(snapshot)
	if err != nil {
		return ""
	}
	return fingerprintText(string(data))
}

type canonicalResult struct {
	Canonical
	HostKey string
}

func canonicalize(raw string, rules Rules) (canonicalResult, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return canonicalResult{}, ErrEmptyURL
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		scheme := schemePrefix(raw)
		if scheme != "http" && scheme != "https" {
			return canonicalResult{}, ErrUnsupportedScheme
		}
		return canonicalResult{}, err
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return canonicalResult{}, ErrUnsupportedScheme
	}

	hostname := strings.ToLower(strings.TrimRight(parsed.Hostname(), "."))
	if hostname == "" {
		return canonicalResult{}, ErrMissingHost
	}

	port := parsed.Port()
	if isDefaultPort(scheme, port) {
		port = ""
	}
	host := formatCanonicalHost(hostname, port)

	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	path = removeDotSegments(normalizePercent(path))
	if path == "" {
		path = "/"
	}

	query := canonicalQuery(parsed.RawQuery, rules.TrackingParams)
	fragment := ""
	if rules.KeepFragment {
		fragment = normalizePercent(parsed.EscapedFragment())
	}

	text := scheme + "://" + host + path
	if query != "" {
		text += "?" + query
	}
	if fragment != "" {
		text += "#" + fragment
	}

	return canonicalResult{
		Canonical: Canonical{
			Scheme:   scheme,
			Host:     host,
			Path:     path,
			Query:    query,
			Fragment: fragment,
			Text:     text,
		},
		HostKey: hostname,
	}, nil
}

func formatCanonicalHost(hostname, port string) string {
	host := hostname
	if strings.Contains(host, ":") {
		host = strings.ReplaceAll(host, "%", "%25")
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return host
}

func schemePrefix(raw string) string {
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case ':':
			return strings.ToLower(raw[:i])
		case '/', '?', '#':
			return ""
		}
	}
	return ""
}

func isDefaultPort(scheme, port string) bool {
	if port == "" {
		return false
	}
	value, err := strconv.Atoi(port)
	if err != nil {
		return false
	}
	return scheme == "http" && value == 80 || scheme == "https" && value == 443
}

func canonicalQuery(raw string, trackingParams []string) string {
	if raw == "" {
		return ""
	}
	tracking := make(map[string]struct{}, len(trackingParams))
	for _, param := range trackingParams {
		tracking[param] = struct{}{}
	}

	type pair struct {
		key   string
		value string
	}
	pairs := make([]pair, 0, strings.Count(raw, "&")+1)
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		key, value := part, ""
		if index := strings.IndexByte(part, '='); index >= 0 {
			key, value = part[:index], part[index+1:]
		}
		key = normalizePercent(key)
		value = normalizePercent(value)
		if _, drop := tracking[key]; drop {
			continue
		}
		pairs = append(pairs, pair{key: key, value: value})
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].key != pairs[j].key {
			return pairs[i].key < pairs[j].key
		}
		return pairs[i].value < pairs[j].value
	})

	var builder strings.Builder
	for i, entry := range pairs {
		if i > 0 {
			builder.WriteByte('&')
		}
		builder.WriteString(entry.key)
		builder.WriteByte('=')
		builder.WriteString(entry.value)
	}
	return builder.String()
}

func normalizePercent(value string) string {
	const upperHex = "0123456789ABCDEF"

	var builder strings.Builder
	builder.Grow(len(value))
	for i := 0; i < len(value); {
		if value[i] == '%' && i+2 < len(value) {
			high, highOK := hexNibble(value[i+1])
			low, lowOK := hexNibble(value[i+2])
			if highOK && lowOK {
				decoded := high<<4 | low
				if isUnreserved(decoded) {
					builder.WriteByte(decoded)
				} else {
					builder.WriteByte('%')
					builder.WriteByte(upperHex[decoded>>4])
					builder.WriteByte(upperHex[decoded&0x0f])
				}
				i += 3
				continue
			}
		}
		builder.WriteByte(value[i])
		i++
	}
	return builder.String()
}

func hexNibble(value byte) (byte, bool) {
	switch {
	case value >= '0' && value <= '9':
		return value - '0', true
	case value >= 'a' && value <= 'f':
		return value - 'a' + 10, true
	case value >= 'A' && value <= 'F':
		return value - 'A' + 10, true
	default:
		return 0, false
	}
}

func isUnreserved(value byte) bool {
	return value >= 'a' && value <= 'z' ||
		value >= 'A' && value <= 'Z' ||
		value >= '0' && value <= '9' ||
		value == '-' || value == '.' || value == '_' || value == '~'
}

func removeDotSegments(path string) string {
	input := path
	output := ""
	for input != "" {
		switch {
		case strings.HasPrefix(input, "../"):
			input = input[3:]
		case strings.HasPrefix(input, "./"):
			input = input[2:]
		case strings.HasPrefix(input, "/./"):
			input = "/" + input[3:]
		case input == "/.":
			input = "/"
		case strings.HasPrefix(input, "/../"):
			input = "/" + input[4:]
			output = removeLastSegment(output)
		case input == "/..":
			input = "/"
			output = removeLastSegment(output)
		case input == "." || input == "..":
			input = ""
		default:
			end := 0
			if input[0] == '/' {
				end = 1
			}
			if index := strings.IndexByte(input[end:], '/'); index >= 0 {
				end += index
			} else {
				end = len(input)
			}
			output += input[:end]
			input = input[end:]
		}
	}
	return output
}

func removeLastSegment(path string) string {
	if index := strings.LastIndexByte(path, '/'); index >= 0 {
		return path[:index]
	}
	return ""
}

func fingerprintText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (d *UrlCanonicalDeduper) quotaForHost(host string) int {
	if quota, ok := d.hostQuota[host]; ok {
		return quota
	}
	return d.cfg.DefaultQuota
}

func (d *UrlCanonicalDeduper) ensureStateLocked() {
	if d.entries == nil {
		d.entries = make(map[string]*pendingEntry)
	}
	if d.finished == nil {
		d.finished = make(map[string]struct{})
	}
	if d.aliases == nil {
		d.aliases = make(map[string]string)
	}
	if d.hostQuota == nil {
		d.hostQuota = make(map[string]int)
	}
	if d.hostCount == nil {
		d.hostCount = make(map[string]int)
	}
}

func aliasWouldCycle(from, to string, aliases map[string]string) bool {
	current := to
	visited := make(map[string]struct{})
	for {
		if current == from {
			return true
		}
		if _, ok := visited[current]; ok {
			return true
		}
		visited[current] = struct{}{}
		next, ok := aliases[current]
		if !ok {
			return false
		}
		current = next
	}
}

func validRules(rules Rules) bool {
	if rules.MaxAliasDepth <= 0 || len(rules.TrackingParams) == 0 {
		return false
	}
	for _, param := range rules.TrackingParams {
		if param == "" || strings.ToLower(param) != param {
			return false
		}
	}
	return true
}

func cloneRules(rules Rules) Rules {
	rules.TrackingParams = append([]string(nil), rules.TrackingParams...)
	return rules
}

func cloneConfig(cfg Config) Config {
	cfg.Rules = cloneRules(cfg.Rules)
	return cfg
}

func normalizeQuotaHost(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrBlankHost
	}

	candidate := raw
	if !strings.Contains(candidate, "://") {
		if strings.HasPrefix(candidate, "//") {
			candidate = "http:" + candidate
		} else {
			if strings.Count(candidate, ":") > 1 && !strings.HasPrefix(candidate, "[") {
				candidate = "[" + candidate + "]"
			}
			candidate = "http://" + candidate + "/"
		}
	}
	parsed, err := url.Parse(candidate)
	if err != nil {
		return "", ErrBlankHost
	}
	host := strings.ToLower(strings.TrimRight(parsed.Hostname(), "."))
	if host == "" {
		return "", ErrBlankHost
	}
	return host, nil
}

func deduperFromSnapshot(snapshot deduperSnapshot) (*UrlCanonicalDeduper, error) {
	if snapshot.Version != snapshotVersion || snapshot.Duplicates < 0 {
		return nil, ErrBadSnapshot
	}

	capacity := snapshot.Config.MaxQueue
	if capacity < 0 {
		capacity = 0
	}
	if len(snapshot.Pending) > capacity {
		return nil, ErrBadSnapshot
	}

	restored := NewUrlCanonicalDeduper(snapshot.Config)
	restored.duplicate = snapshot.Duplicates

	for _, fingerprint := range snapshot.Dequeued {
		if !validFingerprint(fingerprint) {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.finished[fingerprint]; exists {
			return nil, ErrBadSnapshot
		}
		restored.finished[fingerprint] = struct{}{}
	}

	for _, pending := range snapshot.Pending {
		if pending.Text == "" || pending.Host == "" || pending.Fingerprint != fingerprintText(pending.Text) {
			return nil, ErrBadSnapshot
		}
		host, err := hostKeyFromText(pending.Text)
		if err != nil || host != pending.Host {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.entries[pending.Fingerprint]; exists {
			return nil, ErrBadSnapshot
		}
		if _, alreadyFinished := restored.finished[pending.Fingerprint]; alreadyFinished {
			return nil, ErrBadSnapshot
		}
		entry := &pendingEntry{
			text:        pending.Text,
			fingerprint: pending.Fingerprint,
			priority:    pending.Priority,
			host:        pending.Host,
			index:       -1,
		}
		heap.Push(&restored.pending, entry)
		restored.entries[entry.fingerprint] = entry
		restored.hostCount[entry.host]++
	}

	for host, quota := range snapshot.HostQuotas {
		if host == "" || quota <= 0 {
			return nil, ErrBadSnapshot
		}
		normalized, err := normalizeQuotaHost(host)
		if err != nil || normalized != host {
			return nil, ErrBadSnapshot
		}
		restored.hostQuota[host] = quota
	}

	for from, to := range snapshot.Aliases {
		if from == "" || to == "" || from == to {
			return nil, ErrBadSnapshot
		}
		if _, err := hostKeyFromText(from); err != nil {
			return nil, ErrBadSnapshot
		}
		if _, err := hostKeyFromText(to); err != nil {
			return nil, ErrBadSnapshot
		}
		restored.aliases[from] = to
	}
	if aliasMapHasCycle(restored.aliases) {
		return nil, ErrBadSnapshot
	}

	return restored, nil
}

func validFingerprint(fingerprint string) bool {
	if len(fingerprint) != sha256.Size*2 {
		return false
	}
	for i := 0; i < len(fingerprint); i++ {
		if _, ok := hexNibble(fingerprint[i]); !ok {
			return false
		}
	}
	return strings.ToLower(fingerprint) == fingerprint
}

func hostKeyFromText(text string) (string, error) {
	parsed, err := url.Parse(text)
	if err != nil {
		return "", err
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ErrUnsupportedScheme
	}
	if parsed.User != nil {
		return "", ErrBadSnapshot
	}
	host := strings.ToLower(strings.TrimRight(parsed.Hostname(), "."))
	if host == "" {
		return "", ErrMissingHost
	}
	return host, nil
}

func aliasMapHasCycle(aliases map[string]string) bool {
	const (
		unvisited = iota
		visiting
		visited
	)
	state := make(map[string]int, len(aliases))
	var visit func(string) bool
	visit = func(node string) bool {
		switch state[node] {
		case visiting:
			return true
		case visited:
			return false
		}
		state[node] = visiting
		if next, ok := aliases[node]; ok && visit(next) {
			return true
		}
		state[node] = visited
		return false
	}
	for node := range aliases {
		if visit(node) {
			return true
		}
	}
	return false
}
