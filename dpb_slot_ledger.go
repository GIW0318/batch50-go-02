package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidCapacity     = errors.New("invalid slot capacity")
	ErrInvalidReorderDepth = errors.New("invalid reorder depth")
	ErrSlotNotFound        = errors.New("slot not found")
	ErrDuplicateFrame      = errors.New("frame already decoded")
	ErrCapacityExceeded    = errors.New("no evictable slot")
	ErrLongTermLimit       = errors.New("long-term reference limit reached")
	ErrPlaceholderLimit    = errors.New("placeholder limit reached")
	ErrBadSnapshot         = errors.New("invalid snapshot")
)

// Picture is one decoded picture entering the DPB.
type Picture struct {
	FrameNum int
	PTS      int64
	IDR      bool
	Data     []byte
}

// Slot describes one occupied decode picture buffer slot.
type Slot struct {
	Index       int
	FrameNum    int
	PTS         int64
	Reference   bool
	LongTerm    bool
	Placeholder bool
	RefID       int
}

// Stats is a consistent snapshot of the ledger counters.
type Stats struct {
	Capacity      int
	Used          int
	LongTerm      int
	Placeholders  int
	OutputPending int
	ReorderDepth  int
}

// DpbSlotLedger tracks slot allocation, reference marks and output reordering.
type DpbSlotLedger struct {
	capacity int
	depth    int
}

func NewDpbSlotLedger() *DpbSlotLedger {
	return &DpbSlotLedger{capacity: 8}
}

func (l *DpbSlotLedger) SetCapacity(n int) error { return errNotImplemented }

func (l *DpbSlotLedger) Decode(pic Picture) (Slot, error) { return Slot{}, errNotImplemented }

func (l *DpbSlotLedger) MarkReference(slot int, longTerm bool, id int) error {
	return errNotImplemented
}

func (l *DpbSlotLedger) UnmarkReference(slot int) error { return errNotImplemented }

func (l *DpbSlotLedger) Bump() ([]Slot, error) { return nil, errNotImplemented }

func (l *DpbSlotLedger) OutputReady() []Picture { return nil }

func (l *DpbSlotLedger) Flush() []Picture { return nil }

func (l *DpbSlotLedger) SetReorderDepth(n int) error { return errNotImplemented }

func (l *DpbSlotLedger) Stats() Stats { return Stats{} }

func (l *DpbSlotLedger) Snapshot() ([]byte, error) { return nil, errNotImplemented }

func (l *DpbSlotLedger) Restore(data []byte) error { return errNotImplemented }
