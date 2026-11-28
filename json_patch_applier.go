package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	OpAdd     = "add"
	OpRemove  = "remove"
	OpReplace = "replace"
	OpMove    = "move"
	OpCopy    = "copy"
	OpTest    = "test"
)

const (
	ValueObject = "object"
	ValueArray  = "array"
	ValueString = "string"
	ValueNumber = "number"
	ValueBool   = "bool"
	ValueNull   = "null"
)

var (
	ErrBadDocument     = errors.New("document is not valid json")
	ErrBadPatch        = errors.New("patch is not a valid json patch")
	ErrBadPointer      = errors.New("json pointer is malformed")
	ErrPathNotFound    = errors.New("json pointer target does not exist")
	ErrIndexOutOfRange = errors.New("array index is out of range")
	ErrTestFailed      = errors.New("test operation did not match")
	ErrInvalidOp       = errors.New("patch operation is incomplete")
	ErrBadMove         = errors.New("move target lies inside the source subtree")
	ErrLimitExceeded   = errors.New("patch exceeds the configured limits")
	ErrBadLimit        = errors.New("limits must not be negative")
	ErrBadSnapshot     = errors.New("invalid applier snapshot")
)

// Document is one decoded JSON document.
type Document struct {
	Root any `json:"root"`
}

// Value is a resolved node of a document.
type Value struct {
	Kind string  `json:"kind"`
	Raw  any     `json:"raw,omitempty"`
	Str  string  `json:"str,omitempty"`
	Num  float64 `json:"num,omitempty"`
	Bool bool    `json:"bool,omitempty"`
}

// Op is a single JSON patch operation.
type Op struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
}

// Limits caps patch size, pointer depth and document node count.
type Limits struct {
	MaxOps   int `json:"max_ops"`
	MaxDepth int `json:"max_depth"`
	MaxNodes int `json:"max_nodes"`
}

// JsonPatchApplier applies JSON patches atomically to decoded documents.
type JsonPatchApplier struct {
	mu     sync.Mutex
	limits Limits
}

func NewJsonPatchApplier(l Limits) *JsonPatchApplier {
	return &JsonPatchApplier{limits: l}
}

func (a *JsonPatchApplier) Parse(doc []byte) (Document, error) {
	return Document{}, errNotImplemented
}

func (a *JsonPatchApplier) ParsePatch(raw []byte) ([]Op, error) {
	return nil, errNotImplemented
}

func (a *JsonPatchApplier) ParseOne(raw []byte) (Op, error) {
	return Op{}, errNotImplemented
}

func (a *JsonPatchApplier) Apply(doc Document, ops []Op) (Document, error) {
	return Document{}, errNotImplemented
}

func (a *JsonPatchApplier) ApplyOne(doc Document, op Op) (Document, error) {
	return Document{}, errNotImplemented
}

func (a *JsonPatchApplier) Resolve(doc Document, pointer string) (Value, error) {
	return Value{}, errNotImplemented
}

func (a *JsonPatchApplier) Validate(ops []Op) error {
	return errNotImplemented
}

func (p *JsonPatchApplier) Diff(a, b Document) ([]Op, error) {
	return nil, errNotImplemented
}

func (a *JsonPatchApplier) SetLimits(l Limits) error {
	return errNotImplemented
}

func (a *JsonPatchApplier) Limits() Limits {
	return Limits{}
}

func (a *JsonPatchApplier) CountNodes(doc Document) (int, error) {
	return 0, errNotImplemented
}

func (a *JsonPatchApplier) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (a *JsonPatchApplier) Restore(data []byte) error {
	return errNotImplemented
}
