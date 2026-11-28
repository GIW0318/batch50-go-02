package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	KeyStateInFlight  = "in_flight"
	KeyStateCompleted = "completed"

	ledgerSnapshotVersion = 1
)

var (
	ErrBlankTenant         = errors.New("tenant is required")
	ErrBlankKey            = errors.New("idempotency key is required")
	ErrKeyLimit            = errors.New("idempotency key limit reached")
	ErrFingerprintConflict = errors.New("request fingerprint conflict")
	ErrResultConflict      = errors.New("completion result conflict")
	ErrNotInFlight         = errors.New("key is not in flight")
	ErrUnknownKey          = errors.New("idempotency key not found")
	ErrBadSnapshot         = errors.New("invalid ledger snapshot")
)

type LedgerConfig struct {
	MaxKeysPerTenant int
	Retention        time.Duration
	InFlightTimeout  time.Duration
}

type Request struct {
	Method string
	Path   string
	Body   []byte
}

type LedgerEntry struct {
	Tenant      string    `json:"tenant"`
	Key         string    `json:"key"`
	Fingerprint string    `json:"fingerprint"`
	State       string    `json:"state"`
	StatusCode  int       `json:"status_code"`
	Response    []byte    `json:"response"`
	Attempts    int       `json:"attempts"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
}

type ledgerKey struct {
	tenant string
	key    string
}

type ledgerSnapshot struct {
	Version int           `json:"version"`
	Entries []LedgerEntry `json:"entries"`
}

type IdempotencyKeyLedger struct {
	mu      sync.Mutex
	cfg     LedgerConfig
	entries map[ledgerKey]LedgerEntry
}

func NewIdempotencyKeyLedger(cfg LedgerConfig) *IdempotencyKeyLedger {
	return &IdempotencyKeyLedger{
		cfg:     cfg,
		entries: make(map[ledgerKey]LedgerEntry),
	}
}

func (l *IdempotencyKeyLedger) Fingerprint(req Request) (string, error) {
	body := canonicalRequestBody(req.Body)

	h := sha256.New()
	writeFingerprintPart(h, []byte(req.Method))
	writeFingerprintPart(h, []byte(req.Path))
	writeFingerprintPart(h, body)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeFingerprintPart(w io.Writer, part []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(part)))
	_, _ = w.Write(size[:])
	_, _ = w.Write(part)
}

func canonicalRequestBody(body []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return body
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return body
	}

	var canonical strings.Builder
	if !writeCanonicalJSON(&canonical, value) {
		return body
	}
	return []byte(canonical.String())
}

func writeCanonicalJSON(dst *strings.Builder, value any) bool {
	switch value := value.(type) {
	case nil:
		dst.WriteByte('n')
	case bool:
		if value {
			dst.WriteString("b1")
		} else {
			dst.WriteString("b0")
		}
	case string:
		encoded, err := json.Marshal(value)
		if err != nil {
			return false
		}
		dst.WriteByte('s')
		dst.Write(encoded)
	case json.Number:
		number, ok := new(big.Rat).SetString(string(value))
		if !ok {
			return false
		}
		dst.WriteByte('d')
		dst.WriteString(number.RatString())
	case []any:
		dst.WriteByte('[')
		for i, element := range value {
			if i > 0 {
				dst.WriteByte(',')
			}
			if !writeCanonicalJSON(dst, element) {
				return false
			}
		}
		dst.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		dst.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				dst.WriteByte(',')
			}
			encoded, err := json.Marshal(key)
			if err != nil {
				return false
			}
			dst.Write(encoded)
			dst.WriteByte(':')
			if !writeCanonicalJSON(dst, value[key]) {
				return false
			}
		}
		dst.WriteByte('}')
	default:
		return false
	}
	return true
}

func (l *IdempotencyKeyLedger) Begin(tenant, key string, req Request, now time.Time) (LedgerEntry, error) {
	if strings.TrimSpace(tenant) == "" {
		return LedgerEntry{}, ErrBlankTenant
	}
	if strings.TrimSpace(key) == "" {
		return LedgerEntry{}, ErrBlankKey
	}

	fingerprint, err := l.Fingerprint(req)
	if err != nil {
		return LedgerEntry{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	entryKey := ledgerKey{tenant: tenant, key: key}
	if entry, ok := l.entries[entryKey]; ok {
		if entry.Fingerprint != fingerprint {
			return LedgerEntry{}, ErrFingerprintConflict
		}
		entry.Attempts++
		l.entries[entryKey] = entry
		return cloneEntry(entry), nil
	}

	if l.tenantCountLocked(tenant) >= l.cfg.MaxKeysPerTenant {
		return LedgerEntry{}, ErrKeyLimit
	}

	entry := LedgerEntry{
		Tenant:      tenant,
		Key:         key,
		Fingerprint: fingerprint,
		State:       KeyStateInFlight,
		Attempts:    1,
		StartedAt:   now,
	}
	l.entries[entryKey] = entry
	return cloneEntry(entry), nil
}

func (l *IdempotencyKeyLedger) Commit(tenant, key string, statusCode int, response []byte, now time.Time) (LedgerEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entryKey := ledgerKey{tenant: tenant, key: key}
	entry, ok := l.entries[entryKey]
	if !ok {
		return LedgerEntry{}, ErrUnknownKey
	}

	switch entry.State {
	case KeyStateInFlight:
		entry.State = KeyStateCompleted
		entry.StatusCode = statusCode
		entry.Response = cloneBytes(response)
		entry.CompletedAt = now
		l.entries[entryKey] = entry
		return cloneEntry(entry), nil
	case KeyStateCompleted:
		if entry.StatusCode != statusCode || !bytes.Equal(entry.Response, response) {
			return LedgerEntry{}, ErrResultConflict
		}
		return cloneEntry(entry), nil
	default:
		return LedgerEntry{}, ErrUnknownKey
	}
}

func (l *IdempotencyKeyLedger) Abort(tenant, key string, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	entryKey := ledgerKey{tenant: tenant, key: key}
	entry, ok := l.entries[entryKey]
	if !ok {
		return ErrUnknownKey
	}
	if entry.State != KeyStateInFlight {
		return ErrNotInFlight
	}
	delete(l.entries, entryKey)
	return nil
}

func (l *IdempotencyKeyLedger) Get(tenant, key string) (LedgerEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry, ok := l.entries[ledgerKey{tenant: tenant, key: key}]
	if !ok {
		return LedgerEntry{}, false
	}
	return cloneEntry(entry), true
}

func (l *IdempotencyKeyLedger) Pending(tenant string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	pending := 0
	for entryKey, entry := range l.entries {
		if entryKey.tenant == tenant && entry.State == KeyStateInFlight {
			pending++
		}
	}
	return pending
}

func (l *IdempotencyKeyLedger) Count(tenant string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.tenantCountLocked(tenant)
}

func (l *IdempotencyKeyLedger) Reap(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	reaped := 0
	for entryKey, entry := range l.entries {
		switch entry.State {
		case KeyStateCompleted:
			if now.Sub(entry.CompletedAt) >= l.cfg.Retention {
				delete(l.entries, entryKey)
				reaped++
			}
		case KeyStateInFlight:
			if now.Sub(entry.StartedAt) >= l.cfg.InFlightTimeout {
				delete(l.entries, entryKey)
				reaped++
			}
		}
	}
	return reaped
}

func (l *IdempotencyKeyLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entries := make([]LedgerEntry, 0, len(l.entries))
	for _, entry := range l.entries {
		entries = append(entries, cloneEntry(entry))
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Tenant != entries[j].Tenant {
			return entries[i].Tenant < entries[j].Tenant
		}
		return entries[i].Key < entries[j].Key
	})

	return json.Marshal(ledgerSnapshot{
		Version: ledgerSnapshotVersion,
		Entries: entries,
	})
}

func (l *IdempotencyKeyLedger) Restore(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	restored, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}
	tenantCounts := make(map[string]int)
	for entryKey := range restored {
		tenantCounts[entryKey.tenant]++
	}
	for _, count := range tenantCounts {
		if count > l.cfg.MaxKeysPerTenant {
			return ErrKeyLimit
		}
	}
	l.entries = restored
	return nil
}

func decodeSnapshot(data []byte) (map[ledgerKey]LedgerEntry, error) {
	var snapshot ledgerSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snapshot); err != nil {
		return nil, ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, ErrBadSnapshot
	}
	if snapshot.Version != ledgerSnapshotVersion || snapshot.Entries == nil {
		return nil, ErrBadSnapshot
	}

	entries := make(map[ledgerKey]LedgerEntry, len(snapshot.Entries))
	for _, entry := range snapshot.Entries {
		if strings.TrimSpace(entry.Tenant) == "" ||
			strings.TrimSpace(entry.Key) == "" ||
			entry.Fingerprint == "" ||
			entry.Attempts < 1 ||
			(entry.State != KeyStateInFlight && entry.State != KeyStateCompleted) {
			return nil, ErrBadSnapshot
		}
		entryKey := ledgerKey{tenant: entry.Tenant, key: entry.Key}
		if _, duplicate := entries[entryKey]; duplicate {
			return nil, ErrBadSnapshot
		}
		entries[entryKey] = cloneEntry(entry)
	}
	return entries, nil
}

func (l *IdempotencyKeyLedger) tenantCountLocked(tenant string) int {
	count := 0
	for entryKey := range l.entries {
		if entryKey.tenant == tenant {
			count++
		}
	}
	return count
}

func cloneEntry(entry LedgerEntry) LedgerEntry {
	entry.Response = cloneBytes(entry.Response)
	return entry
}

func cloneBytes(data []byte) []byte {
	if data == nil {
		return nil
	}
	cloned := make([]byte, len(data))
	copy(cloned, data)
	return cloned
}
