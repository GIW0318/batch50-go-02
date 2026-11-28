package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidFlow      = errors.New("invalid flow id")
	ErrInvalidStep      = errors.New("invalid step definition")
	ErrDuplicateStep    = errors.New("step name already declared")
	ErrDuplicateStepKey = errors.New("step effect key already used")
	ErrFlowExists       = errors.New("flow already registered")
	ErrUnknownFlow      = errors.New("flow not found")
	ErrUnknownStep      = errors.New("step not found")
	ErrStepRunning      = errors.New("step is already running")
	ErrStepNotRunning   = errors.New("step is not running")
	ErrStepLimit        = errors.New("step limit reached")
	ErrAlreadyRunning   = errors.New("flow resume already running")
	ErrBadSnapshot      = errors.New("invalid checkpoint snapshot")
)

const (
	StepPending     = "pending"
	StepRunning     = "running"
	StepDone        = "done"
	StepFailed      = "failed"
	StepCompensated = "compensated"
)

// StepSpec declares one automation step. A non-empty EffectKey means the step
// writes to an external system and therefore takes part in compensation.
type StepSpec struct {
	Name      string
	EffectKey string
}

// StepView exposes the checkpoint state of one step.
type StepView struct {
	Name        string
	State       string
	EffectKey   string
	InputDigest string
	Attempts    int
	Seq         int64
}

// ResumeReport describes what a resumed run has to execute.
type ResumeReport struct {
	FlowID   string
	Cursor   int
	Executed []string
	Skipped  []string
}

type RpaStepCheckpoint struct {
	mu sync.Mutex
}

func NewRpaStepCheckpoint() *RpaStepCheckpoint {
	return &RpaStepCheckpoint{}
}

func (r *RpaStepCheckpoint) StartFlow(flowID string, steps []StepSpec) error {
	return errNotImplemented
}

func (r *RpaStepCheckpoint) Begin(flowID, step, inputDigest string) (StepView, error) {
	return StepView{}, errNotImplemented
}

func (r *RpaStepCheckpoint) Complete(flowID, step string) error {
	return errNotImplemented
}

func (r *RpaStepCheckpoint) Fail(flowID, step, reason string) error {
	return errNotImplemented
}

func (r *RpaStepCheckpoint) Resume(flowID string) (ResumeReport, error) {
	return ResumeReport{}, errNotImplemented
}

func (r *RpaStepCheckpoint) Release(flowID string) error {
	return errNotImplemented
}

func (r *RpaStepCheckpoint) Compensate(flowID string) ([]string, error) {
	return nil, errNotImplemented
}

func (r *RpaStepCheckpoint) Inspect(flowID string) ([]StepView, error) {
	return nil, errNotImplemented
}

func (r *RpaStepCheckpoint) StepStatus(flowID, step string) (StepView, error) {
	return StepView{}, errNotImplemented
}

func (r *RpaStepCheckpoint) Cursor(flowID string) (int, error) {
	return 0, errNotImplemented
}

func (r *RpaStepCheckpoint) Effects() []string {
	return nil
}

func (r *RpaStepCheckpoint) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *RpaStepCheckpoint) Restore(data []byte) error {
	return errNotImplemented
}
