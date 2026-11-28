package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankMemberName = errors.New("member name is required")
	ErrUnknownType     = errors.New("unknown member type")
	ErrInvalidCount    = errors.New("array count out of range")
	ErrDuplicateMember = errors.New("member already declared in this stage")
	ErrUnknownMember   = errors.New("member not declared")
	ErrStageConflict   = errors.New("member declared with a different shape")
	ErrInvalidStage    = errors.New("unknown shader stage")
	ErrInvalidGroup    = errors.New("binding group must not be negative")
	ErrBufferFull      = errors.New("buffer size limit exceeded")
	ErrTypeMismatch    = errors.New("value does not match member type")
	ErrBadSnapshot     = errors.New("invalid snapshot payload")
)

type Member struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Count  int      `json:"count"`
	Offset int      `json:"offset"`
	Size   int      `json:"size"`
	Stages []string `json:"stages"`
}

type PackerConfig struct {
	MaxSize int
	Stage   string
	Group   int
}

type UniformBufferPacker struct {
	cfg PackerConfig
}

func NewUniformBufferPacker(cfg PackerConfig) *UniformBufferPacker {
	return &UniformBufferPacker{cfg: cfg}
}

func (p *UniformBufferPacker) Declare(name, typ string, count int) error {
	return errNotImplemented
}

func (p *UniformBufferPacker) OffsetOf(name string) (int, error) {
	return 0, errNotImplemented
}

func (p *UniformBufferPacker) Size() int {
	return 0
}

func (p *UniformBufferPacker) Pack(values map[string]any) ([]byte, error) {
	return nil, errNotImplemented
}

func (p *UniformBufferPacker) SetStage(stage string) error {
	return errNotImplemented
}

func (p *UniformBufferPacker) Stage() string {
	return ""
}

func (p *UniformBufferPacker) BindGroup(group int) error {
	return errNotImplemented
}

func (p *UniformBufferPacker) Group() int {
	return 0
}

func (p *UniformBufferPacker) Reset() error {
	return errNotImplemented
}

func (p *UniformBufferPacker) Members() []Member {
	return nil
}

func (p *UniformBufferPacker) MissingMembers() []string {
	return nil
}

func (p *UniformBufferPacker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *UniformBufferPacker) Restore(data []byte) error {
	return errNotImplemented
}
