package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 物品稀有度。
const (
	RarityCommon = "common"
	RarityRare   = "rare"
	RarityEpic   = "epic"
)

// 账本动作。
const (
	ActionDeposit  = "deposit"
	ActionWithdraw = "withdraw"
	ActionApprove  = "approve"
	ActionReject   = "reject"
)

var (
	ErrInvalidGuild    = errors.New("invalid guild id")
	ErrInvalidMember   = errors.New("invalid member id")
	ErrInvalidItem     = errors.New("invalid item")
	ErrInvalidRank     = errors.New("unknown rank")
	ErrTabDenied       = errors.New("tab not allowed for rank")
	ErrTabLimit        = errors.New("tab limit reached")
	ErrTabFull         = errors.New("tab capacity reached")
	ErrQtyLimit        = errors.New("withdraw quantity limit reached")
	ErrQuotaExceeded   = errors.New("daily quota exceeded")
	ErrItemUnavailable = errors.New("item unavailable")
	ErrPendingLimit    = errors.New("pending approval limit reached")
	ErrRequestNotFound = errors.New("request not found")
	ErrNotOfficer      = errors.New("officer rank required")
	ErrBadSnapshot     = errors.New("invalid guild bank snapshot")
)

type Item struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Rarity string `json:"rarity"`
	Qty    int    `json:"qty"`
	Tab    int    `json:"tab"`
}

type Request struct {
	ID           string    `json:"id"`
	Guild        string    `json:"guild"`
	Member       string    `json:"member"`
	Tab          int       `json:"tab"`
	ItemID       string    `json:"item_id"`
	Qty          int       `json:"qty"`
	NeedApproval bool      `json:"need_approval"`
	SubmittedAt  time.Time `json:"submitted_at"`
}

type Receipt struct {
	RequestID string `json:"request_id"`
	Guild     string `json:"guild"`
	Member    string `json:"member"`
	ItemID    string `json:"item_id"`
	Qty       int    `json:"qty"`
	Tab       int    `json:"tab"`
	Approved  bool   `json:"approved"`
	AuditSeq  int64  `json:"audit_seq"`
}

type QuotaState struct {
	Guild     string    `json:"guild"`
	Member    string    `json:"member"`
	Day       string    `json:"day"`
	Used      int       `json:"used"`
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	ResetAt   time.Time `json:"reset_at"`
}

type Tab struct {
	Index    int    `json:"index"`
	Capacity int    `json:"capacity"`
	Used     int    `json:"used"`
	Items    []Item `json:"items"`
}

type Entry struct {
	Seq    int64     `json:"seq"`
	Guild  string    `json:"guild"`
	Member string    `json:"member"`
	Action string    `json:"action"`
	ItemID string    `json:"item_id"`
	Qty    int       `json:"qty"`
	At     time.Time `json:"at"`
}

type BankConfig struct {
	TabCapacity           int    `json:"tab_capacity"`
	MaxTabs               int    `json:"max_tabs"`
	MaxAuditEntries       int    `json:"max_audit_entries"`
	MaxPending            int    `json:"max_pending"`
	MaxWithdrawPerRequest int    `json:"max_withdraw_per_request"`
	OfficerRank           string `json:"officer_rank"`
}

type bankTab struct {
	index int
	items map[string]*Item
	order []string
}

type quotaUsage struct {
	days map[string]int
}

type guildState struct {
	limits  map[string]map[int]int
	members map[string]string
	tabs    map[int]*bankTab
	usage   map[string]*quotaUsage
	pending map[string]*Request
	order   []string
	audit   []Entry
}

type GuildBankLedger struct {
	mu            sync.Mutex
	cfg           BankConfig
	now           time.Time
	seq           int64
	nextRequestID int64
	guilds        map[string]*guildState
}

func NewGuildBankLedger(cfg BankConfig) *GuildBankLedger {
	return &GuildBankLedger{
		cfg:    cfg,
		now:    time.Now(),
		guilds: make(map[string]*guildState),
	}
}

func (l *GuildBankLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

func (l *GuildBankLedger) SetMemberRank(guild, member, rank string) error {
	if !hasText(guild) {
		return ErrInvalidGuild
	}
	if !hasText(member) {
		return ErrInvalidMember
	}
	if !hasText(rank) {
		return ErrInvalidRank
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	gs := l.guilds[guild]
	if rank != l.cfg.OfficerRank {
		if gs == nil || gs.limits[rank] == nil {
			return ErrInvalidRank
		}
	}
	if gs == nil {
		gs = l.ensureGuild(guild)
	}
	gs.members[member] = rank
	return nil
}

func (l *GuildBankLedger) SetRankLimit(guild, rank string, tab int, daily int) error {
	if !hasText(guild) {
		return ErrInvalidGuild
	}
	if !hasText(rank) {
		return ErrInvalidRank
	}
	if daily < 0 {
		daily = 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if tab < 0 || tab >= l.cfg.MaxTabs {
		return ErrTabLimit
	}
	gs := l.ensureGuild(guild)
	tabs := gs.limits[rank]
	if tabs == nil {
		tabs = make(map[int]int)
		gs.limits[rank] = tabs
	}
	tabs[tab] = daily
	gs.ensureTab(tab)
	return nil
}

func (l *GuildBankLedger) Deposit(guild, member string, item Item) error {
	if !hasText(guild) {
		return ErrInvalidGuild
	}
	if !hasText(member) {
		return ErrInvalidMember
	}
	if !hasText(item.ID) || item.Qty <= 0 {
		return ErrInvalidItem
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if item.Tab < 0 || item.Tab >= l.cfg.MaxTabs {
		return ErrTabLimit
	}
	gs := l.guilds[guild]
	var tab *bankTab
	if gs != nil {
		tab = gs.tabs[item.Tab]
	}
	if tab == nil {
		if l.cfg.TabCapacity <= 0 || item.Qty > l.cfg.TabCapacity {
			return ErrTabFull
		}
		if gs == nil {
			gs = l.ensureGuild(guild)
		}
		tab = gs.ensureTab(item.Tab)
	} else {
		used := tabUsed(tab)
		if used > l.cfg.TabCapacity || item.Qty > l.cfg.TabCapacity-used {
			return ErrTabFull
		}
	}

	if existing := tab.items[item.ID]; existing != nil {
		existing.Qty += item.Qty
	} else {
		stored := item
		stored.Tab = item.Tab
		tab.items[item.ID] = &stored
		tab.order = append(tab.order, item.ID)
	}
	l.appendAudit(gs, guild, member, ActionDeposit, item.ID, item.Qty)
	return nil
}

func (l *GuildBankLedger) Withdraw(guild, member string, req Request) (Receipt, error) {
	if !hasText(guild) {
		return Receipt{}, ErrInvalidGuild
	}
	if !hasText(member) {
		return Receipt{}, ErrInvalidMember
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if req.Qty <= 0 || req.Qty > l.cfg.MaxWithdrawPerRequest {
		return Receipt{}, ErrQtyLimit
	}
	if !hasText(req.ItemID) {
		return Receipt{}, ErrInvalidItem
	}
	gs := l.guilds[guild]
	if gs == nil {
		return Receipt{}, ErrInvalidRank
	}
	rank, ok := gs.members[member]
	if !ok {
		return Receipt{}, ErrInvalidRank
	}
	limits, ok := gs.limits[rank]
	if !ok {
		return Receipt{}, ErrInvalidRank
	}
	if _, ok := limits[req.Tab]; !ok {
		return Receipt{}, ErrTabDenied
	}

	item := itemInTab(gs, req.Tab, req.ItemID)
	reserved := reservedItemQty(gs, req.Tab, req.ItemID, "")
	if item == nil || item.Qty-reserved < req.Qty {
		return Receipt{}, ErrItemUnavailable
	}

	day := dayKey(l.now)
	limit := quotaLimit(gs, rank)
	used := usedOn(gs, member, day)
	if used+reservedQuota(gs, member, day, "")+req.Qty > limit {
		return Receipt{}, ErrQuotaExceeded
	}

	needsApproval := item.Rarity == RarityRare || item.Rarity == RarityEpic
	if needsApproval {
		if l.cfg.MaxPending <= 0 || len(gs.pending) >= l.cfg.MaxPending {
			return Receipt{}, ErrPendingLimit
		}
		requestID := l.requestID(gs, req.ID)
		pending := &Request{
			ID:           requestID,
			Guild:        guild,
			Member:       member,
			Tab:          req.Tab,
			ItemID:       req.ItemID,
			Qty:          req.Qty,
			NeedApproval: true,
			SubmittedAt:  l.now,
		}
		gs.pending[requestID] = pending
		gs.order = append(gs.order, requestID)
		return Receipt{
			RequestID: requestID,
			Guild:     guild,
			Member:    member,
			ItemID:    req.ItemID,
			Qty:       req.Qty,
			Tab:       req.Tab,
			Approved:  false,
		}, nil
	}

	requestID := l.requestID(gs, req.ID)
	removeItemQty(tabFor(gs, req.Tab), req.ItemID, req.Qty)
	addUsed(gs, member, day, req.Qty)
	seq := l.appendAudit(gs, guild, member, ActionWithdraw, req.ItemID, req.Qty)
	return Receipt{
		RequestID: requestID,
		Guild:     guild,
		Member:    member,
		ItemID:    req.ItemID,
		Qty:       req.Qty,
		Tab:       req.Tab,
		Approved:  true,
		AuditSeq:  seq,
	}, nil
}

func (l *GuildBankLedger) Approve(guild, officer, reqID string) error {
	if !hasText(guild) {
		return ErrInvalidGuild
	}
	if !hasText(officer) {
		return ErrInvalidMember
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	gs := l.guilds[guild]
	if gs == nil || gs.members[officer] != l.cfg.OfficerRank {
		return ErrNotOfficer
	}
	pending := gs.pending[reqID]
	if pending == nil {
		return ErrRequestNotFound
	}

	rank, ok := gs.members[pending.Member]
	if !ok {
		return ErrInvalidRank
	}
	limits, ok := gs.limits[rank]
	if !ok {
		return ErrInvalidRank
	}
	if _, ok := limits[pending.Tab]; !ok {
		return ErrTabDenied
	}
	item := itemInTab(gs, pending.Tab, pending.ItemID)
	if item == nil || item.Qty-reservedItemQty(gs, pending.Tab, pending.ItemID, pending.ID) < pending.Qty {
		return ErrItemUnavailable
	}

	day := dayKey(pending.SubmittedAt)
	limit := quotaLimit(gs, rank)
	used := usedOn(gs, pending.Member, day)
	if used+reservedQuota(gs, pending.Member, day, pending.ID)+pending.Qty > limit {
		return ErrQuotaExceeded
	}

	removeItemQty(tabFor(gs, pending.Tab), pending.ItemID, pending.Qty)
	addUsed(gs, pending.Member, day, pending.Qty)
	l.removePending(gs, pending.ID)
	l.appendAudit(gs, guild, officer, ActionApprove, pending.ItemID, pending.Qty)
	return nil
}

func (l *GuildBankLedger) Reject(guild, officer, reqID, reason string) error {
	if !hasText(guild) {
		return ErrInvalidGuild
	}
	if !hasText(officer) {
		return ErrInvalidMember
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	gs := l.guilds[guild]
	if gs == nil || gs.members[officer] != l.cfg.OfficerRank {
		return ErrNotOfficer
	}
	pending := gs.pending[reqID]
	if pending == nil {
		return ErrRequestNotFound
	}
	l.removePending(gs, pending.ID)
	l.appendAudit(gs, guild, officer, ActionReject, pending.ItemID, pending.Qty)
	return nil
}

func (l *GuildBankLedger) Leave(guild, member string) error {
	if !hasText(guild) {
		return ErrInvalidGuild
	}
	if !hasText(member) {
		return ErrInvalidMember
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	gs := l.guilds[guild]
	if gs == nil {
		return nil
	}
	delete(gs.members, member)
	ids := make([]string, 0)
	for id, pending := range gs.pending {
		if pending.Member == member {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		l.removePending(gs, id)
	}
	return nil
}

func (l *GuildBankLedger) Quota(guild, member string) QuotaState {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now
	state := QuotaState{
		Guild:   guild,
		Member:  member,
		Day:     dayKey(now),
		ResetAt: nextReset(now),
	}
	if !hasText(guild) || !hasText(member) {
		return state
	}
	gs := l.guilds[guild]
	if gs == nil {
		return state
	}
	rank, ok := gs.members[member]
	if !ok {
		return state
	}
	state.Limit = quotaLimit(gs, rank)
	state.Used = usedOn(gs, member, state.Day)
	state.Remaining = state.Limit - state.Used
	if state.Remaining < 0 {
		state.Remaining = 0
	}
	return state
}

func (l *GuildBankLedger) Tabs(guild string) []Tab {
	l.mu.Lock()
	defer l.mu.Unlock()

	tabs := make([]Tab, 0)
	gs := l.guilds[guild]
	if gs == nil {
		return tabs
	}
	indexes := make([]int, 0, len(gs.tabs))
	for index := range gs.tabs {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		bankTab := gs.tabs[index]
		items := make([]Item, 0, len(bankTab.items))
		used := 0
		for _, id := range bankTab.order {
			item := bankTab.items[id]
			if item == nil {
				continue
			}
			copyItem := *item
			copyItem.Tab = index
			items = append(items, copyItem)
			used += copyItem.Qty
		}
		tabs = append(tabs, Tab{
			Index:    index,
			Capacity: l.cfg.TabCapacity,
			Used:     used,
			Items:    items,
		})
	}
	return tabs
}

func (l *GuildBankLedger) Pending(guild string) []Request {
	l.mu.Lock()
	defer l.mu.Unlock()

	gs := l.guilds[guild]
	pending := make([]Request, 0)
	if gs == nil {
		return pending
	}
	seen := make(map[string]bool, len(gs.pending))
	for _, id := range gs.order {
		request := gs.pending[id]
		if request == nil || seen[id] {
			continue
		}
		pending = append(pending, *request)
		seen[id] = true
	}
	extraIDs := make([]string, 0)
	for id := range gs.pending {
		if !seen[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Strings(extraIDs)
	for _, id := range extraIDs {
		pending = append(pending, *gs.pending[id])
	}
	sort.SliceStable(pending, func(i, j int) bool {
		return pending[i].SubmittedAt.Before(pending[j].SubmittedAt)
	})
	return pending
}

func (l *GuildBankLedger) Audit(guild string, n int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	gs := l.guilds[guild]
	if gs == nil {
		return []Entry{}
	}
	start := 0
	if n > 0 && n < len(gs.audit) {
		start = len(gs.audit) - n
	}
	entries := make([]Entry, len(gs.audit)-start)
	copy(entries, gs.audit[start:])
	return entries
}

func (l *GuildBankLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := l.snapshotLocked()
	snapshot.Checksum = ""
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	snapshot.Checksum = hex.EncodeToString(sum[:])
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (l *GuildBankLedger) Restore(data []byte) error {
	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil ||
		snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	checksum := snapshot.Checksum
	snapshot.Checksum = ""
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(payload)
	if checksum != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}
	guilds, err := buildGuilds(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snapshot.Config
	l.now = snapshot.Now
	l.seq = snapshot.Seq
	l.nextRequestID = snapshot.NextRequestID
	l.guilds = guilds
	return nil
}

func hasText(value string) bool {
	return strings.TrimSpace(value) != ""
}

func (l *GuildBankLedger) ensureGuild(guild string) *guildState {
	gs := l.guilds[guild]
	if gs != nil {
		return gs
	}
	gs = &guildState{
		limits:  make(map[string]map[int]int),
		members: make(map[string]string),
		tabs:    make(map[int]*bankTab),
		usage:   make(map[string]*quotaUsage),
		pending: make(map[string]*Request),
	}
	l.guilds[guild] = gs
	return gs
}

func (gs *guildState) ensureTab(index int) *bankTab {
	if tab := gs.tabs[index]; tab != nil {
		return tab
	}
	tab := &bankTab{
		index: index,
		items: make(map[string]*Item),
	}
	gs.tabs[index] = tab
	return tab
}

func tabFor(gs *guildState, index int) *bankTab {
	if gs == nil {
		return nil
	}
	return gs.tabs[index]
}

func tabUsed(tab *bankTab) int {
	if tab == nil {
		return 0
	}
	used := 0
	for _, item := range tab.items {
		used += item.Qty
	}
	return used
}

func itemInTab(gs *guildState, tab int, itemID string) *Item {
	bankTab := tabFor(gs, tab)
	if bankTab == nil {
		return nil
	}
	return bankTab.items[itemID]
}

func removeItemQty(tab *bankTab, itemID string, qty int) {
	if tab == nil {
		return
	}
	item := tab.items[itemID]
	if item == nil {
		return
	}
	item.Qty -= qty
	if item.Qty > 0 {
		return
	}
	delete(tab.items, itemID)
	for i, id := range tab.order {
		if id == itemID {
			tab.order = append(tab.order[:i], tab.order[i+1:]...)
			break
		}
	}
}

func (l *GuildBankLedger) appendAudit(gs *guildState, guild, member, action, itemID string, qty int) int64 {
	l.seq++
	gs.audit = append(gs.audit, Entry{
		Seq:    l.seq,
		Guild:  guild,
		Member: member,
		Action: action,
		ItemID: itemID,
		Qty:    qty,
		At:     l.now,
	})
	if l.cfg.MaxAuditEntries <= 0 {
		gs.audit = nil
	} else if len(gs.audit) > l.cfg.MaxAuditEntries {
		start := len(gs.audit) - l.cfg.MaxAuditEntries
		gs.audit = append([]Entry(nil), gs.audit[start:]...)
	}
	return l.seq
}

func (l *GuildBankLedger) requestID(gs *guildState, requested string) string {
	if hasText(requested) {
		if _, exists := gs.pending[requested]; !exists {
			return requested
		}
	}
	for {
		l.nextRequestID++
		id := "req-" + strconv.FormatInt(l.nextRequestID, 10)
		if _, exists := gs.pending[id]; !exists {
			return id
		}
	}
}

func (l *GuildBankLedger) removePending(gs *guildState, id string) {
	delete(gs.pending, id)
	for i, pendingID := range gs.order {
		if pendingID == id {
			gs.order = append(gs.order[:i], gs.order[i+1:]...)
			break
		}
	}
}

func reservedItemQty(gs *guildState, tab int, itemID, exceptID string) int {
	total := 0
	for id, request := range gs.pending {
		if id == exceptID || request.Tab != tab || request.ItemID != itemID {
			continue
		}
		total += request.Qty
	}
	return total
}

func reservedQuota(gs *guildState, member, day, exceptID string) int {
	total := 0
	for id, request := range gs.pending {
		if id == exceptID || request.Member != member || dayKey(request.SubmittedAt) != day {
			continue
		}
		total += request.Qty
	}
	return total
}

func quotaLimit(gs *guildState, rank string) int {
	total := 0
	for _, daily := range gs.limits[rank] {
		if daily > 0 {
			total += daily
		}
	}
	return total
}

func usedOn(gs *guildState, member, day string) int {
	usage := gs.usage[member]
	if usage == nil {
		return 0
	}
	return usage.days[day]
}

func addUsed(gs *guildState, member, day string, qty int) {
	usage := gs.usage[member]
	if usage == nil {
		usage = &quotaUsage{days: make(map[string]int)}
		gs.usage[member] = usage
	}
	if usage.days == nil {
		usage.days = make(map[string]int)
	}
	usage.days[day] += qty
}

func dayKey(at time.Time) string {
	return at.Format("2006-01-02")
}

func nextReset(at time.Time) time.Time {
	year, month, day := at.Date()
	return time.Date(year, month, day+1, 0, 0, 0, 0, at.Location())
}

const (
	snapshotFormat  = "guild-bank-ledger"
	snapshotVersion = 1
)

type ledgerSnapshot struct {
	Format        string          `json:"format"`
	Version       int             `json:"version"`
	Checksum      string          `json:"checksum"`
	Config        BankConfig      `json:"config"`
	Now           time.Time       `json:"now"`
	Seq           int64           `json:"seq"`
	NextRequestID int64           `json:"next_request_id"`
	Guilds        []snapshotGuild `json:"guilds"`
}

type snapshotGuild struct {
	ID      string           `json:"id"`
	Limits  []snapshotRank   `json:"limits"`
	Members []snapshotMember `json:"members"`
	Tabs    []snapshotTab    `json:"tabs"`
	Usage   []snapshotUsage  `json:"usage"`
	Pending []Request        `json:"pending"`
	Audit   []Entry          `json:"audit"`
}

type snapshotRank struct {
	Rank string            `json:"rank"`
	Tabs []snapshotRankTab `json:"tabs"`
}

type snapshotRankTab struct {
	Tab   int `json:"tab"`
	Daily int `json:"daily"`
}

type snapshotMember struct {
	Member string `json:"member"`
	Rank   string `json:"rank"`
}

type snapshotTab struct {
	Index int    `json:"index"`
	Items []Item `json:"items"`
}

type snapshotUsage struct {
	Member string             `json:"member"`
	Days   []snapshotUsageDay `json:"days"`
}

type snapshotUsageDay struct {
	Day  string `json:"day"`
	Used int    `json:"used"`
}

func (l *GuildBankLedger) snapshotLocked() ledgerSnapshot {
	snapshot := ledgerSnapshot{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		Config:        l.cfg,
		Now:           l.now,
		Seq:           l.seq,
		NextRequestID: l.nextRequestID,
		Guilds:        make([]snapshotGuild, 0, len(l.guilds)),
	}
	guildIDs := make([]string, 0, len(l.guilds))
	for guild := range l.guilds {
		guildIDs = append(guildIDs, guild)
	}
	sort.Strings(guildIDs)
	for _, guildID := range guildIDs {
		gs := l.guilds[guildID]
		guild := snapshotGuild{
			ID:      guildID,
			Limits:  make([]snapshotRank, 0, len(gs.limits)),
			Members: make([]snapshotMember, 0, len(gs.members)),
			Tabs:    make([]snapshotTab, 0, len(gs.tabs)),
			Usage:   make([]snapshotUsage, 0, len(gs.usage)),
		}

		ranks := make([]string, 0, len(gs.limits))
		for rank := range gs.limits {
			ranks = append(ranks, rank)
		}
		sort.Strings(ranks)
		for _, rank := range ranks {
			tabs := gs.limits[rank]
			indexes := make([]int, 0, len(tabs))
			for tab := range tabs {
				indexes = append(indexes, tab)
			}
			sort.Ints(indexes)
			rankSnapshot := snapshotRank{Rank: rank, Tabs: make([]snapshotRankTab, 0, len(indexes))}
			for _, tab := range indexes {
				rankSnapshot.Tabs = append(rankSnapshot.Tabs, snapshotRankTab{Tab: tab, Daily: tabs[tab]})
			}
			guild.Limits = append(guild.Limits, rankSnapshot)
		}

		members := make([]string, 0, len(gs.members))
		for member := range gs.members {
			members = append(members, member)
		}
		sort.Strings(members)
		for _, member := range members {
			guild.Members = append(guild.Members, snapshotMember{Member: member, Rank: gs.members[member]})
		}

		tabIndexes := make([]int, 0, len(gs.tabs))
		for index := range gs.tabs {
			tabIndexes = append(tabIndexes, index)
		}
		sort.Ints(tabIndexes)
		for _, index := range tabIndexes {
			tab := gs.tabs[index]
			items := make([]Item, 0, len(tab.items))
			for _, id := range tab.order {
				item := tab.items[id]
				if item == nil {
					continue
				}
				copyItem := *item
				copyItem.Tab = index
				items = append(items, copyItem)
			}
			guild.Tabs = append(guild.Tabs, snapshotTab{Index: index, Items: items})
		}

		usageMembers := make([]string, 0, len(gs.usage))
		for member := range gs.usage {
			usageMembers = append(usageMembers, member)
		}
		sort.Strings(usageMembers)
		for _, member := range usageMembers {
			usage := gs.usage[member]
			days := make([]string, 0, len(usage.days))
			for day := range usage.days {
				days = append(days, day)
			}
			sort.Strings(days)
			usageSnapshot := snapshotUsage{Member: member, Days: make([]snapshotUsageDay, 0, len(days))}
			for _, day := range days {
				usageSnapshot.Days = append(usageSnapshot.Days, snapshotUsageDay{Day: day, Used: usage.days[day]})
			}
			guild.Usage = append(guild.Usage, usageSnapshot)
		}

		seen := make(map[string]bool, len(gs.pending))
		for _, id := range gs.order {
			request := gs.pending[id]
			if request == nil || seen[id] {
				continue
			}
			guild.Pending = append(guild.Pending, *request)
			seen[id] = true
		}
		extraIDs := make([]string, 0)
		for id := range gs.pending {
			if !seen[id] {
				extraIDs = append(extraIDs, id)
			}
		}
		sort.Strings(extraIDs)
		for _, id := range extraIDs {
			guild.Pending = append(guild.Pending, *gs.pending[id])
		}
		guild.Audit = append([]Entry(nil), gs.audit...)
		snapshot.Guilds = append(snapshot.Guilds, guild)
	}
	return snapshot
}

func buildGuilds(snapshot ledgerSnapshot) (map[string]*guildState, error) {
	guilds := make(map[string]*guildState, len(snapshot.Guilds))
	var maxAuditSeq int64
	for _, guild := range snapshot.Guilds {
		if !hasText(guild.ID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := guilds[guild.ID]; exists {
			return nil, ErrBadSnapshot
		}
		gs := &guildState{
			limits:  make(map[string]map[int]int),
			members: make(map[string]string),
			tabs:    make(map[int]*bankTab),
			usage:   make(map[string]*quotaUsage),
			pending: make(map[string]*Request),
		}

		for _, rank := range guild.Limits {
			if !hasText(rank.Rank) || gs.limits[rank.Rank] != nil {
				return nil, ErrBadSnapshot
			}
			tabs := make(map[int]int, len(rank.Tabs))
			gs.limits[rank.Rank] = tabs
			for _, limit := range rank.Tabs {
				if limit.Tab < 0 || limit.Tab >= snapshot.Config.MaxTabs || limit.Daily < 0 {
					return nil, ErrBadSnapshot
				}
				if _, exists := tabs[limit.Tab]; exists {
					return nil, ErrBadSnapshot
				}
				tabs[limit.Tab] = limit.Daily
			}
		}

		for _, tab := range guild.Tabs {
			if tab.Index < 0 || tab.Index >= snapshot.Config.MaxTabs {
				return nil, ErrBadSnapshot
			}
			if _, exists := gs.tabs[tab.Index]; exists {
				return nil, ErrBadSnapshot
			}
			bankTab := gs.ensureTab(tab.Index)
			used := 0
			for _, item := range tab.Items {
				if !hasText(item.ID) || item.Qty <= 0 {
					return nil, ErrBadSnapshot
				}
				if _, exists := bankTab.items[item.ID]; exists {
					return nil, ErrBadSnapshot
				}
				copyItem := item
				copyItem.Tab = tab.Index
				bankTab.items[item.ID] = &copyItem
				bankTab.order = append(bankTab.order, item.ID)
				used += item.Qty
			}
			if used > 0 && (snapshot.Config.TabCapacity <= 0 || used > snapshot.Config.TabCapacity) {
				return nil, ErrBadSnapshot
			}
		}
		for _, tabs := range gs.limits {
			for tab := range tabs {
				if gs.tabs[tab] == nil {
					return nil, ErrBadSnapshot
				}
			}
		}

		for _, member := range guild.Members {
			if !hasText(member.Member) || !hasText(member.Rank) {
				return nil, ErrBadSnapshot
			}
			if _, exists := gs.members[member.Member]; exists {
				return nil, ErrBadSnapshot
			}
			if member.Rank != snapshot.Config.OfficerRank && gs.limits[member.Rank] == nil {
				return nil, ErrBadSnapshot
			}
			gs.members[member.Member] = member.Rank
		}

		for _, usage := range guild.Usage {
			if !hasText(usage.Member) || gs.usage[usage.Member] != nil {
				return nil, ErrBadSnapshot
			}
			account := &quotaUsage{days: make(map[string]int, len(usage.Days))}
			gs.usage[usage.Member] = account
			for _, day := range usage.Days {
				if _, err := time.Parse("2006-01-02", day.Day); err != nil || day.Used < 0 {
					return nil, ErrBadSnapshot
				}
				if _, exists := account.days[day.Day]; exists {
					return nil, ErrBadSnapshot
				}
				account.days[day.Day] = day.Used
			}
		}

		if snapshot.Config.MaxPending <= 0 && len(guild.Pending) > 0 {
			return nil, ErrBadSnapshot
		}
		if snapshot.Config.MaxPending > 0 && len(guild.Pending) > snapshot.Config.MaxPending {
			return nil, ErrBadSnapshot
		}
		for i := range guild.Pending {
			request := guild.Pending[i]
			if !hasText(request.ID) || request.Guild != guild.ID || !hasText(request.Member) ||
				request.Tab < 0 || request.Tab >= snapshot.Config.MaxTabs || !hasText(request.ItemID) ||
				request.Qty <= 0 || request.Qty > snapshot.Config.MaxWithdrawPerRequest {
				return nil, ErrBadSnapshot
			}
			if _, exists := gs.pending[request.ID]; exists {
				return nil, ErrBadSnapshot
			}
			if gs.members[request.Member] == "" {
				return nil, ErrBadSnapshot
			}
			item := itemInTab(gs, request.Tab, request.ItemID)
			if item == nil || item.Qty < request.Qty {
				return nil, ErrBadSnapshot
			}
			copyRequest := request
			copyRequest.NeedApproval = true
			gs.pending[request.ID] = &copyRequest
			gs.order = append(gs.order, request.ID)
		}

		if snapshot.Config.MaxAuditEntries <= 0 && len(guild.Audit) > 0 {
			return nil, ErrBadSnapshot
		}
		if snapshot.Config.MaxAuditEntries > 0 && len(guild.Audit) > snapshot.Config.MaxAuditEntries {
			return nil, ErrBadSnapshot
		}
		var previousSeq int64
		for _, entry := range guild.Audit {
			if entry.Seq <= previousSeq || entry.Guild != guild.ID || !hasText(entry.Member) ||
				!hasText(entry.ItemID) || entry.Qty <= 0 || !validAuditAction(entry.Action) {
				return nil, ErrBadSnapshot
			}
			previousSeq = entry.Seq
			if entry.Seq > maxAuditSeq {
				maxAuditSeq = entry.Seq
			}
		}
		gs.audit = append([]Entry(nil), guild.Audit...)
		guilds[guild.ID] = gs
	}
	if maxAuditSeq > snapshot.Seq || snapshot.Seq < 0 || snapshot.NextRequestID < 0 {
		return nil, ErrBadSnapshot
	}
	return guilds, nil
}

func validAuditAction(action string) bool {
	switch action {
	case ActionDeposit, ActionWithdraw, ActionApprove, ActionReject:
		return true
	default:
		return false
	}
}
