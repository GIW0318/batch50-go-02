package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

var (
	ErrBlankTable        = errors.New("table name is required")
	ErrBlankColumn       = errors.New("column name is required")
	ErrInvalidRule       = errors.New("invalid normalization rule")
	ErrRuleConflict      = errors.New("column rule conflicts with the registered rule")
	ErrUnknownTable      = errors.New("table is not registered")
	ErrMissingColumn     = errors.New("key column is missing from the row")
	ErrNoJoinKey         = errors.New("table has no join key")
	ErrJoinKeyMismatch   = errors.New("join key columns differ between tables")
	ErrInvalidLimit      = errors.New("limit must be positive")
	ErrInvalidNullPolicy = errors.New("unknown null policy")
	ErrFanoutLimit       = errors.New("key fanout limit exceeded")
	ErrRowLimit          = errors.New("result row limit exceeded")
	ErrNotNumeric        = errors.New("value is not a decimal number")
	ErrPrecisionExceeded = errors.New("value needs more decimal places than allowed")
	ErrNullKey           = errors.New("key value is null")
	ErrBadSnapshot       = errors.New("invalid resolver snapshot")
	ErrTableLimit        = errors.New("registered table limit exceeded")
)

const (
	RuleText   = "text"
	RuleNumber = "number"
)

// Rule describes how one key column is normalized.
type Rule struct {
	Kind     string `json:"kind"`
	Fold     bool   `json:"fold"`
	Decimals int    `json:"decimals"`
}

// Row is one record of a table. A missing key column is treated as null.
type Row map[string]string

// Key is the normalized join key of one row.
type Key struct {
	Columns []string `json:"columns"`
	Fields  []string `json:"fields"`
}

func (k Key) String() string {
	if len(k.Columns) == 0 {
		return strings.Join(k.Fields, "\x1f")
	}
	parts := make([]string, 0, len(k.Columns))
	for i, column := range k.Columns {
		if i < len(k.Fields) {
			parts = append(parts, column+"="+k.Fields[i])
		} else {
			parts = append(parts, column+"=")
		}
	}
	return strings.Join(parts, "\x1f")
}

// Table is a named set of rows handed to Join.
type Table struct {
	Name string `json:"name"`
	Rows []Row  `json:"rows"`
}

// JoinedRow is one row of the join result.
type JoinedRow struct {
	Key     Key               `json:"key"`
	Columns map[string]string `json:"columns"`
}

// Result is the outcome of one Join call.
type Result struct {
	LeftRows  int         `json:"left_rows"`
	RightRows int         `json:"right_rows"`
	Expanded  int         `json:"expanded"`
	Rows      []JoinedRow `json:"rows"`
}

// Plan describes how two tables would be joined.
type Plan struct {
	Left      string   `json:"left"`
	Right     string   `json:"right"`
	Columns   []string `json:"columns"`
	Estimated int      `json:"estimated"`
	Reason    string   `json:"reason"`
}

// Stats is a counters view of the resolver.
type Stats struct {
	Tables int `json:"tables"`
	Rules  int `json:"rules"`
	Joins  int `json:"joins"`
	Rows   int `json:"rows"`
}

type NullPolicy int

const (
	NullPolicyExclude NullPolicy = iota
	NullPolicyMatch
)

// Limits caps fanout, result size and the number of registered tables.
type Limits struct {
	MaxFanout int
	MaxRows   int
	MaxTables int
}

// JoinKeyResolver normalizes join keys for two tables and expands matches
// within hard cardinality limits.
type JoinKeyResolver struct {
	mu     sync.Mutex
	limits Limits
	policy NullPolicy
	rules  map[string]map[string]Rule
	order  map[string][]string
	loaded map[string]Table
	last   *lastJoin
	stats  Stats
}

type lastJoin struct {
	left      Table
	right     Table
	columns   []string
	estimated int
	groups    int
}

func NewJoinKeyResolver(limits Limits) *JoinKeyResolver {
	return &JoinKeyResolver{
		limits: limits,
		rules:  make(map[string]map[string]Rule),
		order:  make(map[string][]string),
		loaded: make(map[string]Table),
	}
}

func (r *JoinKeyResolver) DefineKey(table, column string, rule Rule) error {
	if strings.TrimSpace(table) == "" {
		return ErrBlankTable
	}
	if strings.TrimSpace(column) == "" {
		return ErrBlankColumn
	}
	if !validRule(rule) {
		return ErrInvalidRule
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	tableRules, ok := r.rules[table]
	if !ok {
		if r.limits.MaxTables > 0 && len(r.rules) >= r.limits.MaxTables {
			return ErrTableLimit
		}
		tableRules = make(map[string]Rule)
		r.rules[table] = tableRules
		r.order[table] = make([]string, 0, 1)
	}
	if existing, ok := tableRules[column]; ok {
		if existing != rule {
			return ErrRuleConflict
		}
		return nil
	}
	tableRules[column] = rule
	r.order[table] = append(r.order[table], column)
	return nil
}

func (r *JoinKeyResolver) Keys(table string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.rules[table]; !ok {
		return nil, ErrUnknownTable
	}
	keys := r.order[table]
	result := make([]string, len(keys))
	copy(result, keys)
	return result, nil
}

func (r *JoinKeyResolver) Normalize(table string, row Row) (Key, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tableRules, ok := r.rules[table]
	if !ok {
		return Key{}, ErrUnknownTable
	}
	columns := r.order[table]
	key := Key{Columns: make([]string, 0, len(columns)), Fields: make([]string, 0, len(columns))}
	for _, column := range columns {
		raw, present := row[column]
		if !present {
			return Key{}, ErrNullKey
		}
		field, err := normalizeField(tableRules[column], raw)
		if err != nil {
			return Key{}, err
		}
		key.Columns = append(key.Columns, column)
		key.Fields = append(key.Fields, field)
	}
	return key, nil
}

func (r *JoinKeyResolver) Plan(left, right string) (Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.planLocked(left, right)
}

func (r *JoinKeyResolver) Join(left, right Table, limit int) (Result, error) {
	if limit <= 0 {
		return Result{}, ErrInvalidLimit
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	return r.joinLocked(left, right, limit)
}

func (r *JoinKeyResolver) Cardinality(left, right string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	plan, err := r.planLocked(left, right)
	if err != nil {
		return 0, err
	}
	return plan.Estimated, nil
}

func (r *JoinKeyResolver) SetNullPolicy(p NullPolicy) error {
	if p != NullPolicyExclude && p != NullPolicyMatch {
		return ErrInvalidNullPolicy
	}
	r.mu.Lock()
	r.policy = p
	r.mu.Unlock()
	return nil
}

func (r *JoinKeyResolver) Explain(left, right string) (Plan, error) {
	return r.Plan(left, right)
}

func (r *JoinKeyResolver) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := r.stats
	stats.Tables = len(r.rules)
	stats.Rules = 0
	for _, tableRules := range r.rules {
		stats.Rules += len(tableRules)
	}
	return stats
}

func (r *JoinKeyResolver) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	names := make([]string, 0, len(r.rules))
	for name := range r.rules {
		names = append(names, name)
	}
	sort.Strings(names)

	tables := make([]snapshotTable, 0, len(names))
	for _, name := range names {
		tableRules := r.rules[name]
		keyNames := append([]string(nil), r.order[name]...)
		keys := make([]snapshotKey, 0, len(keyNames))
		for _, column := range keyNames {
			keys = append(keys, snapshotKey{Column: column, Rule: tableRules[column]})
		}
		tables = append(tables, snapshotTable{Name: name, Keys: keys})
	}
	return json.Marshal(snapshotPayload{
		Version:    snapshotVersion,
		Limits:     r.limits,
		NullPolicy: r.policy,
		Tables:     tables,
	})
}

func (r *JoinKeyResolver) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if payload.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrBadSnapshot, payload.Version)
	}
	if payload.NullPolicy != NullPolicyExclude && payload.NullPolicy != NullPolicyMatch {
		return fmt.Errorf("%w: invalid null policy", ErrBadSnapshot)
	}
	if payload.Limits.MaxFanout < 0 || payload.Limits.MaxRows < 0 || payload.Limits.MaxTables < 0 {
		return fmt.Errorf("%w: negative limit", ErrBadSnapshot)
	}
	if payload.Limits.MaxTables > 0 && len(payload.Tables) > payload.Limits.MaxTables {
		return fmt.Errorf("%w: table limit exceeded", ErrBadSnapshot)
	}

	rules := make(map[string]map[string]Rule, len(payload.Tables))
	order := make(map[string][]string, len(payload.Tables))
	for _, table := range payload.Tables {
		if strings.TrimSpace(table.Name) == "" {
			return fmt.Errorf("%w: blank table name", ErrBadSnapshot)
		}
		if _, exists := rules[table.Name]; exists {
			return fmt.Errorf("%w: duplicate table %q", ErrBadSnapshot, table.Name)
		}
		if len(table.Keys) == 0 {
			return fmt.Errorf("%w: table %q has no keys", ErrBadSnapshot, table.Name)
		}
		tableRules := make(map[string]Rule, len(table.Keys))
		columns := make([]string, 0, len(table.Keys))
		for _, key := range table.Keys {
			if strings.TrimSpace(key.Column) == "" {
				return fmt.Errorf("%w: blank key column", ErrBadSnapshot)
			}
			if _, exists := tableRules[key.Column]; exists {
				return fmt.Errorf("%w: duplicate key column %q", ErrBadSnapshot, key.Column)
			}
			if !validRule(key.Rule) {
				return fmt.Errorf("%w: invalid rule for %s.%s", ErrBadSnapshot, table.Name, key.Column)
			}
			tableRules[key.Column] = key.Rule
			columns = append(columns, key.Column)
		}
		rules[table.Name] = tableRules
		order[table.Name] = columns
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.limits = payload.Limits
	r.policy = payload.NullPolicy
	r.rules = rules
	r.order = order
	r.loaded = make(map[string]Table)
	r.last = nil
	r.stats = Stats{}
	return nil
}

const snapshotVersion = 1

type snapshotPayload struct {
	Version    int             `json:"version"`
	Limits     Limits          `json:"limits"`
	NullPolicy NullPolicy      `json:"null_policy"`
	Tables     []snapshotTable `json:"tables"`
}

type snapshotTable struct {
	Name string        `json:"name"`
	Keys []snapshotKey `json:"keys"`
}

type snapshotKey struct {
	Column string `json:"column"`
	Rule   Rule   `json:"rule"`
}

func validRule(rule Rule) bool {
	switch rule.Kind {
	case RuleText:
		return true
	case RuleNumber:
		return rule.Decimals >= 0 && rule.Decimals <= 9
	default:
		return false
	}
}

func normalizeField(rule Rule, raw string) (string, error) {
	switch rule.Kind {
	case RuleText:
		value := strings.TrimSpace(raw)
		if rule.Fold {
			value = foldText(value)
		}
		return value, nil
	case RuleNumber:
		return canonicalDecimal(raw, rule.Decimals)
	default:
		return "", ErrInvalidRule
	}
}

func foldText(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch {
		case r >= 0xff01 && r <= 0xff5e:
			r -= 0xfee0
		case r == 0x3000:
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func canonicalDecimal(raw string, decimals int) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", ErrNotNumeric
	}

	negative := false
	switch value[0] {
	case '+':
		value = value[1:]
	case '-':
		negative = true
		value = value[1:]
	}
	if value == "" {
		return "", ErrNotNumeric
	}

	dot := -1
	for i := 0; i < len(value); i++ {
		switch {
		case value[i] == '.':
			if dot >= 0 {
				return "", ErrNotNumeric
			}
			dot = i
		case value[i] < '0' || value[i] > '9':
			return "", ErrNotNumeric
		}
	}

	integer := value
	fraction := ""
	if dot >= 0 {
		integer = value[:dot]
		fraction = value[dot+1:]
	}
	if integer == "" && fraction == "" {
		return "", ErrNotNumeric
	}

	integer = strings.TrimLeft(integer, "0")
	if integer == "" {
		integer = "0"
	}
	fraction = strings.TrimRight(fraction, "0")
	if len(fraction) > decimals {
		return "", ErrPrecisionExceeded
	}

	if integer == "0" && fraction == "" {
		negative = false
	}
	if fraction == "" {
		if negative {
			return "-" + integer, nil
		}
		return integer, nil
	}
	if negative {
		return "-" + integer + "." + fraction, nil
	}
	return integer + "." + fraction, nil
}

type joinFieldState struct {
	null  bool
	value string
}

type normalizedJoinRow struct {
	valid   bool
	token   string
	display string
	key     Key
}

func (r *JoinKeyResolver) normalizeJoinRowLocked(tableRules map[string]Rule, columns []string, row Row, canonical []string) (normalizedJoinRow, error) {
	if r.policy == NullPolicyExclude {
		for _, column := range columns {
			raw, present := row[column]
			if !present || strings.TrimSpace(raw) == "" {
				return normalizedJoinRow{}, nil
			}
		}
	}

	states := make(map[string]joinFieldState, len(columns))
	for _, column := range columns {
		raw, present := row[column]
		if !present {
			if r.policy == NullPolicyExclude {
				return normalizedJoinRow{}, nil
			}
			states[column] = joinFieldState{null: true}
			continue
		}
		if strings.TrimSpace(raw) == "" {
			if r.policy == NullPolicyExclude {
				return normalizedJoinRow{}, nil
			}
			states[column] = joinFieldState{value: ""}
			continue
		}
		field, err := normalizeField(tableRules[column], raw)
		if err != nil {
			return normalizedJoinRow{}, err
		}
		if r.policy == NullPolicyExclude && field == "" {
			return normalizedJoinRow{}, nil
		}
		states[column] = joinFieldState{value: field}
	}

	key := Key{Columns: append([]string(nil), canonical...), Fields: make([]string, 0, len(canonical))}
	for _, column := range canonical {
		state := states[column]
		if state.null {
			key.Fields = append(key.Fields, "")
		} else {
			key.Fields = append(key.Fields, state.value)
		}
	}

	var token strings.Builder
	var display strings.Builder
	for i, column := range canonical {
		state := states[column]
		if i > 0 {
			display.WriteByte(',')
		}
		token.WriteString(strconv.Itoa(len(column)))
		token.WriteByte(':')
		token.WriteString(column)
		token.WriteByte('=')
		display.WriteString(column)
		display.WriteByte('=')
		if state.null {
			token.WriteByte('N')
			display.WriteString("<null>")
			continue
		}
		token.WriteByte('V')
		token.WriteString(strconv.Itoa(len(state.value)))
		token.WriteByte(':')
		token.WriteString(state.value)
		if state.value == "" {
			display.WriteString("<empty>")
		} else {
			display.WriteString(strconv.Quote(state.value))
		}
	}
	return normalizedJoinRow{valid: true, token: token.String(), display: display.String(), key: key}, nil
}

type joinGroup struct {
	left      int
	right     int
	rightRows []int
	display   string
}

func (r *JoinKeyResolver) joinLocked(left, right Table, limit int) (Result, error) {
	if strings.TrimSpace(left.Name) == "" || strings.TrimSpace(right.Name) == "" {
		return Result{}, ErrBlankTable
	}
	leftRules, ok := r.rules[left.Name]
	if !ok {
		return Result{}, ErrUnknownTable
	}
	rightRules, ok := r.rules[right.Name]
	if !ok {
		return Result{}, ErrUnknownTable
	}
	leftKeys := r.order[left.Name]
	rightKeys := r.order[right.Name]
	if len(leftKeys) == 0 || len(rightKeys) == 0 {
		return Result{}, ErrNoJoinKey
	}
	if !sameColumnSet(leftKeys, rightKeys) {
		return Result{}, ErrJoinKeyMismatch
	}

	canonical := append([]string(nil), leftKeys...)
	sort.Strings(canonical)

	leftNormalized := make([]normalizedJoinRow, len(left.Rows))
	for i, row := range left.Rows {
		normalized, err := r.normalizeJoinRowLocked(leftRules, leftKeys, row, canonical)
		if err != nil {
			return Result{}, err
		}
		leftNormalized[i] = normalized
	}
	rightNormalized := make([]normalizedJoinRow, len(right.Rows))
	for i, row := range right.Rows {
		normalized, err := r.normalizeJoinRowLocked(rightRules, rightKeys, row, canonical)
		if err != nil {
			return Result{}, err
		}
		rightNormalized[i] = normalized
	}

	groups := make(map[string]*joinGroup)
	for _, normalized := range leftNormalized {
		if !normalized.valid {
			continue
		}
		group := groups[normalized.token]
		if group == nil {
			group = &joinGroup{display: normalized.display}
			groups[normalized.token] = group
		}
		group.left++
	}
	for i, normalized := range rightNormalized {
		if !normalized.valid {
			continue
		}
		group := groups[normalized.token]
		if group == nil {
			group = &joinGroup{display: normalized.display}
			groups[normalized.token] = group
		}
		group.right++
		group.rightRows = append(group.rightRows, i)
	}

	tokens := make([]string, 0, len(groups))
	for token := range groups {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)

	maxInt := int(^uint(0) >> 1)
	total := 0
	matchedGroups := 0
	worstDisplay := ""
	worstFanout := 0
	for _, token := range tokens {
		group := groups[token]
		if group.left == 0 || group.right == 0 {
			continue
		}
		matchedGroups++
		fanout := saturatedProduct(group.left, group.right, maxInt)
		if fanout > worstFanout {
			worstFanout = fanout
			worstDisplay = group.display
		}
		if total > maxInt-fanout {
			total = maxInt
		} else {
			total += fanout
		}
	}

	if r.limits.MaxFanout > 0 && worstFanout > r.limits.MaxFanout {
		return Result{}, fmt.Errorf("%w: key %s expands to %d rows", ErrFanoutLimit, worstDisplay, worstFanout)
	}
	rowCap := limit
	if r.limits.MaxRows > 0 && r.limits.MaxRows < rowCap {
		rowCap = r.limits.MaxRows
	}
	if total > rowCap {
		return Result{}, fmt.Errorf("%w: key %s is the largest contributor; total %d exceeds %d", ErrRowLimit, worstDisplay, total, rowCap)
	}

	leftColumns, rightColumns := tableColumns(left), tableColumns(right)
	leftNames, rightNames := outputColumnNames(left, right, leftColumns, rightColumns)
	rows := make([]JoinedRow, 0, total)
	for i, normalized := range leftNormalized {
		if !normalized.valid {
			continue
		}
		group := groups[normalized.token]
		if group == nil || group.right == 0 {
			continue
		}
		for _, rightIndex := range group.rightRows {
			columns := make(map[string]string, len(left.Rows[i])+len(right.Rows[rightIndex]))
			for column, value := range left.Rows[i] {
				columns[leftNames[column]] = value
			}
			for column, value := range right.Rows[rightIndex] {
				columns[rightNames[column]] = value
			}
			rows = append(rows, JoinedRow{Key: copyKey(normalized.key), Columns: columns})
		}
	}

	result := Result{LeftRows: len(left.Rows), RightRows: len(right.Rows), Expanded: total, Rows: rows}
	r.stats.Joins++
	r.stats.Rows += total
	r.loaded[left.Name] = cloneTable(left)
	r.loaded[right.Name] = cloneTable(right)
	r.last = &lastJoin{
		left:      cloneTable(left),
		right:     cloneTable(right),
		columns:   append([]string(nil), canonical...),
		estimated: total,
		groups:    matchedGroups,
	}
	return result, nil
}

func (r *JoinKeyResolver) planLocked(left, right string) (Plan, error) {
	if r.last == nil {
		return Plan{}, ErrUnknownTable
	}

	var requestedLeft, requestedRight string
	switch {
	case left == r.last.left.Name && right == r.last.right.Name:
		requestedLeft, requestedRight = left, right
	case left == r.last.right.Name && right == r.last.left.Name:
		requestedLeft, requestedRight = left, right
	default:
		return Plan{}, ErrUnknownTable
	}

	reason := fmt.Sprintf("%d matched normalized key group(s) expand to %d row(s)", r.last.groups, r.last.estimated)
	if r.last.groups == 0 {
		reason = "no normalized key group has rows on both sides"
	}
	return Plan{
		Left:      requestedLeft,
		Right:     requestedRight,
		Columns:   append([]string(nil), r.last.columns...),
		Estimated: r.last.estimated,
		Reason:    reason,
	}, nil
}

func sameColumnSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	leftSet := make(map[string]struct{}, len(left))
	for _, column := range left {
		leftSet[column] = struct{}{}
	}
	for _, column := range right {
		if _, ok := leftSet[column]; !ok {
			return false
		}
	}
	return true
}

func saturatedProduct(left, right, maximum int) int {
	if left == 0 || right == 0 {
		return 0
	}
	if left > maximum/right {
		return maximum
	}
	return left * right
}

func tableColumns(table Table) []string {
	set := make(map[string]struct{})
	for _, row := range table.Rows {
		for column := range row {
			set[column] = struct{}{}
		}
	}
	columns := make([]string, 0, len(set))
	for column := range set {
		columns = append(columns, column)
	}
	sort.Strings(columns)
	return columns
}

func outputColumnNames(left, right Table, leftColumns, rightColumns []string) (map[string]string, map[string]string) {
	rightSet := make(map[string]struct{}, len(rightColumns))
	for _, column := range rightColumns {
		rightSet[column] = struct{}{}
	}

	type assignment struct {
		side      string
		column    string
		preferred string
	}
	assignments := make([]assignment, 0, len(leftColumns)+len(rightColumns))
	for _, column := range leftColumns {
		preferred := column
		if _, duplicate := rightSet[column]; duplicate {
			preferred = left.Name + "." + column
		}
		assignments = append(assignments, assignment{side: "left", column: column, preferred: preferred})
	}
	for _, column := range rightColumns {
		preferred := right.Name + "." + column
		assignments = append(assignments, assignment{side: "right", column: column, preferred: preferred})
	}

	preferredCounts := make(map[string]int, len(assignments))
	for _, item := range assignments {
		preferredCounts[item.preferred]++
	}
	reserved := make(map[string]struct{})
	for name, count := range preferredCounts {
		if count == 1 {
			reserved[name] = struct{}{}
		}
	}
	used := make(map[string]struct{}, len(assignments))
	for name := range reserved {
		used[name] = struct{}{}
	}

	leftNames := make(map[string]string, len(leftColumns))
	rightNames := make(map[string]string, len(rightColumns))
	for _, item := range assignments {
		name := item.preferred
		if preferredCounts[name] > 1 {
			name = item.side + "." + item.preferred
			for suffix := 2; reserved[name] == struct{}{} || used[name] == struct{}{}; suffix++ {
				name = fmt.Sprintf("%s.%d.%s", item.side, suffix, item.preferred)
			}
		}
		used[name] = struct{}{}
		if item.side == "left" {
			leftNames[item.column] = name
		} else {
			rightNames[item.column] = name
		}
	}
	return leftNames, rightNames
}

func copyKey(key Key) Key {
	return Key{
		Columns: append([]string(nil), key.Columns...),
		Fields:  append([]string(nil), key.Fields...),
	}
}

func cloneTable(table Table) Table {
	clone := Table{Name: table.Name, Rows: make([]Row, len(table.Rows))}
	for i, row := range table.Rows {
		clone.Rows[i] = make(Row, len(row))
		for column, value := range row {
			clone.Rows[i][column] = value
		}
	}
	return clone
}
