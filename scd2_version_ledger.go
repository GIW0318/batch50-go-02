package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
)

// OpenEnd marks a version interval that has no upper bound yet.
const OpenEnd int64 = 1 << 62

var (
	ErrEmptyKey      = errors.New("business key is required")
	ErrEmptyChange   = errors.New("change id is required")
	ErrEmptyValue    = errors.New("value is required")
	ErrInvalidDay    = errors.New("event day must not be negative")
	ErrVersionLimit  = errors.New("version limit per key reached")
	ErrTotalLimit    = errors.New("total version limit reached")
	ErrUnknownKey    = errors.New("business key not found")
	ErrInvalidLimits = errors.New("ledger limits must be positive")
	ErrBadSnapshot   = errors.New("invalid ledger snapshot")
)

type Change struct {
	ChangeID  string `json:"change_id"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	ValidFrom int64  `json:"valid_from"`
	Deleted   bool   `json:"deleted"`
}

type Version struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	ValidFrom int64  `json:"valid_from"`
	ValidTo   int64  `json:"valid_to"`
	Current   bool   `json:"current"`
	Revision  int    `json:"revision"`
}

type LedgerLimits struct {
	MaxVersionsPerKey int `json:"max_versions_per_key"`
	MaxTotalVersions  int `json:"max_total_versions"`
}

type storedVersion struct {
	Version
	ID uint64
}

type appliedRecord struct {
	Change    Change
	VersionID uint64
}

type Scd2VersionLedger struct {
	mu sync.RWMutex

	limits      LedgerLimits
	versions    map[string][]storedVersion
	applied     map[string]appliedRecord
	total       int
	nextVersion uint64
}

func NewScd2VersionLedger(limits LedgerLimits) *Scd2VersionLedger {
	return &Scd2VersionLedger{
		limits:      limits,
		versions:    make(map[string][]storedVersion),
		applied:     make(map[string]appliedRecord),
		nextVersion: 1,
	}
}

func (l *Scd2VersionLedger) Apply(change Change) (Version, error) {
	if change.Key == "" {
		return Version{}, ErrEmptyKey
	}
	if change.ChangeID == "" {
		return Version{}, ErrEmptyChange
	}
	if !change.Deleted && change.Value == "" {
		return Version{}, ErrEmptyValue
	}
	if change.ValidFrom < 0 {
		return Version{}, ErrInvalidDay
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.limitsInvalidLocked() {
		return Version{}, ErrInvalidLimits
	}

	if existing, ok := l.applied[change.ChangeID]; ok {
		if existing.VersionID == 0 {
			return Version{}, nil
		}
		if version, found := l.versionByIDLocked(existing.Change.Key, existing.VersionID); found {
			return version, nil
		}
		return Version{}, nil
	}

	if change.Deleted {
		if _, ok := l.versions[change.Key]; !ok {
			return Version{}, ErrUnknownKey
		}
		l.closeCurrentLocked(change.Key, change.ValidFrom)
		l.applied[change.ChangeID] = appliedRecord{Change: change}
		return Version{}, nil
	}

	if len(l.versions[change.Key])+1 > l.limits.MaxVersionsPerKey {
		return Version{}, ErrVersionLimit
	}
	if l.total+1 > l.limits.MaxTotalVersions {
		return Version{}, ErrTotalLimit
	}

	versionID, version, err := l.insertVersionLocked(change.Key, change.Value, change.ValidFrom)
	if err != nil {
		return Version{}, err
	}

	l.applied[change.ChangeID] = appliedRecord{
		Change:    change,
		VersionID: versionID,
	}
	return version, nil
}

func (l *Scd2VersionLedger) AsOf(key string, day int64) (Version, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	versions := l.versions[key]
	if len(versions) == 0 {
		return Version{}, false
	}

	index := sort.Search(len(versions), func(i int) bool {
		return versions[i].ValidFrom > day
	})
	for i := index - 1; i >= 0; i-- {
		version := versions[i]
		if day >= version.ValidFrom && day < version.ValidTo {
			return version.Version, true
		}
	}
	return Version{}, false
}

func (l *Scd2VersionLedger) History(key string) []Version {
	l.mu.RLock()
	defer l.mu.RUnlock()

	versions := l.versions[key]
	history := make([]Version, len(versions))
	for i := range versions {
		history[i] = versions[i].Version
	}
	return history
}

func (l *Scd2VersionLedger) Current(key string) (Version, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	versions := l.versions[key]
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].Current {
			return versions[i].Version, true
		}
	}
	return Version{}, false
}

func (l *Scd2VersionLedger) Delete(key string, day int64) error {
	if key == "" {
		return ErrEmptyKey
	}
	if day < 0 {
		return ErrInvalidDay
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.limitsInvalidLocked() {
		return ErrInvalidLimits
	}
	if _, ok := l.versions[key]; !ok {
		return ErrUnknownKey
	}

	l.closeCurrentLocked(key, day)
	return nil
}

func (l *Scd2VersionLedger) VersionCount(key string) int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.versions[key])
}

func (l *Scd2VersionLedger) TotalVersions() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.total
}

func (l *Scd2VersionLedger) Continuity(key string) (int, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	versions, ok := l.versions[key]
	if !ok {
		return 0, ErrUnknownKey
	}

	gaps := 0
	for i := 1; i < len(versions); i++ {
		if versions[i].ValidFrom > versions[i-1].ValidTo {
			gaps++
		}
	}
	return gaps, nil
}

func (l *Scd2VersionLedger) AppliedCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.applied)
}

type snapshotVersion struct {
	ID        uint64 `json:"id"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	ValidFrom int64  `json:"valid_from"`
	ValidTo   int64  `json:"valid_to"`
	Current   bool   `json:"current"`
	Revision  int    `json:"revision"`
}

type snapshotApplied struct {
	Change    Change `json:"change"`
	VersionID uint64 `json:"version_id"`
}

type ledgerSnapshot struct {
	Schema        int                          `json:"schema"`
	Limits        LedgerLimits                 `json:"limits"`
	Versions      map[string][]snapshotVersion `json:"versions"`
	Applied       map[string]snapshotApplied   `json:"applied"`
	TotalVersions int                          `json:"total_versions"`
	AppliedCount  int                          `json:"applied_count"`
	NextVersionID uint64                       `json:"next_version_id"`
}

func (l *Scd2VersionLedger) Snapshot() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	snapshot := ledgerSnapshot{
		Schema:        1,
		Limits:        l.limits,
		Versions:      make(map[string][]snapshotVersion, len(l.versions)),
		Applied:       make(map[string]snapshotApplied, len(l.applied)),
		TotalVersions: l.total,
		AppliedCount:  len(l.applied),
		NextVersionID: l.nextVersion,
	}

	for key, versions := range l.versions {
		items := make([]snapshotVersion, len(versions))
		for i := range versions {
			version := versions[i]
			items[i] = snapshotVersion{
				ID:        version.ID,
				Key:       version.Key,
				Value:     version.Value,
				ValidFrom: version.ValidFrom,
				ValidTo:   version.ValidTo,
				Current:   version.Current,
				Revision:  version.Revision,
			}
		}
		snapshot.Versions[key] = items
	}

	for changeID, record := range l.applied {
		snapshot.Applied[changeID] = snapshotApplied{
			Change:    record.Change,
			VersionID: record.VersionID,
		}
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *Scd2VersionLedger) Restore(data []byte) error {
	snapshot, err := decodeSnapshot(data)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	versions, total, nextVersionID, err := validateSnapshot(snapshot)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.limits = snapshot.Limits
	l.versions = versions
	l.total = total
	l.nextVersion = nextVersionID
	l.applied = make(map[string]appliedRecord, len(snapshot.Applied))
	for changeID, record := range snapshot.Applied {
		l.applied[changeID] = appliedRecord{
			Change:    record.Change,
			VersionID: record.VersionID,
		}
	}
	return nil
}

func (l *Scd2VersionLedger) limitsInvalidLocked() bool {
	return l.limits.MaxVersionsPerKey <= 0 && l.limits.MaxTotalVersions <= 0
}

func (l *Scd2VersionLedger) insertVersionLocked(key, value string, day int64) (uint64, Version, error) {
	versions := l.versions[key]
	id := l.nextVersion
	l.nextVersion++
	record := storedVersion{
		Version: Version{
			Key:       key,
			Value:     value,
			ValidFrom: day,
			ValidTo:   OpenEnd,
			Current:   true,
		},
		ID: id,
	}

	if len(versions) == 0 {
		versions = append(versions, record)
	} else if current := currentIndex(versions); current >= 0 && day >= versions[current].ValidFrom {
		versions[current].ValidTo = day
		versions[current].Current = false
		versions = append(versions, record)
	} else if currentIndex(versions) < 0 && day >= versions[len(versions)-1].ValidTo {
		versions = append(versions, record)
	} else {
		record.Current = false
		record.ValidTo = 0
		index := sort.Search(len(versions), func(i int) bool {
			return versions[i].ValidFrom > day
		})

		if index == 0 {
			record.ValidTo = versions[0].ValidFrom
		} else {
			previous := &versions[index-1]
			switch {
			case day == previous.ValidFrom:
				record.ValidTo = previous.ValidTo
				previous.ValidTo = day
			case day < previous.ValidTo:
				record.ValidTo = previous.ValidTo
				previous.ValidTo = day
			default:
				record.ValidTo = versions[index].ValidFrom
			}
		}

		versions = append(versions, storedVersion{})
		copy(versions[index+1:], versions[index:])
		versions[index] = record
	}

	refreshRevisions(versions)
	l.versions[key] = versions
	l.total++

	stored, ok := l.versionByIDLocked(key, id)
	if !ok {
		return 0, Version{}, errors.New("inserted version missing")
	}
	return id, stored, nil
}

func (l *Scd2VersionLedger) closeCurrentLocked(key string, day int64) bool {
	versions := l.versions[key]
	index := currentIndex(versions)
	if index < 0 || day < versions[index].ValidFrom {
		return false
	}
	if day > OpenEnd {
		day = OpenEnd
	}
	versions[index].ValidTo = day
	versions[index].Current = false
	refreshRevisions(versions)
	l.versions[key] = versions
	return true
}

func (l *Scd2VersionLedger) versionByIDLocked(key string, id uint64) (Version, bool) {
	versions := l.versions[key]
	for i := range versions {
		if versions[i].ID == id {
			return versions[i].Version, true
		}
	}
	return Version{}, false
}

func currentIndex(versions []storedVersion) int {
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].Current {
			return i
		}
	}
	return -1
}

func refreshRevisions(versions []storedVersion) {
	for i := range versions {
		versions[i].Revision = i + 1
	}
}

func decodeSnapshot(data []byte) (ledgerSnapshot, error) {
	var snapshot ledgerSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ledgerSnapshot{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return ledgerSnapshot{}, errors.New("snapshot has trailing data")
		}
		return ledgerSnapshot{}, err
	}
	return snapshot, nil
}

func validateSnapshot(snapshot ledgerSnapshot) (map[string][]storedVersion, int, uint64, error) {
	if snapshot.Schema != 1 {
		return nil, 0, 0, errors.New("unsupported snapshot schema")
	}
	if snapshot.NextVersionID == 0 {
		return nil, 0, 0, errors.New("invalid next version id")
	}

	versions := make(map[string][]storedVersion, len(snapshot.Versions))
	seenIDs := make(map[uint64]struct{})
	total := 0
	var maxID uint64

	for key, items := range snapshot.Versions {
		if key == "" || len(items) == 0 {
			return nil, 0, 0, errors.New("invalid version key")
		}

		stored := make([]storedVersion, len(items))
		currentSeen := false
		for i, item := range items {
			if item.ID == 0 {
				return nil, 0, 0, errors.New("invalid version id")
			}
			if _, exists := seenIDs[item.ID]; exists {
				return nil, 0, 0, errors.New("duplicate version id")
			}
			seenIDs[item.ID] = struct{}{}
			if item.ID > maxID {
				maxID = item.ID
			}
			if item.Key != key || item.Key == "" || item.Value == "" {
				return nil, 0, 0, errors.New("invalid version identity")
			}
			if item.ValidFrom < 0 || item.ValidTo < item.ValidFrom || item.ValidTo > OpenEnd {
				return nil, 0, 0, errors.New("invalid version interval")
			}
			if item.Revision != i+1 {
				return nil, 0, 0, errors.New("invalid version revision")
			}
			if i > 0 {
				previous := items[i-1]
				if item.ValidFrom < previous.ValidFrom || item.ValidFrom < previous.ValidTo {
					return nil, 0, 0, errors.New("overlapping or unsorted versions")
				}
			}
			if item.Current {
				if currentSeen || i != len(items)-1 || item.ValidTo != OpenEnd {
					return nil, 0, 0, errors.New("invalid current version")
				}
				currentSeen = true
			}

			stored[i] = storedVersion{
				Version: Version{
					Key:       item.Key,
					Value:     item.Value,
					ValidFrom: item.ValidFrom,
					ValidTo:   item.ValidTo,
					Current:   item.Current,
					Revision:  item.Revision,
				},
				ID: item.ID,
			}
		}
		versions[key] = stored
		total += len(stored)
	}

	if total != snapshot.TotalVersions || snapshot.TotalVersions < 0 {
		return nil, 0, 0, errors.New("version count mismatch")
	}
	if len(snapshot.Applied) != snapshot.AppliedCount || snapshot.AppliedCount < 0 {
		return nil, 0, 0, errors.New("applied count mismatch")
	}
	if snapshot.NextVersionID <= maxID {
		return nil, 0, 0, errors.New("invalid next version id")
	}

	for changeID, record := range snapshot.Applied {
		if changeID == "" || record.Change.ChangeID != changeID {
			return nil, 0, 0, errors.New("invalid applied change id")
		}
		if record.Change.Key == "" || record.Change.ValidFrom < 0 {
			return nil, 0, 0, errors.New("invalid applied change")
		}
		if !record.Change.Deleted && record.Change.Value == "" {
			return nil, 0, 0, errors.New("invalid applied change value")
		}
		if record.Change.Deleted {
			if record.VersionID != 0 {
				return nil, 0, 0, errors.New("invalid applied deletion")
			}
			continue
		}
		if record.VersionID == 0 {
			return nil, 0, 0, errors.New("missing applied version")
		}

		found := false
		for _, version := range versions[record.Change.Key] {
			if version.ID != record.VersionID {
				continue
			}
			if version.Value != record.Change.Value || version.ValidFrom != record.Change.ValidFrom {
				return nil, 0, 0, errors.New("applied change version mismatch")
			}
			found = true
			break
		}
		if !found {
			return nil, 0, 0, errors.New("missing applied version")
		}
	}

	return versions, total, snapshot.NextVersionID, nil
}
