package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

const (
	SpecialStripedRow = "striped_row"
	SpecialStripedCol = "striped_col"
	SpecialBurst      = "burst"
)

var (
	ErrInvalidBoard = errors.New("invalid board")
	ErrOutOfBounds  = errors.New("cell out of bounds")
	ErrNotAdjacent  = errors.New("cells are not orthogonally adjacent")
	ErrNoMatch      = errors.New("swap produces no match")
	ErrMoveBudget   = errors.New("move budget exhausted")
	ErrNoUndo       = errors.New("no swap to undo")
	ErrBadSnapshot  = errors.New("invalid board snapshot")
)

const (
	maxBoardDimension  = 1024
	maxBoardCells      = 1 << 20
	maxMoveBudget      = 1_000_000
	maxCascadeWaves    = 10_000
	maxRefillQueueSize = 1_000_000

	snapshotMagic   = "match3-cascade-resolver"
	snapshotVersion = 1
)

type Coord struct {
	Row int
	Col int
}

type BoardConfig struct {
	Width      int
	Height     int
	Colors     int
	MoveBudget int
	MaxCascade int
	Seed       uint64
}

type MatchGroup struct {
	Cells      []Coord
	Horizontal bool
	Vertical   bool
}

type SpecialTile struct {
	At   Coord
	Kind string
}

type StepResult struct {
	Cleared  int
	Score    int
	Cascades int
	Specials []SpecialTile
}

type swapMark struct {
	A Coord `json:"a"`
	B Coord `json:"b"`
}

type undoState struct {
	Board     [][]int `json:"board"`
	Score     int     `json:"score"`
	MovesLeft int     `json:"moves_left"`
}

type snapshotData struct {
	Config       BoardConfig  `json:"config"`
	Board        [][]int      `json:"board"`
	Score        int          `json:"score"`
	MovesLeft    int          `json:"moves_left"`
	Pending      []MatchGroup `json:"pending"`
	PendingWave  int          `json:"pending_wave"`
	WaveCursor   int          `json:"wave_cursor"`
	RefillQueue  []int        `json:"refill_queue"`
	RefillCursor int          `json:"refill_cursor"`
	RefillState  uint64       `json:"refill_state"`
	LastSwap     *swapMark    `json:"last_swap,omitempty"`
	Undo         *undoState   `json:"undo,omitempty"`
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Data     json.RawMessage `json:"data"`
}

type Match3CascadeResolver struct {
	mu sync.Mutex

	cfg        BoardConfig
	board      [][]int
	score      int
	movesLeft  int
	refill     []int
	refillPos  int
	refillSeed uint64

	pending     []MatchGroup
	pendingWave int
	waveCursor  int
	lastSwap    *swapMark
	undo        *undoState
}

func NewMatch3CascadeResolver(cfg BoardConfig, tiles []int) (*Match3CascadeResolver, error) {
	if validateConfig(cfg) != nil {
		return nil, ErrInvalidBoard
	}
	if len(tiles) != cfg.Width*cfg.Height {
		return nil, ErrInvalidBoard
	}
	for _, value := range tiles {
		if value < 1 || value > cfg.Colors {
			return nil, ErrInvalidBoard
		}
	}

	board := make([][]int, cfg.Height)
	for row := 0; row < cfg.Height; row++ {
		board[row] = append([]int(nil), tiles[row*cfg.Width:(row+1)*cfg.Width]...)
	}
	if len(findMatchesOn(board)) != 0 {
		return nil, ErrInvalidBoard
	}

	return &Match3CascadeResolver{
		cfg:         cfg,
		board:       board,
		movesLeft:   cfg.MoveBudget,
		refillSeed:  cfg.Seed,
		waveCursor:  1,
		refill:      nil,
		refillPos:   0,
		pending:     nil,
		pendingWave: 0,
	}, nil
}

func validateConfig(cfg BoardConfig) error {
	if cfg.Width < 3 || cfg.Height < 3 || cfg.Colors < 3 {
		return ErrInvalidBoard
	}
	if cfg.Width > maxBoardDimension || cfg.Height > maxBoardDimension {
		return ErrInvalidBoard
	}
	if cfg.Width > maxBoardCells/cfg.Height {
		return ErrInvalidBoard
	}
	if cfg.MoveBudget < 0 || cfg.MoveBudget > maxMoveBudget {
		return ErrInvalidBoard
	}
	if cfg.MaxCascade < 0 || cfg.MaxCascade > maxCascadeWaves {
		return ErrInvalidBoard
	}
	return nil
}

func (m *Match3CascadeResolver) Board() [][]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneBoard(m.board)
}

func (m *Match3CascadeResolver) Cell(c Coord) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.inBounds(c) {
		return 0, ErrOutOfBounds
	}
	return m.board[c.Row][c.Col], nil
}

func (m *Match3CascadeResolver) TrySwap(a, b Coord) (StepResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.inBounds(a) || !m.inBounds(b) {
		return StepResult{}, ErrOutOfBounds
	}
	deltaRow := a.Row - b.Row
	deltaCol := a.Col - b.Col
	if deltaRow < 0 {
		deltaRow = -deltaRow
	}
	if deltaCol < 0 {
		deltaCol = -deltaCol
	}
	if deltaRow+deltaCol != 1 {
		return StepResult{}, ErrNotAdjacent
	}
	if m.movesLeft <= 0 {
		return StepResult{}, ErrMoveBudget
	}

	before := &undoState{
		Board:     cloneBoard(m.board),
		Score:     m.score,
		MovesLeft: m.movesLeft,
	}
	m.swapCells(a, b)
	if len(findMatchesOn(m.board)) == 0 {
		m.swapCells(a, b)
		return StepResult{}, ErrNoMatch
	}

	m.movesLeft--
	m.undo = before
	m.pending = nil
	m.pendingWave = 0
	m.waveCursor = 1
	m.lastSwap = &swapMark{A: a, B: b}
	return StepResult{}, nil
}

func (m *Match3CascadeResolver) FindMatches() []MatchGroup {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneGroups(findMatchesOn(m.board))
}

func (m *Match3CascadeResolver) ClearMatches() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	groups := findMatchesOn(m.board)
	if len(groups) == 0 {
		return 0, nil
	}
	wave := m.waveCursor
	if wave < 1 {
		wave = 1
	}
	cleared, _ := m.clearGroupsLocked(groups, wave)
	m.waveCursor = wave + 1
	m.pending = nil
	m.pendingWave = 0
	return cleared, nil
}

func (m *Match3CascadeResolver) Gravity() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gravityLocked()
}

func (m *Match3CascadeResolver) Refill() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refillLocked(), nil
}

func (m *Match3CascadeResolver) Resolve() (StepResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	remaining := findMatchesOn(m.board)
	if len(remaining) == 0 {
		m.pending = nil
		m.pendingWave = 0
		return StepResult{}, nil
	}

	wave := m.waveCursor
	if m.pending != nil && m.pendingWave > 0 {
		wave = m.pendingWave
	}
	if wave < 1 {
		wave = 1
	}

	if m.cfg.MaxCascade == 0 {
		m.pending = cloneGroups(remaining)
		m.pendingWave = wave
		m.waveCursor = wave
		return StepResult{}, nil
	}

	result := StepResult{}
	for result.Cascades < m.cfg.MaxCascade {
		groups := findMatchesOn(m.board)
		if len(groups) == 0 {
			m.pending = nil
			m.pendingWave = 0
			break
		}

		result.Specials = append(result.Specials, m.specialsFor(groups)...)
		cleared, gained := m.clearGroupsLocked(groups, wave)
		m.gravityLocked()
		m.refillLocked()

		result.Cleared += cleared
		result.Score += gained
		result.Cascades++
		wave++

		remaining = findMatchesOn(m.board)
		if len(remaining) == 0 {
			m.pending = nil
			m.pendingWave = 0
			break
		}
		if result.Cascades >= m.cfg.MaxCascade {
			m.pending = cloneGroups(remaining)
			m.pendingWave = wave
			break
		}
	}
	m.waveCursor = wave
	return result, nil
}

func (m *Match3CascadeResolver) SetRefillQueue(vals []int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(vals) > maxRefillQueueSize {
		return ErrInvalidBoard
	}
	for _, value := range vals {
		if value < 1 || value > m.cfg.Colors {
			return ErrInvalidBoard
		}
	}
	m.refill = append([]int(nil), vals...)
	m.refillPos = 0
	m.refillSeed = m.cfg.Seed
	return nil
}

func (m *Match3CascadeResolver) QueueRemaining() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.refillPos >= len(m.refill) {
		return 0
	}
	return len(m.refill) - m.refillPos
}

func (m *Match3CascadeResolver) Undo() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.undo == nil {
		return ErrNoUndo
	}
	m.board = cloneBoard(m.undo.Board)
	m.score = m.undo.Score
	m.movesLeft = m.undo.MovesLeft
	m.undo = nil
	m.pending = nil
	m.pendingWave = 0
	m.lastSwap = nil
	return nil
}

func (m *Match3CascadeResolver) MovesLeft() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.movesLeft
}

func (m *Match3CascadeResolver) Score() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.score
}

func (m *Match3CascadeResolver) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	state := snapshotData{
		Config:       m.cfg,
		Board:        cloneBoard(m.board),
		Score:        m.score,
		MovesLeft:    m.movesLeft,
		Pending:      cloneGroups(m.pending),
		PendingWave:  m.pendingWave,
		WaveCursor:   m.waveCursor,
		RefillQueue:  append([]int(nil), m.refill...),
		RefillCursor: m.refillPos,
		RefillState:  m.refillSeed,
	}
	if m.lastSwap != nil {
		copySwap := *m.lastSwap
		state.LastSwap = &copySwap
	}
	if m.undo != nil {
		state.Undo = &undoState{
			Board:     cloneBoard(m.undo.Board),
			Score:     m.undo.Score,
			MovesLeft: m.undo.MovesLeft,
		}
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		Data:     payload,
	}
	return json.Marshal(envelope)
}

func (m *Match3CascadeResolver) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion || len(envelope.Data) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Data)
	if envelope.Checksum != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}

	var state snapshotData
	if err := json.Unmarshal(envelope.Data, &state); err != nil {
		return ErrBadSnapshot
	}
	if validateConfig(state.Config) != nil {
		return ErrBadSnapshot
	}
	if len(state.Board) != state.Config.Height {
		return ErrBadSnapshot
	}
	for _, row := range state.Board {
		if len(row) != state.Config.Width {
			return ErrBadSnapshot
		}
		for _, value := range row {
			if value < 0 || value > state.Config.Colors {
				return ErrBadSnapshot
			}
		}
	}
	if state.Score < 0 || state.MovesLeft < 0 || state.MovesLeft > state.Config.MoveBudget {
		return ErrBadSnapshot
	}
	if !validGroups(state.Pending, state.Config.Width, state.Config.Height) {
		return ErrBadSnapshot
	}
	if len(state.RefillQueue) > maxRefillQueueSize || state.RefillCursor < 0 || state.RefillCursor > len(state.RefillQueue) {
		return ErrBadSnapshot
	}
	for _, value := range state.RefillQueue {
		if value < 1 || value > state.Config.Colors {
			return ErrBadSnapshot
		}
	}
	if state.PendingWave < 0 || state.WaveCursor < 0 {
		return ErrBadSnapshot
	}
	if state.LastSwap != nil && (!validCoord(state.LastSwap.A, state.Config.Width, state.Config.Height) || !validCoord(state.LastSwap.B, state.Config.Width, state.Config.Height)) {
		return ErrBadSnapshot
	}
	if state.Undo != nil {
		if len(state.Undo.Board) != state.Config.Height || state.Undo.Score < 0 || state.Undo.MovesLeft < 0 || state.Undo.MovesLeft > state.Config.MoveBudget {
			return ErrBadSnapshot
		}
		for _, row := range state.Undo.Board {
			if len(row) != state.Config.Width {
				return ErrBadSnapshot
			}
			for _, value := range row {
				if value < 0 || value > state.Config.Colors {
					return ErrBadSnapshot
				}
			}
		}
	}

	m.cfg = state.Config
	m.board = cloneBoard(state.Board)
	m.score = state.Score
	m.movesLeft = state.MovesLeft
	m.pending = cloneGroups(state.Pending)
	m.pendingWave = state.PendingWave
	m.waveCursor = state.WaveCursor
	m.refill = append([]int(nil), state.RefillQueue...)
	m.refillPos = state.RefillCursor
	m.refillSeed = state.RefillState
	if state.LastSwap != nil {
		copySwap := *state.LastSwap
		m.lastSwap = &copySwap
	} else {
		m.lastSwap = nil
	}
	if state.Undo != nil {
		m.undo = &undoState{
			Board:     cloneBoard(state.Undo.Board),
			Score:     state.Undo.Score,
			MovesLeft: state.Undo.MovesLeft,
		}
	} else {
		m.undo = nil
	}
	return nil
}

func (m *Match3CascadeResolver) inBounds(c Coord) bool {
	return c.Row >= 0 && c.Row < m.cfg.Height && c.Col >= 0 && c.Col < m.cfg.Width
}

func (m *Match3CascadeResolver) swapCells(a, b Coord) {
	m.board[a.Row][a.Col], m.board[b.Row][b.Col] = m.board[b.Row][b.Col], m.board[a.Row][a.Col]
}

func (m *Match3CascadeResolver) clearGroupsLocked(groups []MatchGroup, wave int) (int, int) {
	seen := make(map[Coord]struct{})
	cleared := 0
	for _, group := range groups {
		for _, c := range group.Cells {
			if _, exists := seen[c]; exists {
				continue
			}
			seen[c] = struct{}{}
			if !m.inBounds(c) || m.board[c.Row][c.Col] == 0 {
				continue
			}
			m.board[c.Row][c.Col] = 0
			cleared++
		}
	}
	gained := cleared * 10 * wave
	m.score += gained
	return cleared, gained
}

func (m *Match3CascadeResolver) gravityLocked() int {
	moved := 0
	for col := 0; col < m.cfg.Width; col++ {
		writeRow := m.cfg.Height - 1
		for row := m.cfg.Height - 1; row >= 0; row-- {
			value := m.board[row][col]
			if value == 0 {
				continue
			}
			if row != writeRow {
				m.board[writeRow][col] = value
				m.board[row][col] = 0
				moved++
			}
			writeRow--
		}
	}
	return moved
}

func (m *Match3CascadeResolver) refillLocked() int {
	filled := 0
	for col := 0; col < m.cfg.Width; col++ {
		for row := m.cfg.Height - 1; row >= 0; row-- {
			if m.board[row][col] != 0 {
				continue
			}
			m.board[row][col] = m.nextRefillValueLocked()
			filled++
		}
	}
	return filled
}

func (m *Match3CascadeResolver) nextRefillValueLocked() int {
	if m.refillPos < len(m.refill) {
		value := m.refill[m.refillPos]
		m.refillPos++
		return value
	}
	m.refillSeed += 0x9e3779b97f4a7c15
	z := m.refillSeed
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z = z ^ (z >> 31)
	return int(z%uint64(m.cfg.Colors)) + 1
}

func (m *Match3CascadeResolver) specialsFor(groups []MatchGroup) []SpecialTile {
	if len(groups) == 0 {
		return nil
	}
	parent := make([]int, len(groups))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	cellOwner := make(map[Coord]int)
	for index, group := range groups {
		for _, c := range group.Cells {
			if previous, exists := cellOwner[c]; exists {
				union(previous, index)
			} else {
				cellOwner[c] = index
			}
		}
	}

	components := make(map[int][]int)
	for i := range groups {
		root := find(i)
		components[root] = append(components[root], i)
	}

	specials := make([]SpecialTile, 0, len(components))
	for _, indexes := range components {
		hasHorizontal := false
		hasVertical := false
		for _, index := range indexes {
			hasHorizontal = hasHorizontal || groups[index].Horizontal
			hasVertical = hasVertical || groups[index].Vertical
		}
		switch {
		case hasHorizontal && hasVertical:
			if at, ok := crossingCoord(groups, indexes); ok {
				specials = append(specials, SpecialTile{At: at, Kind: SpecialBurst})
			}
		case hasHorizontal:
			specials = append(specials, SpecialTile{At: m.specialAnchor(groups, indexes), Kind: SpecialStripedRow})
		case hasVertical:
			specials = append(specials, SpecialTile{At: m.specialAnchor(groups, indexes), Kind: SpecialStripedCol})
		}
	}

	sort.Slice(specials, func(i, j int) bool {
		if specials[i].At.Row != specials[j].At.Row {
			return specials[i].At.Row < specials[j].At.Row
		}
		if specials[i].At.Col != specials[j].At.Col {
			return specials[i].At.Col < specials[j].At.Col
		}
		return specials[i].Kind < specials[j].Kind
	})
	return specials
}

func (m *Match3CascadeResolver) specialAnchor(groups []MatchGroup, indexes []int) Coord {
	if m.lastSwap != nil {
		for _, preferred := range []Coord{m.lastSwap.A, m.lastSwap.B} {
			for _, index := range indexes {
				if containsCoord(groups[index].Cells, preferred) {
					return preferred
				}
			}
		}
	}

	best := groups[indexes[0]].Cells[0]
	for _, index := range indexes[1:] {
		for _, c := range groups[index].Cells {
			if c.Row < best.Row || (c.Row == best.Row && c.Col < best.Col) {
				best = c
			}
		}
	}
	return best
}

func crossingCoord(groups []MatchGroup, indexes []int) (Coord, bool) {
	horizontal := make(map[Coord]struct{})
	for _, index := range indexes {
		if !groups[index].Horizontal {
			continue
		}
		for _, c := range groups[index].Cells {
			horizontal[c] = struct{}{}
		}
	}
	var best Coord
	found := false
	for _, index := range indexes {
		if !groups[index].Vertical {
			continue
		}
		for _, c := range groups[index].Cells {
			if _, ok := horizontal[c]; !ok {
				continue
			}
			if !found || c.Row < best.Row || (c.Row == best.Row && c.Col < best.Col) {
				best = c
				found = true
			}
		}
	}
	return best, found
}

func findMatchesOn(board [][]int) []MatchGroup {
	height := len(board)
	if height == 0 {
		return nil
	}
	width := len(board[0])
	groups := make([]MatchGroup, 0)

	for row := 0; row < height; row++ {
		for col := 0; col < width; {
			value := board[row][col]
			if value == 0 {
				col++
				continue
			}
			start := col
			col++
			for col < width && board[row][col] == value {
				col++
			}
			if col-start < 3 {
				continue
			}
			cells := make([]Coord, 0, col-start)
			for current := start; current < col; current++ {
				cells = append(cells, Coord{Row: row, Col: current})
			}
			groups = append(groups, MatchGroup{Cells: cells, Horizontal: true})
		}
	}

	for col := 0; col < width; col++ {
		for row := 0; row < height; {
			value := board[row][col]
			if value == 0 {
				row++
				continue
			}
			start := row
			row++
			for row < height && board[row][col] == value {
				row++
			}
			if row-start < 3 {
				continue
			}
			cells := make([]Coord, 0, row-start)
			for current := start; current < row; current++ {
				cells = append(cells, Coord{Row: current, Col: col})
			}
			groups = append(groups, MatchGroup{Cells: cells, Vertical: true})
		}
	}

	sort.SliceStable(groups, func(i, j int) bool {
		first, second := groups[i].Cells[0], groups[j].Cells[0]
		if first.Row != second.Row {
			return first.Row < second.Row
		}
		if first.Col != second.Col {
			return first.Col < second.Col
		}
		if groups[i].Horizontal != groups[j].Horizontal {
			return groups[i].Horizontal
		}
		return false
	})
	return groups
}

func cloneBoard(board [][]int) [][]int {
	if board == nil {
		return nil
	}
	cloned := make([][]int, len(board))
	for row := range board {
		cloned[row] = append([]int(nil), board[row]...)
	}
	return cloned
}

func cloneGroups(groups []MatchGroup) []MatchGroup {
	if groups == nil {
		return nil
	}
	cloned := make([]MatchGroup, len(groups))
	for i, group := range groups {
		cloned[i] = MatchGroup{
			Cells:      append([]Coord(nil), group.Cells...),
			Horizontal: group.Horizontal,
			Vertical:   group.Vertical,
		}
	}
	return cloned
}

func containsCoord(cells []Coord, wanted Coord) bool {
	for _, c := range cells {
		if c == wanted {
			return true
		}
	}
	return false
}

func validCoord(c Coord, width, height int) bool {
	return c.Row >= 0 && c.Row < height && c.Col >= 0 && c.Col < width
}

func validGroups(groups []MatchGroup, width, height int) bool {
	for _, group := range groups {
		if len(group.Cells) < 3 || (!group.Horizontal && !group.Vertical) {
			return false
		}
		for _, c := range group.Cells {
			if !validCoord(c, width, height) {
				return false
			}
		}
	}
	return true
}
