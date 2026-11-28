package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrUnsupportedRate = errors.New("unsupported frame rate")
	ErrInvalidTimecode = errors.New("invalid timecode")
	ErrFrameRange      = errors.New("frame number out of range")
	ErrBackwardRange   = errors.New("range runs backwards")
	ErrBadSnapshot     = errors.New("invalid snapshot")
)

const (
	Rate23976  = "23.976"
	Rate24     = "24"
	Rate25     = "25"
	Rate2997   = "29.97"
	Rate2997DF = "29.97df"
	Rate30     = "30"
	Rate5994   = "59.94"
	Rate5994DF = "59.94df"
)

type rateSpec struct {
	rate      string
	nominal   int64
	dropFrame bool
	dropCount int64
}

// SmpteTimecodeArbiter converts between drop/non-drop SMPTE timecodes and
// absolute frame numbers for a single configured time base.
type SmpteTimecodeArbiter struct {
	mu   sync.RWMutex
	rate string
	wrap bool
	seq  uint64
}

func NewSmpteTimecodeArbiter() *SmpteTimecodeArbiter {
	return &SmpteTimecodeArbiter{rate: Rate25}
}

func (t *SmpteTimecodeArbiter) SetRate(rate string) error {
	if _, err := lookupRate(rate); err != nil {
		return ErrUnsupportedRate
	}
	t.mu.Lock()
	t.rate = rate
	t.seq++
	t.mu.Unlock()
	return nil
}

func (t *SmpteTimecodeArbiter) ToFrames(tc string) (int64, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return 0, err
	}
	h, m, s, f, err := parseTimecode(tc, spec, false)
	if err != nil {
		return 0, err
	}
	return framesFromFields(h, m, s, f, spec), nil
}

func (t *SmpteTimecodeArbiter) FromFrames(n int64) (string, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return "", err
	}
	if n < 0 || n >= dayFrames(spec) {
		return "", ErrFrameRange
	}
	return timecodeFromFrame(n, spec), nil
}

func (t *SmpteTimecodeArbiter) Add(tc string, frames int64) (string, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return "", err
	}
	h, m, s, f, err := parseTimecode(tc, spec, false)
	if err != nil {
		return "", err
	}

	day := dayFrames(spec)
	if spec.rate == Rate25 {
		return addWithinHour(h, m, s, f, frames, spec, day), nil
	}

	pos := framesFromFields(h, m, s, f, spec)
	offset := frames % day
	if offset == 0 {
		return tc, nil
	}
	pos += offset
	if pos < 0 {
		pos += day
	} else if pos >= day {
		pos -= day
	}
	return timecodeFromFrame(pos, spec), nil
}

func addWithinHour(h, m, s, f, frames int64, spec rateSpec, period int64) string {
	withinHour := (m*60+s)*spec.nominal + f
	offset := frames % period
	withinHour += offset
	if withinHour < 0 {
		withinHour += period
		h = (h + 23) % 24
	} else if withinHour >= period {
		withinHour -= period
		h = (h + 1) % 24
	}

	seconds := withinHour / spec.nominal
	minutes := seconds / 60
	seconds %= 60
	frame := withinHour % spec.nominal
	return formatTimecode(h, minutes, seconds, frame)
}

func (t *SmpteTimecodeArbiter) Duration(from, to string) (int64, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return 0, err
	}
	day := dayFrames(spec)
	fromFrames, err := framesForTimecode(from, spec)
	if err != nil {
		return 0, err
	}
	toFrames, err := framesForTimecode(to, spec)
	if err != nil {
		return 0, err
	}
	fromFrames = normalizeFrame(fromFrames, day)
	toFrames = normalizeFrame(toFrames, day)
	if toFrames >= fromFrames {
		return toFrames - fromFrames, nil
	}
	if !t.wrap {
		return 0, ErrBackwardRange
	}
	return day - fromFrames + toFrames, nil
}

func (t *SmpteTimecodeArbiter) Compare(a, b string) (int, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return 0, err
	}
	day := dayFrames(spec)
	aFrames, err := framesForTimecode(a, spec)
	if err != nil {
		return 0, err
	}
	bFrames, err := framesForTimecode(b, spec)
	if err != nil {
		return 0, err
	}
	aFrames = normalizeFrame(aFrames, day)
	bFrames = normalizeFrame(bFrames, day)
	switch {
	case aFrames < bFrames:
		return -1, nil
	case aFrames > bFrames:
		return 1, nil
	default:
		return 0, nil
	}
}

func (t *SmpteTimecodeArbiter) Validate(tc string) error {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return err
	}
	_, _, _, _, err = parseTimecode(tc, spec, false)
	return err
}

func (t *SmpteTimecodeArbiter) Normalize(tc string) (string, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	spec, err := t.specLocked()
	if err != nil {
		return "", err
	}
	h, m, s, f, err := parseTimecode(strings.TrimSpace(tc), spec, true)
	if err != nil {
		return "", err
	}
	return formatTimecode(h, m, s, f), nil
}

func (t *SmpteTimecodeArbiter) SetWrap(enabled bool) error {
	t.mu.Lock()
	t.wrap = enabled
	t.seq++
	t.mu.Unlock()
	return nil
}

type snapshotPayload struct {
	Rate string `json:"rate"`
	Wrap bool   `json:"wrap"`
	Seq  uint64 `json:"seq"`
}

type snapshotDecoded struct {
	Rate *string `json:"rate"`
	Wrap *bool   `json:"wrap"`
	Seq  *uint64 `json:"seq"`
}

func (t *SmpteTimecodeArbiter) Snapshot() ([]byte, error) {
	t.mu.RLock()
	payload := snapshotPayload{Rate: t.rate, Wrap: t.wrap, Seq: t.seq}
	t.mu.RUnlock()

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

func (t *SmpteTimecodeArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var decoded snapshotDecoded
	if err := json.Unmarshal(data, &decoded); err != nil {
		return ErrBadSnapshot
	}
	if decoded.Rate == nil || decoded.Wrap == nil || decoded.Seq == nil {
		return ErrBadSnapshot
	}
	if _, err := lookupRate(*decoded.Rate); err != nil {
		return ErrBadSnapshot
	}

	t.mu.Lock()
	t.rate = *decoded.Rate
	t.wrap = *decoded.Wrap
	t.seq = *decoded.Seq
	t.mu.Unlock()
	return nil
}

func lookupRate(rate string) (rateSpec, error) {
	switch rate {
	case Rate23976:
		return rateSpec{rate: rate, nominal: 24}, nil
	case Rate24:
		return rateSpec{rate: rate, nominal: 24}, nil
	case Rate25:
		return rateSpec{rate: rate, nominal: 25}, nil
	case Rate2997:
		return rateSpec{rate: rate, nominal: 30}, nil
	case Rate2997DF:
		return rateSpec{rate: rate, nominal: 30, dropFrame: true, dropCount: 2}, nil
	case Rate30:
		return rateSpec{rate: rate, nominal: 30}, nil
	case Rate5994:
		return rateSpec{rate: rate, nominal: 60}, nil
	case Rate5994DF:
		return rateSpec{rate: rate, nominal: 60, dropFrame: true, dropCount: 4}, nil
	default:
		return rateSpec{}, ErrUnsupportedRate
	}
}

func (t *SmpteTimecodeArbiter) specLocked() (rateSpec, error) {
	rate, err := lookupRate(t.rate)
	if err != nil {
		return rateSpec{}, ErrUnsupportedRate
	}
	return rate, nil
}

func parseTimecode(tc string, spec rateSpec, allowShort bool) (int64, int64, int64, int64, error) {
	parts := strings.Split(tc, ":")
	if len(parts) != 4 {
		return 0, 0, 0, 0, ErrInvalidTimecode
	}

	values := [4]int64{}
	for index, part := range parts {
		if len(part) == 0 || len(part) > 2 || (!allowShort && len(part) != 2) {
			return 0, 0, 0, 0, ErrInvalidTimecode
		}
		value, ok := parseDigits(part)
		if !ok {
			return 0, 0, 0, 0, ErrInvalidTimecode
		}
		values[index] = value
	}

	h, m, s, f := values[0], values[1], values[2], values[3]
	if h < 0 || h > 23 || m < 0 || m > 59 || s < 0 || s > 59 || f < 0 || f >= spec.nominal {
		return 0, 0, 0, 0, ErrInvalidTimecode
	}
	if spec.dropFrame && m%10 != 0 && s == 0 && f < spec.dropCount {
		return 0, 0, 0, 0, ErrInvalidTimecode
	}
	return h, m, s, f, nil
}

func parseDigits(part string) (int64, bool) {
	var value int64
	for _, ch := range part {
		if ch < '0' || ch > '9' {
			return 0, false
		}
		value = value*10 + int64(ch-'0')
	}
	return value, true
}

func framesForTimecode(tc string, spec rateSpec) (int64, error) {
	h, m, s, f, err := parseTimecode(tc, spec, false)
	if err != nil {
		return 0, err
	}
	return framesFromFields(h, m, s, f, spec), nil
}

func framesFromFields(h, m, s, f int64, spec rateSpec) int64 {
	totalMinutes := h*60 + m
	frames := ((h*3600+m*60+s)*spec.nominal + f)
	if spec.dropFrame {
		frames -= spec.dropCount * (totalMinutes - totalMinutes/10)
	}
	return frames
}

func normalizeFrame(frame, day int64) int64 {
	frame %= day
	if frame < 0 {
		frame += day
	}
	return frame
}

func dayFrames(spec rateSpec) int64 {
	if spec.rate == Rate25 {
		return int64(60*60) * spec.nominal
	}
	nominalFrames := int64(24*60*60) * spec.nominal
	if !spec.dropFrame {
		return nominalFrames
	}
	// There are 144 ten-minute groups in a day. Every non-tenth minute in
	// each group drops its first frame labels.
	return nominalFrames - spec.dropCount*9*144
}

func timecodeFromFrame(frame int64, spec rateSpec) string {
	if frame == dayFrames(spec)-1 {
		return formatTimecode(23, 59, 59, spec.nominal-1)
	}
	nominalFrame := frame
	if spec.dropFrame {
		groupFrames := int64(10*60)*spec.nominal - spec.dropCount*9
		group := frame / groupFrames
		remainder := frame % groupFrames
		base := group * int64(10*60) * spec.nominal
		firstMinuteFrames := int64(60) * spec.nominal
		if remainder < firstMinuteFrames {
			nominalFrame = base + remainder
		} else {
			adjusted := remainder - firstMinuteFrames
			perMinute := int64(60)*spec.nominal - spec.dropCount
			minute := 1 + adjusted/perMinute
			withinMinute := adjusted % perMinute
			nominalFrame = base + spec.dropCount + minute*int64(60)*spec.nominal + withinMinute
		}
	}

	h := nominalFrame / (int64(60*60) * spec.nominal)
	nominalFrame %= int64(60*60) * spec.nominal
	m := nominalFrame / (int64(60) * spec.nominal)
	nominalFrame %= int64(60) * spec.nominal
	s := nominalFrame / spec.nominal
	f := nominalFrame % spec.nominal
	return formatTimecode(h, m, s, f)
}

func formatTimecode(h, m, s, f int64) string {
	return fmt.Sprintf("%02d:%02d:%02d:%02d", h, m, s, f)
}
