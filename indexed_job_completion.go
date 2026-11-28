package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidIndex 表示索引不在作业声明的范围内。
	ErrInvalidIndex = errors.New("invalid index")
	// ErrBlankReason 表示失败原因为空白。
	ErrBlankReason = errors.New("blank reason")
	// ErrInvalidPolicy 表示失败策略不是约定取值。
	ErrInvalidPolicy = errors.New("invalid policy")
	// ErrJobTerminated 表示作业已终止，不再接受进度事件。
	ErrJobTerminated = errors.New("job terminated")
	// ErrNotRetryable 表示该索引当前不允许继续重试。
	ErrNotRetryable = errors.New("not retryable")
	// ErrBadSnapshot 表示快照损坏。
	ErrBadSnapshot = errors.New("bad snapshot")
)

// FailPolicy 是索引重试耗尽后的处理策略。
type FailPolicy string

const (
	// PolicyRetry 继续按退避重试。
	PolicyRetry FailPolicy = "retry"
	// PolicyIgnore 记录失败但作业仍等所有索引进入终态。
	PolicyIgnore FailPolicy = "ignore"
	// PolicyFailJob 把作业整体判为失败。
	PolicyFailJob FailPolicy = "fail"
)

// JobLimits 描述索引总数、成功阈值与退避参数。
type JobLimits struct {
	Indices          int
	SuccessThreshold int
	MaxRetries       int
	BackoffBase      int
}

// IndexState 是单个索引的完成与重试情况。
type IndexState struct {
	Index     int
	Started   int
	Succeeded int
	Failed    int
	Retries   int
	Backoff   int
	Terminal  bool
	Reason    string
}

// JobState 是作业层面的汇总。
type JobState struct {
	Started    int
	Completed  int
	Failed     int
	Retrying   int
	Active     int
	Late       int
	Terminated bool
	Finished   bool
}

// IndexedJobCompletion 跟踪固定索引集合的完成情况与逐索引重试。
type IndexedJobCompletion struct {
	limits JobLimits
}

// NewIndexedJobCompletion 按作业参数构造跟踪器。
func NewIndexedJobCompletion(limits JobLimits) *IndexedJobCompletion {
	return &IndexedJobCompletion{limits: limits}
}

// Start 记录某个索引开始执行。
func (j *IndexedJobCompletion) Start(index int) error {
	return errNotImplemented
}

// Complete 记录某个索引的一次成功，达到阈值即进入完成终态。
func (j *IndexedJobCompletion) Complete(index int) error {
	return errNotImplemented
}

// Fail 记录某个索引的一次失败与原因。
func (j *IndexedJobCompletion) Fail(index int, reason string) error {
	return errNotImplemented
}

// Status 返回单个索引的状态。
func (j *IndexedJobCompletion) Status(index int) (IndexState, error) {
	return IndexState{}, errNotImplemented
}

// JobStatus 返回作业层面的汇总状态。
func (j *IndexedJobCompletion) JobStatus() JobState {
	return JobState{}
}

// Retry 为该索引消耗一次重试额度并返回剩余额度。
func (j *IndexedJobCompletion) Retry(index int) (int, error) {
	return 0, errNotImplemented
}

// Backoff 返回该索引当前的重试退避毫秒数。
func (j *IndexedJobCompletion) Backoff(index int) (int, error) {
	return 0, errNotImplemented
}

// SetPolicy 设置重试耗尽后的处理策略。
func (j *IndexedJobCompletion) SetPolicy(policy FailPolicy) error {
	return errNotImplemented
}

// Terminate 提前终止作业，之后到达的事件只记账。
func (j *IndexedJobCompletion) Terminate() error {
	return errNotImplemented
}

// Active 返回尚未进入终态的索引。
func (j *IndexedJobCompletion) Active() []int {
	return nil
}

// Snapshot 序列化索引状态与作业汇总。
func (j *IndexedJobCompletion) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 用快照整份替换当前状态。
func (j *IndexedJobCompletion) Restore(data []byte) error {
	return errNotImplemented
}
