package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	day  string
	used int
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
	mu     sync.Mutex
	cfg    BankConfig
	now    time.Time
	seq    int64
	guilds map[string]*guildState
}

func NewGuildBankLedger(cfg BankConfig) *GuildBankLedger {
	return &GuildBankLedger{cfg: cfg}
}

func (l *GuildBankLedger) SetNow(now time.Time) {
	l.now = now
}

func (l *GuildBankLedger) SetMemberRank(guild, member, rank string) error {
	return errNotImplemented
}

func (l *GuildBankLedger) SetRankLimit(guild, rank string, tab int, daily int) error {
	return errNotImplemented
}

func (l *GuildBankLedger) Deposit(guild, member string, item Item) error {
	return errNotImplemented
}

func (l *GuildBankLedger) Withdraw(guild, member string, req Request) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

func (l *GuildBankLedger) Approve(guild, officer, reqID string) error {
	return errNotImplemented
}

func (l *GuildBankLedger) Reject(guild, officer, reqID, reason string) error {
	return errNotImplemented
}

func (l *GuildBankLedger) Leave(guild, member string) error {
	return errNotImplemented
}

func (l *GuildBankLedger) Quota(guild, member string) QuotaState {
	return QuotaState{}
}

func (l *GuildBankLedger) Tabs(guild string) []Tab {
	return nil
}

func (l *GuildBankLedger) Pending(guild string) []Request {
	return nil
}

func (l *GuildBankLedger) Audit(guild string, n int) []Entry {
	return nil
}

func (l *GuildBankLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *GuildBankLedger) Restore(data []byte) error {
	return errNotImplemented
}
