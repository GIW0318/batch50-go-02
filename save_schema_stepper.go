package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrInvalidVersion  = errors.New("invalid schema version")
	ErrStepExists      = errors.New("migration step already registered")
	ErrEmptyStep       = errors.New("migration step has no operations")
	ErrStepTooWide     = errors.New("migration step exceeds the field limit")
	ErrMissingStep     = errors.New("migration step is missing")
	ErrUnknownVersion  = errors.New("unknown schema version")
	ErrChainTooLong    = errors.New("migration chain exceeds the jump limit")
	ErrInvalidLimit    = errors.New("invalid limit")
	ErrMalformedSave   = errors.New("malformed save payload")
	ErrChecksum        = errors.New("save checksum mismatch")
	ErrPayloadTooLarge = errors.New("save payload exceeds the size limit")
	ErrBadSnapshot     = errors.New("invalid stepper snapshot")
)

const (
	defaultMaxPayloadBytes = 1 << 20
	defaultMaxStepFields   = 64
	defaultMaxChain        = 64
	snapshotHashSize       = sha256.Size
)

var snapshotMagic = []byte("SAVESTEP\x01")

// Step is one data-driven migration from a source version to the next one.
type Step struct {
	Rename map[string]string `json:"rename,omitempty"`
	Add    map[string]any    `json:"add,omitempty"`
	Drop   []string          `json:"drop,omitempty"`
}

// Envelope is the wire form of one save payload.
type Envelope struct {
	Version  int            `json:"version"`
	Checksum string         `json:"checksum"`
	Doc      map[string]any `json:"doc"`
}

// Result describes one completed migration.
type Result struct {
	From   int            `json:"from"`
	To     int            `json:"to"`
	Steps  []int          `json:"steps"`
	Digest string         `json:"digest"`
	Doc    map[string]any `json:"doc"`
}

// StepperConfig carries the hard limits of one stepper instance.
type StepperConfig struct {
	MaxPayloadBytes int
	MaxStepFields   int
	MaxChain        int
	MaxJump         int
}

type cacheKey struct {
	Version int
	Digest  string
	Target  int
}

// SaveSchemaStepper migrates save documents version by version.
type SaveSchemaStepper struct {
	mu              sync.RWMutex
	cfg             StepperConfig
	steps           map[int]Step
	current         int
	preserveUnknown bool
	cache           map[cacheKey]Result
}

type snapshotStep struct {
	From int
	Step Step
}

type snapshotState struct {
	Current         int
	Config          StepperConfig
	PreserveUnknown bool
	Steps           []snapshotStep
}

var snapshotTypeRegistry = struct {
	sync.Mutex
	seen map[reflect.Type]bool
}{seen: make(map[reflect.Type]bool)}

func init() {
	gob.Register(map[string]any{})
	gob.Register([]any{})
	gob.Register(map[string]string{})
	gob.Register([]string{})
	gob.Register(map[string]int{})
	gob.Register(map[string]int64{})
	gob.Register(map[string]uint64{})
	gob.Register(map[string]float64{})
	gob.Register(map[string]bool{})
}

func NewSaveSchemaStepper(cfg StepperConfig) *SaveSchemaStepper {
	return &SaveSchemaStepper{
		cfg:             normalizeConfig(cfg),
		steps:           make(map[int]Step),
		current:         1,
		preserveUnknown: true,
		cache:           make(map[cacheKey]Result),
	}
}

func normalizeConfig(cfg StepperConfig) StepperConfig {
	if cfg.MaxPayloadBytes <= 0 {
		cfg.MaxPayloadBytes = defaultMaxPayloadBytes
	}
	if cfg.MaxStepFields <= 0 {
		cfg.MaxStepFields = defaultMaxStepFields
	}
	if cfg.MaxChain <= 0 {
		cfg.MaxChain = defaultMaxChain
	}
	if cfg.MaxJump <= 0 || cfg.MaxJump > cfg.MaxChain {
		cfg.MaxJump = cfg.MaxChain
	}
	return cfg
}

func stepWidth(step Step) int {
	return len(step.Rename) + len(step.Add) + len(step.Drop)
}

func (s *SaveSchemaStepper) clearCacheLocked() {
	s.cache = make(map[cacheKey]Result)
}

func (s *SaveSchemaStepper) Register(from int, step Step) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if from <= 0 {
		return ErrInvalidVersion
	}
	if _, exists := s.steps[from]; exists {
		return ErrStepExists
	}
	if from != s.current {
		return ErrInvalidVersion
	}
	width := stepWidth(step)
	if width == 0 {
		return ErrEmptyStep
	}
	if width > s.cfg.MaxStepFields {
		return ErrStepTooWide
	}
	if len(s.steps) >= s.cfg.MaxChain {
		return ErrChainTooLong
	}

	s.steps[from] = cloneStep(step)
	s.current = from + 1
	s.clearCacheLocked()
	return nil
}

func (s *SaveSchemaStepper) Current() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

func (s *SaveSchemaStepper) Plan(from int) ([]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.planLocked(from)
}

func (s *SaveSchemaStepper) planLocked(from int) ([]int, error) {
	if from < 1 || from > s.current {
		return nil, ErrUnknownVersion
	}

	targets := make([]int, 0, s.current-from)
	for target := from + 1; target <= s.current; target++ {
		step, exists := s.steps[target-1]
		if !exists || stepWidth(step) == 0 {
			return nil, ErrMissingStep
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func (s *SaveSchemaStepper) Migrate(payload []byte) (Result, error) {
	return s.migrate(payload, true)
}

func (s *SaveSchemaStepper) DryRun(payload []byte) (Result, error) {
	return s.migrate(payload, false)
}

func (s *SaveSchemaStepper) migrate(payload []byte, remember bool) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	env, err := s.decodePayload(payload)
	if err != nil {
		return Result{}, err
	}
	if env.Version < 1 || env.Version > s.current {
		return Result{}, ErrUnknownVersion
	}

	targets, err := s.planLocked(env.Version)
	if err != nil {
		return Result{}, err
	}
	if len(targets) > s.cfg.MaxJump {
		return Result{}, ErrChainTooLong
	}

	sourceDigest, err := Checksum(env.Doc)
	if err != nil {
		return Result{}, ErrMalformedSave
	}
	key := cacheKey{Version: env.Version, Digest: sourceDigest, Target: s.current}
	if cached, ok := s.cache[key]; ok {
		return cloneResult(cached), nil
	}

	if !s.preserveUnknown {
		pruneUnknown(env.Doc, s.knownFieldsLocked())
	}

	doc := cloneDoc(env.Doc)
	var digest string
	for _, target := range targets {
		applyStep(doc, s.steps[target-1])
		digest, err = Checksum(doc)
		if err != nil {
			return Result{}, ErrMalformedSave
		}
	}
	if len(targets) == 0 {
		digest, err = Checksum(doc)
		if err != nil {
			return Result{}, ErrMalformedSave
		}
	}

	steps := make([]int, len(targets))
	copy(steps, targets)
	res := Result{
		From:   env.Version,
		To:     s.current,
		Steps:  steps,
		Digest: digest,
		Doc:    doc,
	}

	if remember {
		stored := cloneResult(res)
		s.cache[key] = stored
		finalKey := cacheKey{Version: res.To, Digest: res.Digest, Target: res.To}
		s.cache[finalKey] = stored
	}

	return cloneResult(res), nil
}

func (s *SaveSchemaStepper) Verify(payload []byte) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	env, err := s.decodePayload(payload)
	if err != nil {
		return err
	}
	if env.Version < 1 || env.Version > s.current {
		return ErrUnknownVersion
	}
	_, err = s.planLocked(env.Version)
	return err
}

func (s *SaveSchemaStepper) PreserveUnknown(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.preserveUnknown != on {
		s.preserveUnknown = on
		s.clearCacheLocked()
	}
	return nil
}

func (s *SaveSchemaStepper) SetMaxJump(n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if n <= 0 || n > s.cfg.MaxChain {
		return ErrInvalidLimit
	}
	if s.cfg.MaxJump != n {
		s.cfg.MaxJump = n
		s.clearCacheLocked()
	}
	return nil
}

func (s *SaveSchemaStepper) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	steps := make([]snapshotStep, 0, s.current-1)
	for from := 1; from < s.current; from++ {
		step, exists := s.steps[from]
		if !exists || stepWidth(step) == 0 {
			return nil, ErrMissingStep
		}
		steps = append(steps, snapshotStep{From: from, Step: cloneStep(step)})
	}

	state := snapshotState{
		Current:         s.current,
		Config:          s.cfg,
		PreserveUnknown: s.preserveUnknown,
		Steps:           steps,
	}
	return encodeSnapshot(state)
}

func (s *SaveSchemaStepper) Restore(data []byte) (err error) {
	defer func() {
		if recover() != nil {
			err = ErrBadSnapshot
		}
	}()

	state, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	cfg, steps, err := validateSnapshot(state)
	if err != nil {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	s.steps = steps
	s.current = state.Current
	s.preserveUnknown = state.PreserveUnknown
	s.clearCacheLocked()
	return nil
}

// Encode builds a save payload with a freshly computed checksum.
func Encode(version int, doc map[string]any) ([]byte, error) {
	doc = cloneDoc(doc)
	digest, err := Checksum(doc)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Envelope{Version: version, Checksum: digest, Doc: doc})
}

// Checksum returns the stable digest of a save document.
func Checksum(doc map[string]any) (string, error) {
	if doc == nil {
		doc = map[string]any{}
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (s *SaveSchemaStepper) decodePayload(payload []byte) (Envelope, error) {
	if len(payload) > s.cfg.MaxPayloadBytes {
		return Envelope{}, ErrPayloadTooLarge
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil || fields == nil {
		return Envelope{}, ErrMalformedSave
	}
	versionRaw, hasVersion := fields["version"]
	checksumRaw, hasChecksum := fields["checksum"]
	docRaw, hasDoc := fields["doc"]
	if !hasVersion || !hasChecksum || !hasDoc ||
		isJSONNull(versionRaw) || isJSONNull(checksumRaw) || isJSONNull(docRaw) {
		return Envelope{}, ErrMalformedSave
	}

	var env Envelope
	if err := json.Unmarshal(versionRaw, &env.Version); err != nil {
		return Envelope{}, ErrMalformedSave
	}
	if err := json.Unmarshal(checksumRaw, &env.Checksum); err != nil {
		return Envelope{}, ErrMalformedSave
	}
	decoder := json.NewDecoder(bytes.NewReader(docRaw))
	decoder.UseNumber()
	if err := decoder.Decode(&env.Doc); err != nil || env.Doc == nil {
		return Envelope{}, ErrMalformedSave
	}
	env.Doc = normalizeJSONNumbers(env.Doc).(map[string]any)
	digest, err := Checksum(env.Doc)
	if err != nil {
		return Envelope{}, ErrMalformedSave
	}
	if env.Checksum != digest {
		return Envelope{}, ErrChecksum
	}
	return env, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func normalizeJSONNumbers(value any) any {
	switch typed := value.(type) {
	case json.Number:
		text := string(typed)
		if !strings.ContainsAny(text, ".eE") {
			if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
				if integer >= -(1<<53) && integer <= 1<<53 {
					return float64(integer)
				}
				return typed
			}
			if unsigned, err := strconv.ParseUint(text, 10, 64); err == nil {
				if unsigned <= 1<<53 {
					return float64(unsigned)
				}
				return typed
			}
			return typed
		}
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeJSONNumbers(item)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = normalizeJSONNumbers(item)
		}
		return typed
	default:
		return value
	}
}

func (s *SaveSchemaStepper) knownFieldsLocked() map[string]struct{} {
	known := make(map[string]struct{})
	for _, step := range s.steps {
		for oldName, newName := range step.Rename {
			known[oldName] = struct{}{}
			known[newName] = struct{}{}
		}
		for name := range step.Add {
			known[name] = struct{}{}
		}
		for _, name := range step.Drop {
			known[name] = struct{}{}
		}
	}
	return known
}

func pruneUnknown(doc map[string]any, known map[string]struct{}) {
	for name := range doc {
		if _, ok := known[name]; !ok {
			delete(doc, name)
		}
	}
}

func applyStep(doc map[string]any, step Step) {
	if len(step.Rename) > 0 {
		sources := make([]string, 0, len(step.Rename))
		for source := range step.Rename {
			sources = append(sources, source)
		}
		sort.Strings(sources)

		values := make(map[string]any, len(sources))
		present := make(map[string]bool, len(sources))
		for _, source := range sources {
			if value, ok := doc[source]; ok {
				values[source] = value
				present[source] = true
			}
			delete(doc, source)
		}
		for _, source := range sources {
			if present[source] {
				doc[step.Rename[source]] = values[source]
			}
		}
	}

	for _, name := range step.Drop {
		delete(doc, name)
	}

	added := make([]string, 0, len(step.Add))
	for name := range step.Add {
		added = append(added, name)
	}
	sort.Strings(added)
	for _, name := range added {
		if _, exists := doc[name]; !exists {
			doc[name] = cloneValue(step.Add[name])
		}
	}
}

func cloneStep(step Step) Step {
	out := Step{}
	if step.Rename != nil {
		out.Rename = make(map[string]string, len(step.Rename))
		for source, target := range step.Rename {
			out.Rename[source] = target
		}
	}
	if step.Add != nil {
		out.Add = make(map[string]any, len(step.Add))
		for name, value := range step.Add {
			out.Add[name] = cloneValue(value)
		}
	}
	if step.Drop != nil {
		out.Drop = make([]string, len(step.Drop))
		copy(out.Drop, step.Drop)
	}
	return out
}

func cloneDoc(doc map[string]any) map[string]any {
	if doc == nil {
		return map[string]any{}
	}
	cloned, ok := cloneValue(doc).(map[string]any)
	if ok {
		return cloned
	}
	out := make(map[string]any, len(doc))
	for name, value := range doc {
		out[name] = cloneValue(value)
	}
	return out
}

func cloneResult(result Result) Result {
	steps := make([]int, len(result.Steps))
	copy(steps, result.Steps)
	return Result{
		From:   result.From,
		To:     result.To,
		Steps:  steps,
		Digest: result.Digest,
		Doc:    cloneDoc(result.Doc),
	}
}

func cloneValue(value any) any {
	if value == nil {
		return nil
	}
	return cloneReflect(reflect.ValueOf(value)).Interface()
}

func cloneReflect(value reflect.Value) reflect.Value {
	if !value.IsValid() {
		return value
	}

	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		cloned := cloneReflect(value.Elem())
		out := reflect.New(value.Type()).Elem()
		out.Set(cloned)
		return out
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		iter := value.MapRange()
		for iter.Next() {
			out.SetMapIndex(cloneReflect(iter.Key()), cloneReflect(iter.Value()))
		}
		return out
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(cloneReflect(value.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(cloneReflect(value.Index(i)))
		}
		return out
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.New(value.Type().Elem())
		out.Elem().Set(cloneReflect(value.Elem()))
		return out
	default:
		return value
	}
}

func encodeSnapshot(state snapshotState) ([]byte, error) {
	for _, entry := range state.Steps {
		for _, value := range entry.Step.Add {
			registerSnapshotType(value)
		}
	}

	var payload bytes.Buffer
	if err := gob.NewEncoder(&payload).Encode(state); err != nil {
		return nil, err
	}

	body := payload.Bytes()
	out := make([]byte, 0, len(snapshotMagic)+8+snapshotHashSize+len(body))
	out = append(out, snapshotMagic...)
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(body)))
	out = append(out, length[:]...)
	sum := sha256.Sum256(body)
	out = append(out, sum[:]...)
	out = append(out, body...)
	return out, nil
}

func registerSnapshotType(value any) {
	if value == nil {
		return
	}
	registerSnapshotReflect(reflect.ValueOf(value))
}

func registerSnapshotReflect(value reflect.Value) {
	if !value.IsValid() {
		return
	}

	kind := value.Kind()
	if kind == reflect.Interface {
		if !value.IsNil() {
			registerSnapshotReflect(value.Elem())
		}
		return
	}
	if kind == reflect.Chan || kind == reflect.Func || kind == reflect.UnsafePointer {
		return
	}

	typeOfValue := value.Type()
	snapshotTypeRegistry.Lock()
	if !snapshotTypeRegistry.seen[typeOfValue] {
		snapshotTypeRegistry.seen[typeOfValue] = true
		func() {
			defer func() { _ = recover() }()
			gob.Register(reflect.Zero(typeOfValue).Interface())
		}()
	}
	snapshotTypeRegistry.Unlock()

	switch kind {
	case reflect.Map:
		iter := value.MapRange()
		for iter.Next() {
			registerSnapshotReflect(iter.Key())
			registerSnapshotReflect(iter.Value())
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			registerSnapshotReflect(value.Index(i))
		}
	case reflect.Pointer:
		if !value.IsNil() {
			registerSnapshotReflect(value.Elem())
		}
	}
}

func decodeSnapshot(data []byte) (state snapshotState, err error) {
	defer func() {
		if recover() != nil {
			state = snapshotState{}
			err = ErrBadSnapshot
		}
	}()

	headerLen := len(snapshotMagic) + 8 + snapshotHashSize
	if len(data) < headerLen || !bytes.Equal(data[:len(snapshotMagic)], snapshotMagic) {
		return snapshotState{}, ErrBadSnapshot
	}

	lengthOffset := len(snapshotMagic)
	payloadLen := binary.BigEndian.Uint64(data[lengthOffset : lengthOffset+8])
	if payloadLen > uint64(len(data)-headerLen) ||
		int(payloadLen) != len(data)-headerLen {
		return snapshotState{}, ErrBadSnapshot
	}

	hashOffset := lengthOffset + 8
	bodyOffset := hashOffset + snapshotHashSize
	body := data[bodyOffset:]
	sum := sha256.Sum256(body)
	if !bytes.Equal(data[hashOffset:hashOffset+snapshotHashSize], sum[:]) {
		return snapshotState{}, ErrBadSnapshot
	}

	if err := gob.NewDecoder(bytes.NewReader(body)).Decode(&state); err != nil {
		return snapshotState{}, ErrBadSnapshot
	}
	return state, nil
}

func validateSnapshot(state snapshotState) (StepperConfig, map[int]Step, error) {
	cfg := state.Config
	if cfg.MaxPayloadBytes <= 0 ||
		cfg.MaxStepFields <= 0 ||
		cfg.MaxChain <= 0 ||
		cfg.MaxJump <= 0 ||
		cfg.MaxJump > cfg.MaxChain {
		return StepperConfig{}, nil, ErrBadSnapshot
	}
	if state.Current < 1 ||
		state.Current-1 != len(state.Steps) ||
		len(state.Steps) > cfg.MaxChain {
		return StepperConfig{}, nil, ErrBadSnapshot
	}

	steps := make(map[int]Step, len(state.Steps))
	for i, entry := range state.Steps {
		from := i + 1
		if entry.From != from {
			return StepperConfig{}, nil, ErrBadSnapshot
		}
		width := stepWidth(entry.Step)
		if width == 0 || width > cfg.MaxStepFields {
			return StepperConfig{}, nil, ErrBadSnapshot
		}
		steps[from] = cloneStep(entry.Step)
	}
	return cfg, steps, nil
}
