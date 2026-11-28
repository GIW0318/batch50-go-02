package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

type Metrics struct {
	AV  string
	AC  string
	PR  string
	UI  string
	S   string
	C   string
	I   string
	A   string
	E   string
	RL  string
	RC  string
	MAV string
	MAC string
	MPR string
	MUI string
	MS  string
	MC  string
	MI  string
	MA  string
	CR  string
	IR  string
	AR  string
}

type Env struct {
	Profile string
	MAV     string
	MAC     string
	MPR     string
	MUI     string
	MS      string
	MC      string
	MI      string
	MA      string
	CR      string
	IR      string
	AR      string
}

type Factor struct {
	Metric string
	Value  string
	Weight float64
	Note   string
}

type Config struct {
	MaxProfiles      int
	MaxCachedVectors int
}

var (
	ErrEmptyVector     = errors.New("vector is empty")
	ErrBadPrefix       = errors.New("vector prefix must be CVSS:3.1")
	ErrMalformedVector = errors.New("vector is malformed")
	ErrUnknownMetric   = errors.New("unknown metric")
	ErrDuplicateMetric = errors.New("duplicate metric")
	ErrMissingMetric   = errors.New("missing base metric")
	ErrBadMetricValue  = errors.New("invalid metric value")
	ErrScoreRange      = errors.New("score is out of range")
	ErrBlankProfile    = errors.New("profile name is required")
	ErrProfileExists   = errors.New("profile already registered")
	ErrProfileUnknown  = errors.New("profile not registered")
	ErrProfileLimit    = errors.New("profile limit reached")
	ErrBadSnapshot     = errors.New("invalid calculator snapshot")
)

type CvssVectorCalculator struct {
	mu       sync.Mutex
	cfg      Config
	profiles map[string]Env
	cache    map[string]Metrics
	order    []string
}

type metricDefinition struct {
	name string
	base bool
	get  func(Metrics) string
	set  func(*Metrics, string)
}

var metricDefinitions = []metricDefinition{
	{name: "AV", base: true, get: func(m Metrics) string { return m.AV }, set: func(m *Metrics, v string) { m.AV = v }},
	{name: "AC", base: true, get: func(m Metrics) string { return m.AC }, set: func(m *Metrics, v string) { m.AC = v }},
	{name: "PR", base: true, get: func(m Metrics) string { return m.PR }, set: func(m *Metrics, v string) { m.PR = v }},
	{name: "UI", base: true, get: func(m Metrics) string { return m.UI }, set: func(m *Metrics, v string) { m.UI = v }},
	{name: "S", base: true, get: func(m Metrics) string { return m.S }, set: func(m *Metrics, v string) { m.S = v }},
	{name: "C", base: true, get: func(m Metrics) string { return m.C }, set: func(m *Metrics, v string) { m.C = v }},
	{name: "I", base: true, get: func(m Metrics) string { return m.I }, set: func(m *Metrics, v string) { m.I = v }},
	{name: "A", base: true, get: func(m Metrics) string { return m.A }, set: func(m *Metrics, v string) { m.A = v }},
	{name: "E", get: func(m Metrics) string { return m.E }, set: func(m *Metrics, v string) { m.E = v }},
	{name: "RL", get: func(m Metrics) string { return m.RL }, set: func(m *Metrics, v string) { m.RL = v }},
	{name: "RC", get: func(m Metrics) string { return m.RC }, set: func(m *Metrics, v string) { m.RC = v }},
	{name: "MAV", get: func(m Metrics) string { return m.MAV }, set: func(m *Metrics, v string) { m.MAV = v }},
	{name: "MAC", get: func(m Metrics) string { return m.MAC }, set: func(m *Metrics, v string) { m.MAC = v }},
	{name: "MPR", get: func(m Metrics) string { return m.MPR }, set: func(m *Metrics, v string) { m.MPR = v }},
	{name: "MUI", get: func(m Metrics) string { return m.MUI }, set: func(m *Metrics, v string) { m.MUI = v }},
	{name: "MS", get: func(m Metrics) string { return m.MS }, set: func(m *Metrics, v string) { m.MS = v }},
	{name: "MC", get: func(m Metrics) string { return m.MC }, set: func(m *Metrics, v string) { m.MC = v }},
	{name: "MI", get: func(m Metrics) string { return m.MI }, set: func(m *Metrics, v string) { m.MI = v }},
	{name: "MA", get: func(m Metrics) string { return m.MA }, set: func(m *Metrics, v string) { m.MA = v }},
	{name: "CR", get: func(m Metrics) string { return m.CR }, set: func(m *Metrics, v string) { m.CR = v }},
	{name: "IR", get: func(m Metrics) string { return m.IR }, set: func(m *Metrics, v string) { m.IR = v }},
	{name: "AR", get: func(m Metrics) string { return m.AR }, set: func(m *Metrics, v string) { m.AR = v }},
}

var metricDefinitionsByName = func() map[string]metricDefinition {
	defs := make(map[string]metricDefinition, len(metricDefinitions))
	for _, def := range metricDefinitions {
		defs[def.name] = def
	}
	return defs
}()

var allowedMetricValues = map[string]map[string]struct{}{
	"AV":  {"N": {}, "A": {}, "L": {}, "P": {}},
	"AC":  {"L": {}, "H": {}},
	"PR":  {"N": {}, "L": {}, "H": {}},
	"UI":  {"N": {}, "R": {}},
	"S":   {"U": {}, "C": {}},
	"C":   {"H": {}, "L": {}, "N": {}},
	"I":   {"H": {}, "L": {}, "N": {}},
	"A":   {"H": {}, "L": {}, "N": {}},
	"E":   {"X": {}, "U": {}, "P": {}, "F": {}, "H": {}},
	"RL":  {"X": {}, "O": {}, "T": {}, "W": {}, "U": {}},
	"RC":  {"X": {}, "U": {}, "R": {}, "C": {}},
	"MAV": {"X": {}, "N": {}, "A": {}, "L": {}, "P": {}},
	"MAC": {"X": {}, "L": {}, "H": {}},
	"MPR": {"X": {}, "N": {}, "L": {}, "H": {}},
	"MUI": {"X": {}, "N": {}, "R": {}},
	"MS":  {"X": {}, "U": {}, "C": {}},
	"MC":  {"X": {}, "H": {}, "L": {}, "N": {}},
	"MI":  {"X": {}, "H": {}, "L": {}, "N": {}},
	"MA":  {"X": {}, "H": {}, "L": {}, "N": {}},
	"CR":  {"X": {}, "H": {}, "M": {}, "L": {}},
	"IR":  {"X": {}, "H": {}, "M": {}, "L": {}},
	"AR":  {"X": {}, "H": {}, "M": {}, "L": {}},
}

func NewCvssVectorCalculator(cfg Config) *CvssVectorCalculator {
	if cfg.MaxProfiles < 0 {
		cfg.MaxProfiles = 0
	}
	if cfg.MaxCachedVectors < 0 {
		cfg.MaxCachedVectors = 0
	}
	return &CvssVectorCalculator{
		cfg:      cfg,
		profiles: make(map[string]Env),
		cache:    make(map[string]Metrics),
	}
}

func (c *CvssVectorCalculator) Parse(vector string) (Metrics, error) {
	metrics, err := parseVector(vector)
	if err != nil {
		return Metrics{}, err
	}

	c.mu.Lock()
	c.touchCache(canonicalVector(metrics, true), metrics)
	c.mu.Unlock()
	return metrics, nil
}

func (c *CvssVectorCalculator) BaseScore(m Metrics) (float64, error) {
	m = normalizeMetrics(m)
	if err := validateMetrics(m); err != nil {
		return 0, err
	}
	return baseScore(m), nil
}

func (c *CvssVectorCalculator) TemporalScore(m Metrics) (float64, error) {
	m = normalizeMetrics(m)
	if err := validateMetrics(m); err != nil {
		return 0, err
	}

	base := baseScore(m)
	score := base * temporalMultiplier("E", m.E) * temporalMultiplier("RL", m.RL) * temporalMultiplier("RC", m.RC)
	return roundUpOneDecimal(score), nil
}

func (c *CvssVectorCalculator) EnvironmentalScore(m Metrics, env Env) (float64, error) {
	m = normalizeMetrics(m)
	if err := validateMetrics(m); err != nil {
		return 0, err
	}

	effective, err := c.resolveEnvironment(m, env)
	if err != nil {
		return 0, err
	}

	scope := firstSpecified(effective.MS, m.S)
	modifiedImpact := 1 - (1-impactWeight(effective.MC)*requirementWeight(effective.CR))*
		(1-impactWeight(effective.MI)*requirementWeight(effective.IR))*
		(1-impactWeight(effective.MA)*requirementWeight(effective.AR))

	var impact float64
	if scope == "C" {
		impact = 7.52*(modifiedImpact-0.029) - 3.25*math.Pow(modifiedImpact-0.02, 15)
	} else {
		impact = 6.42 * modifiedImpact
	}
	if impact <= 0 {
		return 0, nil
	}

	exploitability := 8.22 * attackVectorWeight(effective.MAV) * attackComplexityWeight(effective.MAC) *
		privilegesRequiredWeight(effective.MPR, scope) * userInteractionWeight(effective.MUI)

	var score float64
	if scope == "C" {
		score = math.Min(1.08*(impact+exploitability), 10)
	} else {
		score = math.Min(impact+exploitability, 10)
	}
	score = roundUpOneDecimal(score)
	score *= temporalMultiplier("E", m.E) * temporalMultiplier("RL", m.RL) * temporalMultiplier("RC", m.RC)
	return roundUpOneDecimal(score), nil
}

func (c *CvssVectorCalculator) Severity(score float64) string {
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 10 {
		return "unknown"
	}
	switch {
	case score == 0:
		return "none"
	case score < 4:
		return "low"
	case score < 7:
		return "medium"
	case score < 9:
		return "high"
	default:
		return "critical"
	}
}

func (c *CvssVectorCalculator) Normalize(vector string) (string, error) {
	metrics, err := c.Parse(vector)
	if err != nil {
		return "", err
	}
	return canonicalVector(metrics, false), nil
}

func (c *CvssVectorCalculator) Explain(m Metrics) ([]Factor, error) {
	m = normalizeMetrics(m)
	if err := validateMetrics(m); err != nil {
		return nil, err
	}

	factors := make([]Factor, 0, len(metricDefinitions))
	for _, def := range metricDefinitions {
		value := def.get(m)
		if value == "" || value == "X" {
			continue
		}
		scope := m.S
		if def.name == "MPR" {
			scope = firstSpecified(m.MS, m.S)
		}
		factors = append(factors, Factor{
			Metric: def.name,
			Value:  value,
			Weight: explainedWeight(def.name, value, scope),
		})
	}
	return factors, nil
}

func (c *CvssVectorCalculator) RegisterProfile(name string, env Env) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrBlankProfile
	}

	normalized, err := normalizeEnv(env)
	if err != nil {
		return err
	}
	normalized.Profile = ""

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.profiles[name]; exists {
		return ErrProfileExists
	}
	if len(c.profiles) >= c.cfg.MaxProfiles {
		return ErrProfileLimit
	}
	c.profiles[name] = normalized
	return nil
}

func (c *CvssVectorCalculator) Compare(a, b string) (int, error) {
	aMetrics, err := c.Parse(a)
	if err != nil {
		return 0, err
	}
	bMetrics, err := c.Parse(b)
	if err != nil {
		return 0, err
	}

	aScore := baseScore(aMetrics)
	bScore := baseScore(bMetrics)
	switch {
	case aScore < bScore:
		return -1, nil
	case aScore > bScore:
		return 1, nil
	}

	aNormalized := canonicalVector(aMetrics, false)
	bNormalized := canonicalVector(bMetrics, false)
	switch {
	case aNormalized < bNormalized:
		return -1, nil
	case aNormalized > bNormalized:
		return 1, nil
	default:
		return 0, nil
	}
}

func (c *CvssVectorCalculator) Cached() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.cache)
}

type snapshotCacheEntry struct {
	Key     string  `json:"key"`
	Metrics Metrics `json:"metrics"`
}

type calculatorSnapshot struct {
	Version  int                  `json:"version"`
	Config   Config               `json:"config"`
	Profiles map[string]Env       `json:"profiles"`
	Cache    []snapshotCacheEntry `json:"cache"`
	Order    []string             `json:"order"`
}

func (c *CvssVectorCalculator) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	profiles := make(map[string]Env, len(c.profiles))
	for name, env := range c.profiles {
		profiles[name] = env
	}

	cache := make([]snapshotCacheEntry, 0, len(c.order))
	for _, key := range c.order {
		if metrics, ok := c.cache[key]; ok {
			cache = append(cache, snapshotCacheEntry{Key: key, Metrics: metrics})
		}
	}
	order := append([]string(nil), c.order...)

	return json.Marshal(calculatorSnapshot{
		Version:  1,
		Config:   c.cfg,
		Profiles: profiles,
		Cache:    cache,
		Order:    order,
	})
}

func (c *CvssVectorCalculator) Restore(data []byte) error {
	var snapshot calculatorSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != 1 {
		return fmt.Errorf("%w: unsupported version", ErrBadSnapshot)
	}
	if snapshot.Config.MaxProfiles < 0 || snapshot.Config.MaxCachedVectors < 0 {
		return fmt.Errorf("%w: invalid limits", ErrBadSnapshot)
	}
	if len(snapshot.Profiles) > snapshot.Config.MaxProfiles {
		return fmt.Errorf("%w: profile count exceeds limit", ErrBadSnapshot)
	}
	if len(snapshot.Cache) > snapshot.Config.MaxCachedVectors {
		return fmt.Errorf("%w: cache count exceeds limit", ErrBadSnapshot)
	}
	if len(snapshot.Order) != len(snapshot.Cache) {
		return fmt.Errorf("%w: cache order mismatch", ErrBadSnapshot)
	}

	profiles := make(map[string]Env, len(snapshot.Profiles))
	for name, env := range snapshot.Profiles {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || trimmed != name {
			return fmt.Errorf("%w: invalid profile name", ErrBadSnapshot)
		}
		normalized, err := normalizeEnv(env)
		if err != nil {
			return fmt.Errorf("%w: invalid profile %q", ErrBadSnapshot, name)
		}
		normalized.Profile = ""
		profiles[name] = normalized
	}

	cache := make(map[string]Metrics, len(snapshot.Cache))
	for _, entry := range snapshot.Cache {
		metrics := normalizeMetrics(entry.Metrics)
		if err := validateMetrics(metrics); err != nil {
			return fmt.Errorf("%w: invalid cached vector", ErrBadSnapshot)
		}
		if entry.Key == "" || entry.Key != canonicalVector(metrics, true) {
			return fmt.Errorf("%w: cached vector key mismatch", ErrBadSnapshot)
		}
		if _, exists := cache[entry.Key]; exists {
			return fmt.Errorf("%w: duplicate cached vector", ErrBadSnapshot)
		}
		cache[entry.Key] = metrics
	}

	order := append([]string(nil), snapshot.Order...)
	seenOrder := make(map[string]struct{}, len(order))
	for _, key := range order {
		if _, exists := cache[key]; !exists {
			return fmt.Errorf("%w: cache order references unknown key", ErrBadSnapshot)
		}
		if _, exists := seenOrder[key]; exists {
			return fmt.Errorf("%w: duplicate cache order key", ErrBadSnapshot)
		}
		seenOrder[key] = struct{}{}
	}

	c.mu.Lock()
	c.cfg = snapshot.Config
	c.profiles = profiles
	c.cache = cache
	c.order = order
	c.mu.Unlock()
	return nil
}

func parseVector(vector string) (Metrics, error) {
	trimmed := strings.TrimSpace(vector)
	if trimmed == "" {
		return Metrics{}, ErrEmptyVector
	}

	parts := strings.Split(strings.ToUpper(trimmed), "/")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) != "CVSS:3.1" {
		return Metrics{}, ErrBadPrefix
	}

	var metrics Metrics
	seen := make(map[string]struct{}, len(parts)-1)
	for _, part := range parts[1:] {
		separator := strings.IndexByte(part, ':')
		if separator < 0 {
			return Metrics{}, fmt.Errorf("%w: segment %q has no colon", ErrMalformedVector, part)
		}
		name := strings.TrimSpace(part[:separator])
		value := strings.TrimSpace(part[separator+1:])
		if name == "" || value == "" {
			return Metrics{}, fmt.Errorf("%w: empty metric name or value", ErrMalformedVector)
		}

		definition, ok := metricDefinitionsByName[name]
		if !ok {
			return Metrics{}, fmt.Errorf("%w: %s", ErrUnknownMetric, name)
		}
		if _, exists := seen[name]; exists {
			return Metrics{}, fmt.Errorf("%w: %s", ErrDuplicateMetric, name)
		}
		seen[name] = struct{}{}
		definition.set(&metrics, value)
	}

	if err := validateMetrics(metrics); err != nil {
		return Metrics{}, err
	}
	return metrics, nil
}

func normalizeMetrics(metrics Metrics) Metrics {
	for _, definition := range metricDefinitions {
		value := strings.ToUpper(strings.TrimSpace(definition.get(metrics)))
		definition.set(&metrics, value)
	}
	return metrics
}

func validateMetrics(metrics Metrics) error {
	for _, definition := range metricDefinitions {
		if definition.base && definition.get(metrics) == "" {
			return fmt.Errorf("%w: %s", ErrMissingMetric, definition.name)
		}
	}

	for _, definition := range metricDefinitions {
		value := definition.get(metrics)
		if value == "" {
			continue
		}
		if value == "X" {
			if definition.base {
				return fmt.Errorf("%w: %s=X", ErrBadMetricValue, definition.name)
			}
			continue
		}
		allowed, ok := allowedMetricValues[definition.name]
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownMetric, definition.name)
		}
		if _, ok := allowed[value]; !ok {
			return fmt.Errorf("%w: %s=%s", ErrBadMetricValue, definition.name, value)
		}
	}
	return nil
}

func canonicalVector(metrics Metrics, includeUnspecified bool) string {
	var builder strings.Builder
	builder.WriteString("CVSS:3.1")
	for _, definition := range metricDefinitions {
		value := definition.get(metrics)
		if value == "" || (!includeUnspecified && value == "X") {
			continue
		}
		builder.WriteByte('/')
		builder.WriteString(definition.name)
		builder.WriteByte(':')
		builder.WriteString(value)
	}
	return builder.String()
}

func normalizeEnv(env Env) (Env, error) {
	env.Profile = strings.TrimSpace(env.Profile)
	fields := []struct {
		name  string
		value *string
	}{
		{"MAV", &env.MAV}, {"MAC", &env.MAC}, {"MPR", &env.MPR}, {"MUI", &env.MUI},
		{"MS", &env.MS}, {"MC", &env.MC}, {"MI", &env.MI}, {"MA", &env.MA},
		{"CR", &env.CR}, {"IR", &env.IR}, {"AR", &env.AR},
	}
	for _, field := range fields {
		*field.value = strings.ToUpper(strings.TrimSpace(*field.value))
		value := *field.value
		if value == "" {
			continue
		}
		allowed := allowedMetricValues[field.name]
		if _, ok := allowed[value]; !ok {
			return Env{}, fmt.Errorf("%w: %s=%s", ErrBadMetricValue, field.name, value)
		}
	}
	return env, nil
}

func (c *CvssVectorCalculator) resolveEnvironment(metrics Metrics, env Env) (Env, error) {
	explicit, err := normalizeEnv(env)
	if err != nil {
		return Env{}, err
	}

	var profile Env
	if explicit.Profile != "" {
		c.mu.Lock()
		profile, err = lookupProfile(c.profiles, explicit.Profile)
		c.mu.Unlock()
		if err != nil {
			return Env{}, err
		}
	}

	effective := Env{
		MAV: metrics.MAV, MAC: metrics.MAC, MPR: metrics.MPR, MUI: metrics.MUI,
		MS: metrics.MS, MC: metrics.MC, MI: metrics.MI, MA: metrics.MA,
		CR: metrics.CR, IR: metrics.IR, AR: metrics.AR,
	}
	fillMissingEnv(&effective, profile)
	overrideEnv(&effective, explicit)

	return Env{
		MAV: firstSpecified(effective.MAV, metrics.AV),
		MAC: firstSpecified(effective.MAC, metrics.AC),
		MPR: firstSpecified(effective.MPR, metrics.PR),
		MUI: firstSpecified(effective.MUI, metrics.UI),
		MS:  firstSpecified(effective.MS, metrics.S),
		MC:  firstSpecified(effective.MC, metrics.C),
		MI:  firstSpecified(effective.MI, metrics.I),
		MA:  firstSpecified(effective.MA, metrics.A),
		CR:  firstSpecified(effective.CR, "1.0"),
		IR:  firstSpecified(effective.IR, "1.0"),
		AR:  firstSpecified(effective.AR, "1.0"),
	}, nil
}

func lookupProfile(profiles map[string]Env, name string) (Env, error) {
	profile, ok := profiles[name]
	if !ok {
		return Env{}, fmt.Errorf("%w: %s", ErrProfileUnknown, name)
	}
	return profile, nil
}

func fillMissingEnv(target *Env, source Env) {
	setIfMissing(&target.MAV, source.MAV)
	setIfMissing(&target.MAC, source.MAC)
	setIfMissing(&target.MPR, source.MPR)
	setIfMissing(&target.MUI, source.MUI)
	setIfMissing(&target.MS, source.MS)
	setIfMissing(&target.MC, source.MC)
	setIfMissing(&target.MI, source.MI)
	setIfMissing(&target.MA, source.MA)
	setIfMissing(&target.CR, source.CR)
	setIfMissing(&target.IR, source.IR)
	setIfMissing(&target.AR, source.AR)
}

func overrideEnv(target *Env, source Env) {
	setIfSpecified(&target.MAV, source.MAV)
	setIfSpecified(&target.MAC, source.MAC)
	setIfSpecified(&target.MPR, source.MPR)
	setIfSpecified(&target.MUI, source.MUI)
	setIfSpecified(&target.MS, source.MS)
	setIfSpecified(&target.MC, source.MC)
	setIfSpecified(&target.MI, source.MI)
	setIfSpecified(&target.MA, source.MA)
	setIfSpecified(&target.CR, source.CR)
	setIfSpecified(&target.IR, source.IR)
	setIfSpecified(&target.AR, source.AR)
}

func setIfMissing(target *string, value string) {
	if !isSpecified(*target) && isSpecified(value) {
		*target = value
	}
}

func setIfSpecified(target *string, value string) {
	if isSpecified(value) {
		*target = value
	}
}

func isSpecified(value string) bool {
	return value != "" && value != "X"
}

func firstSpecified(values ...string) string {
	for _, value := range values {
		if isSpecified(value) {
			return value
		}
	}
	return ""
}

func (c *CvssVectorCalculator) touchCache(key string, metrics Metrics) {
	if _, exists := c.cache[key]; exists {
		c.cache[key] = metrics
		c.moveCacheKeyToEnd(key)
		return
	}
	if c.cfg.MaxCachedVectors <= 0 {
		return
	}

	c.cache[key] = metrics
	c.order = append(c.order, key)
	for len(c.order) > c.cfg.MaxCachedVectors {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.cache, oldest)
	}
}

func (c *CvssVectorCalculator) moveCacheKeyToEnd(key string) {
	for index, candidate := range c.order {
		if candidate != key {
			continue
		}
		copy(c.order[index:], c.order[index+1:])
		c.order[len(c.order)-1] = key
		return
	}
	c.order = append(c.order, key)
}

func baseScore(metrics Metrics) float64 {
	impactSubscore := 1 - (1-impactWeight(metrics.C))*(1-impactWeight(metrics.I))*(1-impactWeight(metrics.A))
	var impact float64
	if metrics.S == "C" {
		impact = 7.52*(impactSubscore-0.029) - 3.25*math.Pow(impactSubscore-0.02, 15)
	} else {
		impact = 6.42 * impactSubscore
	}
	if impact <= 0 {
		return 0
	}

	exploitability := 8.22 * attackVectorWeight(metrics.AV) * attackComplexityWeight(metrics.AC) *
		privilegesRequiredWeight(metrics.PR, metrics.S) * userInteractionWeight(metrics.UI)
	if metrics.S == "C" {
		return roundUpOneDecimal(math.Min(1.08*(impact+exploitability), 10))
	}
	return roundUpOneDecimal(math.Min(impact+exploitability, 10))
}

func roundUpOneDecimal(score float64) float64 {
	if math.IsNaN(score) || score <= 0 {
		return 0
	}
	if score > 10 {
		score = 10
	}

	scaled := score * 10
	nearest := math.Round(scaled)
	if math.Abs(scaled-nearest) <= 1e-9*math.Max(1, math.Abs(scaled)) {
		scaled = nearest
	}
	return math.Min(math.Ceil(scaled)/10, 10)
}

func attackVectorWeight(value string) float64 {
	switch value {
	case "N":
		return 0.85
	case "A":
		return 0.62
	case "L":
		return 0.55
	case "P":
		return 0.2
	default:
		return 0
	}
}

func attackComplexityWeight(value string) float64 {
	switch value {
	case "L":
		return 0.77
	case "H":
		return 0.44
	default:
		return 0
	}
}

func privilegesRequiredWeight(value, scope string) float64 {
	if scope == "C" {
		switch value {
		case "N":
			return 0.85
		case "L":
			return 0.68
		case "H":
			return 0.5
		}
		return 0
	}

	switch value {
	case "N":
		return 0.85
	case "L":
		return 0.62
	case "H":
		return 0.27
	default:
		return 0
	}
}

func userInteractionWeight(value string) float64 {
	switch value {
	case "N":
		return 0.85
	case "R":
		return 0.62
	default:
		return 0
	}
}

func impactWeight(value string) float64 {
	switch value {
	case "H":
		return 0.56
	case "L":
		return 0.22
	case "N":
		return 0
	default:
		return 0
	}
}

func requirementWeight(value string) float64 {
	switch value {
	case "H":
		return 1.5
	case "M":
		return 1.0
	case "L":
		return 0.5
	default:
		return 1.0
	}
}

func temporalMultiplier(metric, value string) float64 {
	if !isSpecified(value) {
		return 1.0
	}
	switch metric {
	case "E":
		switch value {
		case "U":
			return 0.91
		case "P":
			return 0.94
		case "F":
			return 0.97
		case "H":
			return 1.0
		}
	case "RL":
		switch value {
		case "O":
			return 0.95
		case "T":
			return 0.96
		case "W":
			return 0.97
		case "U":
			return 1.0
		}
	case "RC":
		switch value {
		case "U":
			return 0.92
		case "R":
			return 0.96
		case "C":
			return 1.0
		}
	}
	return 1.0
}

func explainedWeight(metric, value, scope string) float64 {
	switch metric {
	case "AV", "MAV":
		return attackVectorWeight(value)
	case "AC", "MAC":
		return attackComplexityWeight(value)
	case "PR", "MPR":
		return privilegesRequiredWeight(value, scope)
	case "UI", "MUI":
		return userInteractionWeight(value)
	case "S", "MS":
		if value == "C" {
			return 1.08
		}
		return 1.0
	case "C", "I", "A", "MC", "MI", "MA":
		return impactWeight(value)
	case "E", "RL", "RC":
		return temporalMultiplier(metric, value)
	case "CR", "IR", "AR":
		return requirementWeight(value)
	default:
		return 0
	}
}
