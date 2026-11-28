package task

import (
	"encoding/json"
	"errors"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
	"sync"
)

type Level int

const (
	LevelNone Level = iota
	LevelLow
	LevelMedium
	LevelHigh
	LevelCritical
)

type Budget struct {
	MaxPatternLen int
	MaxGroups     int
	MaxAudits     int
}

type Finding struct {
	ID             string
	Pattern        string
	Level          Level
	Reasons        []string
	Degraded       bool
	Suppressed     bool
	SuppressReason string
	Score          int
}

var (
	ErrBlankRuleID       = errors.New("rule id is required")
	ErrBlankPattern      = errors.New("pattern is required")
	ErrDuplicateRule     = errors.New("rule already exists")
	ErrRuleNotFound      = errors.New("rule not found")
	ErrBadPattern        = errors.New("pattern does not compile")
	ErrPatternTooLong    = errors.New("pattern exceeds length budget")
	ErrGroupLimit        = errors.New("capture group limit reached")
	ErrBadBudget         = errors.New("invalid audit budget")
	ErrRuleDegraded      = errors.New("rule degraded by audit budget")
	ErrSuppressed        = errors.New("rule is suppressed")
	ErrBlankReason       = errors.New("suppress reason is required")
	ErrAlreadySuppressed = errors.New("rule already suppressed")
	ErrBadSnapshot       = errors.New("invalid rule snapshot")
)

type RedosPatternAuditor struct {
	mu         sync.Mutex
	budget     Budget
	rules      map[string]string
	findings   map[string]Finding
	suppressed map[string]string
	audits     int
}

func NewRedosPatternAuditor(b Budget) *RedosPatternAuditor {
	return &RedosPatternAuditor{
		budget:     b,
		rules:      make(map[string]string),
		findings:   make(map[string]Finding),
		suppressed: make(map[string]string),
	}
}

func (a *RedosPatternAuditor) AddRule(id, pattern string) error {
	if strings.TrimSpace(id) == "" {
		return ErrBlankRuleID
	}
	if strings.TrimSpace(pattern) == "" {
		return ErrBlankPattern
	}

	if _, err := regexp.Compile(pattern); err != nil {
		return ErrBadPattern
	}
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ErrBadPattern
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.rules[id]; exists {
		return ErrDuplicateRule
	}
	if len(pattern) > a.budget.MaxPatternLen {
		return ErrPatternTooLong
	}
	if parsed.MaxCap() > a.budget.MaxGroups {
		return ErrGroupLimit
	}

	a.rules[id] = pattern
	return nil
}

func (a *RedosPatternAuditor) Analyze(id string) (Finding, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pattern, exists := a.rules[id]
	if !exists {
		return Finding{}, ErrRuleNotFound
	}

	a.audits++
	degraded := a.audits > a.budget.MaxAudits
	level, reasons, score := assessRisk(pattern)
	if degraded {
		reasons = append(reasons, "audit budget exhausted; rule is degraded and compilation is blocked")
	}

	finding := Finding{
		ID:       id,
		Pattern:  pattern,
		Level:    level,
		Reasons:  reasons,
		Degraded: degraded,
		Score:    score,
	}
	if reason, ok := a.suppressed[id]; ok {
		finding.Suppressed = true
		finding.SuppressReason = reason
	}
	a.findings[id] = finding
	return cloneFinding(finding), nil
}

func (a *RedosPatternAuditor) Risk(id string) Level {
	a.mu.Lock()
	defer a.mu.Unlock()

	finding, ok := a.findings[id]
	if !ok {
		return LevelNone
	}
	return finding.Level
}

func (a *RedosPatternAuditor) Rewrite(id string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pattern, exists := a.rules[id]
	if !exists {
		return "", ErrRuleNotFound
	}
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", ErrBadPattern
	}
	if !hasNestedUnboundedQuantifier(parsed) {
		return pattern, nil
	}

	rewritten := rewriteNestedSource(pattern)
	if rewritten == pattern {
		rewritten = rewriteNestedTree(parsed).String()
	}
	return rewritten, nil
}

func (a *RedosPatternAuditor) SetBudget(b Budget) error {
	if b.MaxPatternLen <= 0 || b.MaxGroups <= 0 || b.MaxAudits <= 0 {
		return ErrBadBudget
	}

	a.mu.Lock()
	a.budget = b
	a.mu.Unlock()
	return nil
}

func (a *RedosPatternAuditor) Compile(id string) (*regexp.Regexp, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pattern, exists := a.rules[id]
	if !exists {
		return nil, ErrRuleNotFound
	}
	if _, ok := a.suppressed[id]; ok {
		return nil, ErrSuppressed
	}
	if finding, ok := a.findings[id]; ok && finding.Degraded {
		return nil, ErrRuleDegraded
	}

	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, ErrBadPattern
	}
	return re, nil
}

func (a *RedosPatternAuditor) Report() []Finding {
	a.mu.Lock()
	defer a.mu.Unlock()

	report := make([]Finding, 0, len(a.rules))
	for id, pattern := range a.rules {
		finding, ok := a.findings[id]
		if ok {
			finding = cloneFinding(finding)
			finding.Pattern = pattern
		} else {
			finding = Finding{
				ID:      id,
				Pattern: pattern,
				Level:   LevelNone,
				Reasons: []string{"rule has not been analyzed"},
			}
		}
		if reason, suppressed := a.suppressed[id]; suppressed {
			finding.Suppressed = true
			finding.SuppressReason = reason
		}
		report = append(report, finding)
	}

	sort.Slice(report, func(i, j int) bool {
		if report[i].Level != report[j].Level {
			return report[i].Level > report[j].Level
		}
		return report[i].ID < report[j].ID
	})
	return report
}

func (a *RedosPatternAuditor) Suppress(id, reason string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.rules[id]; !exists {
		return ErrRuleNotFound
	}
	if strings.TrimSpace(reason) == "" {
		return ErrBlankReason
	}
	if _, exists := a.suppressed[id]; exists {
		return ErrAlreadySuppressed
	}

	a.suppressed[id] = reason
	if finding, ok := a.findings[id]; ok {
		finding.Suppressed = true
		finding.SuppressReason = reason
		a.findings[id] = finding
	}
	return nil
}

const snapshotVersion = 1

type auditorSnapshot struct {
	Version    int                `json:"version"`
	Budget     Budget             `json:"budget"`
	Audits     int                `json:"audits"`
	Rules      map[string]string  `json:"rules"`
	Findings   map[string]Finding `json:"findings"`
	Suppressed map[string]string  `json:"suppressed"`
}

func (a *RedosPatternAuditor) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snapshot := auditorSnapshot{
		Version:    snapshotVersion,
		Budget:     a.budget,
		Audits:     a.audits,
		Rules:      make(map[string]string, len(a.rules)),
		Findings:   make(map[string]Finding, len(a.findings)),
		Suppressed: make(map[string]string, len(a.suppressed)),
	}
	for id, pattern := range a.rules {
		snapshot.Rules[id] = pattern
	}
	for id, finding := range a.findings {
		snapshot.Findings[id] = cloneFinding(finding)
	}
	for id, reason := range a.suppressed {
		snapshot.Suppressed[id] = reason
	}
	return json.Marshal(snapshot)
}

func (a *RedosPatternAuditor) Restore(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return ErrBadSnapshot
	}
	required := []string{"version", "budget", "audits", "rules", "findings", "suppressed"}
	for _, field := range required {
		if _, exists := fields[field]; !exists {
			return ErrBadSnapshot
		}
	}
	if len(fields) != len(required) {
		return ErrBadSnapshot
	}

	var snapshot auditorSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Budget.MaxPatternLen < 0 || snapshot.Budget.MaxGroups < 0 || snapshot.Budget.MaxAudits < 0 || snapshot.Audits < 0 {
		return ErrBadSnapshot
	}

	if snapshot.Rules == nil {
		snapshot.Rules = make(map[string]string)
	}
	if snapshot.Findings == nil {
		snapshot.Findings = make(map[string]Finding)
	}
	if snapshot.Suppressed == nil {
		snapshot.Suppressed = make(map[string]string)
	}

	for id, pattern := range snapshot.Rules {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(pattern) == "" {
			return ErrBadSnapshot
		}
		if _, err := regexp.Compile(pattern); err != nil {
			return ErrBadSnapshot
		}
	}
	for id, finding := range snapshot.Findings {
		pattern, exists := snapshot.Rules[id]
		if !exists || finding.ID != id || finding.Pattern != pattern || finding.Level < LevelNone || finding.Level > LevelCritical {
			return ErrBadSnapshot
		}
		if finding.Suppressed {
			if _, suppressed := snapshot.Suppressed[id]; !suppressed {
				return ErrBadSnapshot
			}
		}
		finding.Reasons = append([]string(nil), finding.Reasons...)
		snapshot.Findings[id] = finding
	}
	for id, reason := range snapshot.Suppressed {
		if _, exists := snapshot.Rules[id]; !exists || strings.TrimSpace(reason) == "" {
			return ErrBadSnapshot
		}
		if finding, ok := snapshot.Findings[id]; ok {
			finding.Suppressed = true
			finding.SuppressReason = reason
			snapshot.Findings[id] = finding
		}
	}

	a.mu.Lock()
	a.budget = snapshot.Budget
	a.audits = snapshot.Audits
	a.rules = snapshot.Rules
	a.findings = snapshot.Findings
	a.suppressed = snapshot.Suppressed
	a.mu.Unlock()
	return nil
}

func cloneFinding(f Finding) Finding {
	f.Reasons = append([]string(nil), f.Reasons...)
	return f
}

type riskAssessment struct {
	level   Level
	score   int
	reasons []string
}

func (r *riskAssessment) add(level Level, score int, reason string) {
	if level > r.level {
		r.level = level
	}
	if score > r.score {
		r.score = score
	}
	for _, existing := range r.reasons {
		if existing == reason {
			return
		}
	}
	r.reasons = append(r.reasons, reason)
}

func assessRisk(pattern string) (Level, []string, int) {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return LevelNone, []string{"pattern could not be parsed for risk analysis"}, 0
	}

	assessment := &riskAssessment{}
	assessRegexp(parsed, assessment)
	if assessment.level == LevelNone {
		assessment.add(LevelNone, 0, "no high-risk backtracking structure detected")
	}
	return assessment.level, assessment.reasons, assessment.score
}

func assessRegexp(re *syntax.Regexp, assessment *riskAssessment) {
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		assessQuantifier(re, assessment)
		if len(re.Sub) > 0 {
			assessRegexp(re.Sub[0], assessment)
		}
	case syntax.OpConcat:
		assessAdjacentQuantifiers(re, assessment)
		for _, sub := range re.Sub {
			assessRegexp(sub, assessment)
		}
	case syntax.OpCapture, syntax.OpAlternate:
		for _, sub := range re.Sub {
			assessRegexp(sub, assessment)
		}
	}
}

const (
	largeRepeatBound  = 256
	mediumRepeatBound = 16
	largeExpansion    = 65536
	infiniteExpansion = 1 << 20
)

func assessQuantifier(q *syntax.Regexp, assessment *riskAssessment) {
	if len(q.Sub) == 0 {
		return
	}
	if isEscapedStarQuantifier(q) {
		if isGroupedQuantifier(q) && isUnbounded(q) {
			assessment.add(LevelLow, 20, "unbounded repetition is applied to a group")
		}
		return
	}

	_, outerMax := quantifierBounds(q)
	innerUnbounded := containsUnboundedQuantifier(q.Sub[0])
	innerRepeat := containsSignificantRepeat(q.Sub[0])
	innerNullable := canMatchEmpty(q.Sub[0])

	if outerMax < 0 {
		switch {
		case innerNullable:
			assessment.add(LevelCritical, 100, "unbounded repetition contains a nullable inner expression")
		case innerUnbounded:
			assessment.add(LevelCritical, 100, "nested unbounded quantifiers can cause exponential backtracking")
		case innerRepeat:
			expansion := maxRepeatExpansion(q.Sub[0])
			switch {
			case expansion >= largeRepeatBound:
				assessment.add(LevelHigh, 80, "unbounded outer repetition surrounds a large bounded inner repetition")
			case expansion >= mediumRepeatBound:
				assessment.add(LevelMedium, 50, "unbounded outer repetition surrounds a repeated inner expression")
			default:
				assessment.add(LevelLow, 20, "unbounded outer repetition surrounds a small bounded inner repetition")
			}
		case isGroupedQuantifier(q):
			assessment.add(LevelLow, 20, "unbounded repetition is applied to a group")
		}
	} else if outerMax > 1 {
		switch {
		case innerNullable:
			assessment.add(LevelCritical, 100, "bounded outer repetition contains a nullable inner expression")
		case innerUnbounded:
			switch {
			case outerMax >= largeRepeatBound:
				assessment.add(LevelHigh, 75, "large bounded outer repetition contains an unbounded inner quantifier")
			case outerMax >= mediumRepeatBound:
				assessment.add(LevelMedium, 45, "bounded outer repetition contains an unbounded inner quantifier")
			default:
				assessment.add(LevelLow, 15, "small bounded outer repetition contains an unbounded inner quantifier")
			}
		case innerRepeat:
			expansion := saturatingMultiply(outerMax, maxRepeatExpansion(q.Sub[0]))
			switch {
			case expansion >= largeExpansion:
				assessment.add(LevelHigh, 70, "bounded repetition has a very large worst-case expansion")
			case expansion >= largeRepeatBound:
				assessment.add(LevelMedium, 45, "bounded repetition has a large worst-case expansion")
			case expansion > 1:
				assessment.add(LevelLow, 15, "bounded repetition has a repeated inner expression")
			}
		}
	}

	if hasAmbiguousAlternation(q.Sub[0]) {
		switch {
		case outerMax < 0:
			assessment.add(LevelHigh, 80, "ambiguous alternation prefix under repetition")
		case outerMax >= largeRepeatBound:
			assessment.add(LevelHigh, 75, "ambiguous alternation prefix under a large bounded repetition")
		case outerMax >= mediumRepeatBound:
			assessment.add(LevelMedium, 50, "ambiguous alternation prefix under a bounded repetition")
		case outerMax > 1:
			assessment.add(LevelLow, 20, "ambiguous alternation prefix under a small bounded repetition")
		}
	}
}

func assessAdjacentQuantifiers(concat *syntax.Regexp, assessment *riskAssessment) {
	previous := false
	for _, sub := range concat.Sub {
		q := directQuantifier(sub)
		significant := q != nil && !isEscapedStarQuantifier(q) && isSignificantQuantifier(q)
		if significant {
			if previous {
				assessment.add(LevelMedium, 50, "adjacent quantifiers can create ambiguous input partitions")
			}
			previous = true
		} else {
			previous = false
		}
	}
}

func directQuantifier(re *syntax.Regexp) *syntax.Regexp {
	for re != nil && re.Op == syntax.OpCapture && len(re.Sub) == 1 {
		re = re.Sub[0]
	}
	if isQuantifier(re) {
		return re
	}
	return nil
}

func isQuantifier(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		return true
	default:
		return false
	}
}

func isUnbounded(re *syntax.Regexp) bool {
	if !isQuantifier(re) {
		return false
	}
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus:
		return true
	case syntax.OpRepeat:
		return re.Max < 0
	default:
		return false
	}
}

func isSignificantQuantifier(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	min, max := quantifierBounds(re)
	if max < 0 {
		return true
	}
	return max > 1 && (max-min > 1 || max >= mediumRepeatBound)
}

func quantifierBounds(re *syntax.Regexp) (int, int) {
	if re == nil {
		return 0, 0
	}
	switch re.Op {
	case syntax.OpStar:
		return 0, -1
	case syntax.OpPlus:
		return 1, -1
	case syntax.OpQuest:
		return 0, 1
	case syntax.OpRepeat:
		return re.Min, re.Max
	default:
		return 0, 0
	}
}

func isEscapedStarQuantifier(re *syntax.Regexp) bool {
	if !isQuantifier(re) || len(re.Sub) == 0 {
		return false
	}
	return isEscapedStarExpression(re.Sub[0])
}

func isEscapedStarExpression(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	switch re.Op {
	case syntax.OpLiteral:
		if len(re.Rune) == 0 {
			return false
		}
		for _, r := range re.Rune {
			if r != '*' {
				return false
			}
		}
		return true
	case syntax.OpCapture, syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		return len(re.Sub) == 1 && isEscapedStarExpression(re.Sub[0])
	case syntax.OpConcat:
		if len(re.Sub) == 0 {
			return false
		}
		for _, sub := range re.Sub {
			if !isEscapedStarExpression(sub) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func isGroupedQuantifier(re *syntax.Regexp) bool {
	if len(re.Sub) == 0 {
		return false
	}
	atom := re.Sub[0]
	if atom.Op == syntax.OpCapture || atom.Op == syntax.OpConcat || atom.Op == syntax.OpAlternate {
		return true
	}
	return atom.Op == syntax.OpLiteral && len(atom.Rune) > 1
}

func containsUnboundedQuantifier(re *syntax.Regexp) bool {
	if isQuantifier(re) && !isEscapedStarQuantifier(re) && isUnbounded(re) {
		return true
	}
	for _, sub := range re.Sub {
		if containsUnboundedQuantifier(sub) {
			return true
		}
	}
	return false
}

func containsSignificantRepeat(re *syntax.Regexp) bool {
	if isQuantifier(re) && !isEscapedStarQuantifier(re) && isSignificantQuantifier(re) {
		return true
	}
	for _, sub := range re.Sub {
		if containsSignificantRepeat(sub) {
			return true
		}
	}
	return false
}

func canMatchEmpty(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	switch re.Op {
	case syntax.OpNoMatch:
		return false
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	case syntax.OpLiteral:
		return len(re.Rune) == 0
	case syntax.OpCapture:
		return len(re.Sub) == 1 && canMatchEmpty(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if !canMatchEmpty(sub) {
				return false
			}
		}
		return true
	case syntax.OpAlternate:
		for _, sub := range re.Sub {
			if canMatchEmpty(sub) {
				return true
			}
		}
		return false
	case syntax.OpStar, syntax.OpQuest:
		return true
	case syntax.OpPlus:
		return len(re.Sub) == 1 && canMatchEmpty(re.Sub[0])
	case syntax.OpRepeat:
		return re.Min == 0 || (len(re.Sub) == 1 && canMatchEmpty(re.Sub[0]))
	default:
		return false
	}
}

func maxRepeatExpansion(re *syntax.Regexp) int {
	if re == nil {
		return 0
	}
	if isQuantifier(re) && !isEscapedStarQuantifier(re) {
		_, max := quantifierBounds(re)
		own := max
		if own < 0 {
			own = infiniteExpansion
		}
		inner := 1
		if len(re.Sub) == 1 {
			inner = maxRepeatExpansion(re.Sub[0])
			if inner == 0 {
				inner = 1
			}
		}
		return saturatingMultiply(own, inner)
	}

	best := 1
	for _, sub := range re.Sub {
		expansion := maxRepeatExpansion(sub)
		if expansion > best {
			best = expansion
		}
	}
	return best
}

func saturatingMultiply(left, right int) int {
	if left <= 0 || right <= 0 {
		return 0
	}
	if left > infiniteExpansion/right {
		return infiniteExpansion
	}
	return left * right
}

func hasAmbiguousAlternation(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	if re.Op == syntax.OpAlternate {
		hasEmpty := false
		hasNonEmpty := false
		firstSets := make([][]runeRange, 0, len(re.Sub))
		for _, branch := range re.Sub {
			if canMatchEmpty(branch) {
				hasEmpty = true
			} else {
				hasNonEmpty = true
			}
			firstSets = append(firstSets, firstRanges(branch))
		}
		if hasEmpty && hasNonEmpty {
			return true
		}
		for i := 0; i < len(firstSets); i++ {
			for j := i + 1; j < len(firstSets); j++ {
				if runeRangesOverlap(firstSets[i], firstSets[j]) {
					return true
				}
			}
		}
	}
	for _, sub := range re.Sub {
		if hasAmbiguousAlternation(sub) {
			return true
		}
	}
	return false
}

type runeRange struct {
	low  rune
	high rune
}

func firstRanges(re *syntax.Regexp) []runeRange {
	if re == nil {
		return nil
	}
	switch re.Op {
	case syntax.OpLiteral:
		if len(re.Rune) == 0 {
			return nil
		}
		return []runeRange{{low: re.Rune[0], high: re.Rune[0]}}
	case syntax.OpCharClass:
		ranges := make([]runeRange, 0, len(re.Rune)/2)
		for i := 0; i+1 < len(re.Rune); i += 2 {
			ranges = append(ranges, runeRange{low: re.Rune[i], high: re.Rune[i+1]})
		}
		return ranges
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return []runeRange{{low: 0, high: 0x10FFFF}}
	case syntax.OpCapture:
		if len(re.Sub) == 1 {
			return firstRanges(re.Sub[0])
		}
	case syntax.OpConcat:
		var ranges []runeRange
		for _, sub := range re.Sub {
			ranges = unionRuneRanges(ranges, firstRanges(sub))
			if !canMatchEmpty(sub) {
				break
			}
		}
		return ranges
	case syntax.OpAlternate:
		var ranges []runeRange
		for _, sub := range re.Sub {
			ranges = unionRuneRanges(ranges, firstRanges(sub))
		}
		return ranges
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest:
		if len(re.Sub) == 1 {
			return firstRanges(re.Sub[0])
		}
	case syntax.OpRepeat:
		if re.Max != 0 && len(re.Sub) == 1 {
			return firstRanges(re.Sub[0])
		}
	}
	return nil
}

func unionRuneRanges(left, right []runeRange) []runeRange {
	result := make([]runeRange, 0, len(left)+len(right))
	result = append(result, left...)
	result = append(result, right...)
	return result
}

func runeRangesOverlap(left, right []runeRange) bool {
	for _, a := range left {
		for _, b := range right {
			if a.low <= b.high && b.low <= a.high {
				return true
			}
		}
	}
	return false
}

func hasNestedUnboundedQuantifier(re *syntax.Regexp) bool {
	if isQuantifier(re) && !isEscapedStarQuantifier(re) && isUnbounded(re) && len(re.Sub) == 1 {
		if containsUnboundedQuantifier(re.Sub[0]) {
			return true
		}
	}
	for _, sub := range re.Sub {
		if hasNestedUnboundedQuantifier(sub) {
			return true
		}
	}
	return false
}

func rewriteNestedTree(re *syntax.Regexp) *syntax.Regexp {
	cloned := *re
	cloned.Sub = make([]*syntax.Regexp, len(re.Sub))
	for i, sub := range re.Sub {
		cloned.Sub[i] = rewriteNestedTree(sub)
	}
	if isQuantifier(re) && !isEscapedStarQuantifier(re) && isUnbounded(re) && len(re.Sub) == 1 && containsUnboundedQuantifier(re.Sub[0]) {
		cloned.Op = syntax.OpRepeat
		cloned.Min = 1
		cloned.Max = rewriteUpperBound
	}
	return &cloned
}

const rewriteUpperBound = 256

type rewriteAtom struct {
	group             bool
	groupHasUnbounded bool
	escapedStar       bool
}

type rewriteFrame struct {
	hasUnbounded bool
}

type sourceReplacement struct {
	start int
	end   int
}

func rewriteNestedSource(pattern string) string {
	frames := make([]rewriteFrame, 0, 4)
	replacements := make([]sourceReplacement, 0, 2)
	lastAtom := rewriteAtom{}
	lastWasQuantifier := false

	for i := 0; i < len(pattern); {
		ch := pattern[i]
		if ch == '\\' {
			end, escapedStar := scanEscape(pattern, i)
			lastAtom = rewriteAtom{escapedStar: escapedStar}
			lastWasQuantifier = false
			i = end
			continue
		}

		switch ch {
		case '(':
			frames = append(frames, rewriteFrame{})
			bodyStart, flagsClosed, end := scanGroupPrefix(pattern, i)
			if flagsClosed {
				frames = frames[:len(frames)-1]
				lastAtom = rewriteAtom{group: true}
				lastWasQuantifier = false
				i = end
			} else {
				lastAtom = rewriteAtom{}
				lastWasQuantifier = false
				i = bodyStart
			}
		case ')':
			atom := rewriteAtom{group: true}
			if len(frames) > 0 {
				atom.groupHasUnbounded = frames[len(frames)-1].hasUnbounded
				frames = frames[:len(frames)-1]
			}
			lastAtom = atom
			lastWasQuantifier = false
			i++
		case '[':
			end := scanCharClass(pattern, i)
			lastAtom = rewriteAtom{}
			lastWasQuantifier = false
			i = end
		case '*', '+', '?':
			if lastWasQuantifier && ch == '?' {
				lastWasQuantifier = false
				i++
				continue
			}
			end := i + 1
			unbounded := ch == '*' || ch == '+'
			if unbounded && lastAtom.group && lastAtom.groupHasUnbounded {
				replacements = append(replacements, sourceReplacement{start: i, end: end})
			}
			if unbounded && !lastAtom.escapedStar {
				markEnclosingUnbounded(frames)
			}
			lastWasQuantifier = true
			i = end
		case '{':
			end, _, max, ok := scanBracedQuantifier(pattern, i)
			if !ok {
				lastAtom = rewriteAtom{}
				lastWasQuantifier = false
				i++
				continue
			}
			unbounded := max < 0
			if unbounded && lastAtom.group && lastAtom.groupHasUnbounded {
				replacements = append(replacements, sourceReplacement{start: i, end: end})
			}
			if unbounded && !lastAtom.escapedStar {
				markEnclosingUnbounded(frames)
			}
			lastWasQuantifier = true
			i = end
		case '|':
			lastAtom = rewriteAtom{}
			lastWasQuantifier = false
			i++
		default:
			lastAtom = rewriteAtom{}
			lastWasQuantifier = false
			i++
		}
	}

	if len(replacements) == 0 {
		return pattern
	}
	var builder strings.Builder
	last := 0
	for _, replacement := range replacements {
		if replacement.start < last {
			continue
		}
		builder.WriteString(pattern[last:replacement.start])
		builder.WriteString("{1,256}")
		last = replacement.end
	}
	builder.WriteString(pattern[last:])
	return builder.String()
}

func markEnclosingUnbounded(frames []rewriteFrame) {
	for i := range frames {
		frames[i].hasUnbounded = true
	}
}

func scanGroupPrefix(pattern string, open int) (bodyStart int, flagsClosed bool, end int) {
	if open+1 >= len(pattern) || pattern[open+1] != '?' {
		return open + 1, false, 0
	}
	for i := open + 2; i < len(pattern); i++ {
		switch pattern[i] {
		case ':':
			return i + 1, false, 0
		case '>':
			return i + 1, false, 0
		case ')':
			return i + 1, true, i + 1
		}
	}
	return open + 2, false, 0
}

func scanEscape(pattern string, start int) (int, bool) {
	if start+1 >= len(pattern) {
		return len(pattern), false
	}
	switch pattern[start+1] {
	case 'Q':
		closing := strings.Index(pattern[start+2:], `\E`)
		if closing < 0 {
			return len(pattern), false
		}
		content := pattern[start+2 : start+2+closing]
		return start + 2 + closing + 2, content == "*"
	case '*':
		return start + 2, true
	case 'x':
		if start+2 < len(pattern) && pattern[start+2] == '{' {
			if closing := strings.IndexByte(pattern[start+3:], '}'); closing >= 0 {
				return start + 3 + closing + 1, false
			}
		}
		if start+3 < len(pattern) {
			return start + 4, false
		}
		return len(pattern), false
	case 'p', 'P':
		if start+2 < len(pattern) && pattern[start+2] == '{' {
			if closing := strings.IndexByte(pattern[start+3:], '}'); closing >= 0 {
				return start + 3 + closing + 1, false
			}
		}
		if start+2 < len(pattern) {
			return start + 3, false
		}
		return len(pattern), false
	case '0', '1', '2', '3', '4', '5', '6', '7':
		end := start + 2
		for end < len(pattern) && end < start+4 && pattern[end] >= '0' && pattern[end] <= '7' {
			end++
		}
		return end, false
	default:
		return start + 2, false
	}
}

func scanCharClass(pattern string, start int) int {
	index := start + 1
	if index < len(pattern) && pattern[index] == '^' {
		index++
	}
	if index < len(pattern) && pattern[index] == ']' {
		index++
	}
	for index < len(pattern) {
		if pattern[index] == '\\' {
			index += 2
			continue
		}
		if pattern[index] == '[' && index+1 < len(pattern) && pattern[index+1] == ':' {
			if closing := strings.Index(pattern[index+2:], ":]"); closing >= 0 {
				index += 2 + closing + 2
				continue
			}
		}
		if pattern[index] == ']' {
			return index + 1
		}
		index++
	}
	return len(pattern)
}

func scanBracedQuantifier(pattern string, start int) (end int, min int, max int, ok bool) {
	index := start + 1
	min, index, ok = scanDecimal(pattern, index)
	if !ok {
		return start + 1, 0, 0, false
	}
	max = min
	if index < len(pattern) && pattern[index] == ',' {
		index++
		if index < len(pattern) && pattern[index] == '}' {
			max = -1
		} else {
			max, index, ok = scanDecimal(pattern, index)
			if !ok {
				return start + 1, 0, 0, false
			}
		}
	}
	if index >= len(pattern) || pattern[index] != '}' {
		return start + 1, 0, 0, false
	}
	return index + 1, min, max, true
}

func scanDecimal(pattern string, start int) (int, int, bool) {
	if start >= len(pattern) || pattern[start] < '0' || pattern[start] > '9' {
		return 0, start, false
	}
	value := 0
	index := start
	for index < len(pattern) && pattern[index] >= '0' && pattern[index] <= '9' {
		digit := int(pattern[index] - '0')
		if value > (infiniteExpansion-digit)/10 {
			value = infiniteExpansion
		} else {
			value = value*10 + digit
		}
		index++
	}
	return value, index, true
}
