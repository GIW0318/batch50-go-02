package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

var (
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

// indexTrack 是单个索引的内部账目，终态一旦落定不再回退。
type indexTrack struct {
	Index         int      `json:"index"`
	Started       int      `json:"started"`
	Succeeded     int      `json:"succeeded"`
	Failed        int      `json:"failed"`
	Retries       int      `json:"retries"`
	Backoff       int      `json:"backoff"`
	Terminal      bool     `json:"terminal"`
	SucceededDone bool     `json:"succeeded_terminal"`
	FailedDone    bool     `json:"failed_terminal"`
	Reason        string   `json:"reason"`
	Reasons       []string `json:"reasons,omitempty"`
}

// snapshotState 是 Snapshot/Restore 使用的整份账目。
type snapshotState struct {
	Limits     JobLimits     `json:"limits"`
	Policy     FailPolicy    `json:"policy"`
	Late       int           `json:"late"`
	Terminated bool          `json:"terminated"`
	JobFailed  bool          `json:"job_failed"`
	Indices    []*indexTrack `json:"indices"`
}

// IndexedJobCompletion 跟踪固定索引集合的完成情况与逐索引重试。
type IndexedJobCompletion struct {
	mu         sync.Mutex
	limits     JobLimits
	policy     FailPolicy
	late       int
	terminated bool
	jobFailed  bool
	indices    []*indexTrack
}

// NewIndexedJobCompletion 按作业参数构造跟踪器。
func NewIndexedJobCompletion(limits JobLimits) *IndexedJobCompletion {
	j := &IndexedJobCompletion{
		limits: limits,
		policy: PolicyRetry,
	}
	j.indices = make([]*indexTrack, limits.Indices)
	for i := range j.indices {
		j.indices[i] = &indexTrack{
			Index:   i,
			Backoff: limits.BackoffBase,
		}
	}
	return j
}

// inRange 判断索引是否落在 [0, Indices-1] 内。
func (j *IndexedJobCompletion) inRange(index int) bool {
	return index >= 0 && index < j.limits.Indices
}

// toIndexState 在锁内把内部账目转成对外状态。
func toIndexState(track *indexTrack) IndexState {
	return IndexState{
		Index:     track.Index,
		Started:   track.Started,
		Succeeded: track.Succeeded,
		Failed:    track.Failed,
		Retries:   track.Retries,
		Backoff:   track.Backoff,
		Terminal:  track.Terminal,
		Reason:    track.Reason,
	}
}

// Start 记录某个索引开始执行。
func (j *IndexedJobCompletion) Start(index int) error {
	if !j.inRange(index) {
		return ErrInvalidIndex
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.terminated {
		return ErrJobTerminated
	}
	j.indices[index].Started++
	return nil
}

// Complete 记录某个索引的一次成功，达到阈值即进入完成终态。
func (j *IndexedJobCompletion) Complete(index int) error {
	if !j.inRange(index) {
		return ErrInvalidIndex
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.terminated {
		j.late++
		return nil
	}
	track := j.indices[index]
	track.Succeeded++
	if !track.Terminal && track.Succeeded >= j.limits.SuccessThreshold {
		track.Terminal = true
		track.SucceededDone = true
	}
	return nil
}

// Fail 记录某个索引的一次失败与原因。
func (j *IndexedJobCompletion) Fail(index int, reason string) error {
	if !j.inRange(index) {
		return ErrInvalidIndex
	}
	if strings.TrimSpace(reason) == "" {
		return ErrBlankReason
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.terminated {
		j.late++
		return nil
	}
	track := j.indices[index]
	track.Failed++
	track.Reason = reason
	track.Reasons = append(track.Reasons, reason)
	// 已落定终态的索引：失败仅作噪声记录，不回退终态。
	if track.Terminal {
		return nil
	}
	// 重试额度已耗尽：按失败策略落定索引与作业的去向。
	if track.Retries >= j.limits.MaxRetries {
		switch j.policy {
		case PolicyIgnore:
			track.Terminal = true
			track.FailedDone = true
		case PolicyFailJob:
			track.Terminal = true
			track.FailedDone = true
			j.jobFailed = true
		case PolicyRetry:
			// 继续等待后续成功或作业终止，索引保持非终态。
		}
	}
	return nil
}

// Status 返回单个索引的状态。
func (j *IndexedJobCompletion) Status(index int) (IndexState, error) {
	if !j.inRange(index) {
		return IndexState{}, ErrInvalidIndex
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return toIndexState(j.indices[index]), nil
}

// JobStatus 返回作业层面的汇总状态。
func (j *IndexedJobCompletion) JobStatus() JobState {
	j.mu.Lock()
	defer j.mu.Unlock()
	state := JobState{
		Late:       j.late,
		Terminated: j.terminated,
	}
	allTerminal := len(j.indices) > 0
	for _, track := range j.indices {
		state.Started += track.Started
		if track.Terminal {
			if track.SucceededDone {
				state.Completed++
			}
			if track.FailedDone {
				state.Failed++
			}
		} else {
			allTerminal = false
			state.Active++
			if track.Retries > 0 {
				state.Retrying++
			}
		}
	}
	if len(j.indices) == 0 {
		allTerminal = true
	}
	state.Finished = j.terminated || j.jobFailed || allTerminal
	return state
}

// Retry 为该索引消耗一次重试额度并返回剩余额度。
func (j *IndexedJobCompletion) Retry(index int) (int, error) {
	if !j.inRange(index) {
		return 0, ErrInvalidIndex
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.terminated {
		return 0, ErrJobTerminated
	}
	track := j.indices[index]
	if track.Terminal {
		return 0, ErrNotRetryable
	}
	remaining := j.limits.MaxRetries - track.Retries
	if remaining <= 0 {
		return 0, ErrNotRetryable
	}
	track.Retries++
	track.Backoff *= 2
	return j.limits.MaxRetries - track.Retries, nil
}

// Backoff 返回该索引当前的重试退避毫秒数。
func (j *IndexedJobCompletion) Backoff(index int) (int, error) {
	if !j.inRange(index) {
		return 0, ErrInvalidIndex
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.indices[index].Backoff, nil
}

// SetPolicy 设置重试耗尽后的处理策略。
func (j *IndexedJobCompletion) SetPolicy(policy FailPolicy) error {
	switch policy {
	case PolicyRetry, PolicyIgnore, PolicyFailJob:
	default:
		return ErrInvalidPolicy
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.policy = policy
	return nil
}

// Terminate 提前终止作业，之后到达的事件只记账。
func (j *IndexedJobCompletion) Terminate() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.terminated = true
	return nil
}

// Active 返回尚未进入终态的索引。
func (j *IndexedJobCompletion) Active() []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	active := make([]int, 0, len(j.indices))
	for i, track := range j.indices {
		if !track.Terminal {
			active = append(active, i)
		}
	}
	return active
}

// Snapshot 序列化索引状态与作业汇总。
func (j *IndexedJobCompletion) Snapshot() ([]byte, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	snap := snapshotState{
		Limits:     j.limits,
		Policy:     j.policy,
		Late:       j.late,
		Terminated: j.terminated,
		JobFailed:  j.jobFailed,
		Indices:    make([]*indexTrack, len(j.indices)),
	}
	for i, track := range j.indices {
		copyTrack := *track
		if track.Reasons != nil {
			copyTrack.Reasons = append([]string(nil), track.Reasons...)
		}
		snap.Indices[i] = &copyTrack
	}
	return json.Marshal(&snap)
}

// Restore 用快照整份替换当前状态。
func (j *IndexedJobCompletion) Restore(data []byte) error {
	var snap snapshotState
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Limits != j.limits || len(snap.Indices) != j.limits.Indices {
		return ErrBadSnapshot
	}
	for i, track := range snap.Indices {
		if track == nil || track.Index != i {
			return ErrBadSnapshot
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.policy = snap.Policy
	j.late = snap.Late
	j.terminated = snap.Terminated
	j.jobFailed = snap.JobFailed
	j.indices = snap.Indices
	return nil
}
