package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrBlankWindowID     = errors.New("window id is required")
	ErrInvalidWindow     = errors.New("window interval is invalid")
	ErrWindowExists      = errors.New("window already exists")
	ErrWindowNotFound    = errors.New("window not found")
	ErrWindowLimit       = errors.New("window limit reached")
	ErrBlankRequestID    = errors.New("request id is required")
	ErrInvalidTime       = errors.New("timestamp is invalid")
	ErrInvalidScope      = errors.New("scope is invalid")
	ErrScopeLimit        = errors.New("scope entry limit reached")
	ErrInvalidUntil      = errors.New("exception expiry is invalid")
	ErrExceptionNotFound = errors.New("exception not found")
	ErrExceptionLimit    = errors.New("exception limit reached")
	ErrBadSnapshot       = errors.New("invalid freeze snapshot")
)

// Limits bounds the calendar tables.
type Limits struct {
	MaxWindows    int `json:"max_windows"`
	MaxExceptions int `json:"max_exceptions"`
	MaxScopeKinds int `json:"max_scope_kinds"`
}

// Scope narrows a freeze window to an environment, a service and change kinds.
type Scope struct {
	Env     string   `json:"env"`
	Service string   `json:"service"`
	Kinds   []string `json:"kinds"`
}

// Window is one freeze window over a half-open interval.
type Window struct {
	ID     string `json:"id"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Reason string `json:"reason"`
	Scope  Scope  `json:"scope"`
}

// Request is one change request that wants to be released.
type Request struct {
	ID      string `json:"id"`
	Env     string `json:"env"`
	Service string `json:"service"`
	Kind    string `json:"kind"`
}

// Verdict is the release decision of one request at one point in time.
type Verdict struct {
	Allowed     bool   `json:"allowed"`
	WindowID    string `json:"window_id"`
	ExceptionID string `json:"exception_id"`
	Reason      string `json:"reason"`
}

// Exception is a time bounded exemption bound to one request.
type Exception struct {
	ID      string  `json:"id"`
	Request Request `json:"request"`
	Until   int64   `json:"until"`
	Revoked bool    `json:"revoked"`
}

// Stats summarises the calendar.
type Stats struct {
	Windows    int `json:"windows"`
	Exceptions int `json:"exceptions"`
	Revoked    int `json:"revoked"`
}

// ChangeFreezeCalendar decides whether change requests may proceed.
type ChangeFreezeCalendar struct {
	limits Limits

	mu            sync.RWMutex
	windows       map[string]Window
	exceptions    map[string]Exception
	defaultScope  Scope
	nextException int64
}

func NewChangeFreezeCalendar(limits Limits) *ChangeFreezeCalendar {
	return &ChangeFreezeCalendar{
		limits:     limits,
		windows:    make(map[string]Window),
		exceptions: make(map[string]Exception),
	}
}

var validEnvs = map[string]bool{"dev": true, "staging": true, "prod": true}
var validKinds = map[string]bool{"deploy": true, "config": true, "infra": true}

func validateScope(scope Scope, maxKinds int) error {
	if scope.Env != "" && !validEnvs[scope.Env] {
		return ErrInvalidScope
	}
	if maxKinds > 0 && len(scope.Kinds) > maxKinds {
		return ErrScopeLimit
	}
	for _, kind := range scope.Kinds {
		if !validKinds[kind] {
			return ErrInvalidScope
		}
	}
	return nil
}

func validateWindow(w Window, limits Limits) error {
	if strings.TrimSpace(w.ID) == "" {
		return ErrBlankWindowID
	}
	if w.Start < 0 || w.End <= w.Start {
		return ErrInvalidWindow
	}
	return validateScope(w.Scope, limits.MaxScopeKinds)
}

func scopeMatches(scope Scope, req Request) bool {
	if scope.Env != "" && scope.Env != req.Env {
		return false
	}
	if scope.Service != "" && scope.Service != req.Service {
		return false
	}
	if len(scope.Kinds) > 0 {
		found := false
		for _, kind := range scope.Kinds {
			if kind == req.Kind {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func sameRequest(a, b Request) bool {
	return a.ID == b.ID && a.Env == b.Env && a.Service == b.Service && a.Kind == b.Kind
}

func isEmptyScope(scope Scope) bool {
	return scope.Env == "" && scope.Service == "" && len(scope.Kinds) == 0
}

func (c *ChangeFreezeCalendar) AddWindow(w Window) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := validateWindow(w, c.limits); err != nil {
		return err
	}
	if _, ok := c.windows[w.ID]; ok {
		return ErrWindowExists
	}
	if c.limits.MaxWindows > 0 && len(c.windows) >= c.limits.MaxWindows {
		return ErrWindowLimit
	}
	if isEmptyScope(w.Scope) {
		w.Scope = cloneScope(c.defaultScope)
	} else {
		w.Scope = cloneScope(w.Scope)
	}
	c.windows[w.ID] = w
	return nil
}

func (c *ChangeFreezeCalendar) RemoveWindow(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.windows[id]; !ok {
		return ErrWindowNotFound
	}
	delete(c.windows, id)
	return nil
}

func (c *ChangeFreezeCalendar) Check(req Request, at int64) (Verdict, error) {
	if strings.TrimSpace(req.ID) == "" {
		return Verdict{}, ErrBlankRequestID
	}
	if at < 0 {
		return Verdict{}, ErrInvalidTime
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	var hit *Window
	for _, w := range c.sortedWindowsLocked() {
		if at >= w.Start && at < w.End && scopeMatches(w.Scope, req) {
			w := w
			hit = &w
			break
		}
	}
	if hit == nil {
		return Verdict{Allowed: true}, nil
	}
	for _, exc := range c.exceptions {
		if exc.Revoked || exc.Until <= at {
			continue
		}
		if sameRequest(exc.Request, req) {
			return Verdict{Allowed: true, ExceptionID: exc.ID}, nil
		}
	}
	return Verdict{Allowed: false, WindowID: hit.ID, Reason: hit.Reason}, nil
}

func (c *ChangeFreezeCalendar) Grant(req Request, until int64) (Exception, error) {
	if strings.TrimSpace(req.ID) == "" {
		return Exception{}, ErrBlankRequestID
	}
	if until <= 0 {
		return Exception{}, ErrInvalidUntil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, exc := range c.exceptions {
		if !exc.Revoked && sameRequest(exc.Request, req) {
			return exc, nil
		}
	}
	if c.limits.MaxExceptions > 0 && len(c.exceptions) >= c.limits.MaxExceptions {
		return Exception{}, ErrExceptionLimit
	}
	c.nextException++
	exc := Exception{
		ID:      fmt.Sprintf("exc-%d", c.nextException),
		Request: req,
		Until:   until,
	}
	c.exceptions[exc.ID] = exc
	return exc, nil
}

func (c *ChangeFreezeCalendar) Revoke(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	exc, ok := c.exceptions[id]
	if !ok {
		return ErrExceptionNotFound
	}
	if !exc.Revoked {
		exc.Revoked = true
		c.exceptions[id] = exc
	}
	return nil
}

func (c *ChangeFreezeCalendar) Windows(from, to int64) ([]Window, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []Window
	if from > to {
		return out, nil
	}
	for _, w := range c.sortedWindowsLocked() {
		if w.Start < to && w.End > from {
			out = append(out, cloneWindow(w))
		}
	}
	return out, nil
}

func (c *ChangeFreezeCalendar) SetScope(scope Scope) error {
	if err := validateScope(scope, c.limits.MaxScopeKinds); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.defaultScope = cloneScope(scope)
	return nil
}

func (c *ChangeFreezeCalendar) Stats() Stats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	stats := Stats{Windows: len(c.windows)}
	for _, exc := range c.exceptions {
		if exc.Revoked {
			stats.Revoked++
		} else {
			stats.Exceptions++
		}
	}
	return stats
}

func (c *ChangeFreezeCalendar) Exceptions() []Exception {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Exception, 0, len(c.exceptions))
	for _, exc := range c.exceptions {
		out = append(out, exc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type snapshot struct {
	Windows       []Window    `json:"windows"`
	DefaultScope  Scope       `json:"default_scope"`
	Exceptions    []Exception `json:"exceptions"`
	NextException int64       `json:"next_exception"`
}

func (c *ChangeFreezeCalendar) Snapshot() ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snap := snapshot{
		Windows:       make([]Window, 0, len(c.windows)),
		DefaultScope:  cloneScope(c.defaultScope),
		Exceptions:    make([]Exception, 0, len(c.exceptions)),
		NextException: c.nextException,
	}
	for _, w := range c.sortedWindowsLocked() {
		snap.Windows = append(snap.Windows, cloneWindow(w))
	}
	for _, exc := range c.exceptions {
		snap.Exceptions = append(snap.Exceptions, exc)
	}
	sort.Slice(snap.Exceptions, func(i, j int) bool { return snap.Exceptions[i].ID < snap.Exceptions[j].ID })
	return json.Marshal(snap)
}

func (c *ChangeFreezeCalendar) Restore(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	windows := make(map[string]Window, len(snap.Windows))
	for _, w := range snap.Windows {
		if err := validateWindow(w, c.limits); err != nil {
			return ErrBadSnapshot
		}
		if _, ok := windows[w.ID]; ok {
			return ErrBadSnapshot
		}
		windows[w.ID] = cloneWindow(w)
	}
	if c.limits.MaxWindows > 0 && len(windows) > c.limits.MaxWindows {
		return ErrBadSnapshot
	}
	if err := validateScope(snap.DefaultScope, c.limits.MaxScopeKinds); err != nil {
		return ErrBadSnapshot
	}
	exceptions := make(map[string]Exception, len(snap.Exceptions))
	for _, exc := range snap.Exceptions {
		if strings.TrimSpace(exc.ID) == "" || strings.TrimSpace(exc.Request.ID) == "" || exc.Until <= 0 {
			return ErrBadSnapshot
		}
		if _, ok := exceptions[exc.ID]; ok {
			return ErrBadSnapshot
		}
		exceptions[exc.ID] = exc
	}
	if c.limits.MaxExceptions > 0 && len(exceptions) > c.limits.MaxExceptions {
		return ErrBadSnapshot
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.windows = windows
	c.exceptions = exceptions
	c.defaultScope = cloneScope(snap.DefaultScope)
	c.nextException = snap.NextException
	return nil
}

func (c *ChangeFreezeCalendar) sortedWindowsLocked() []Window {
	out := make([]Window, 0, len(c.windows))
	for _, w := range c.windows {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func cloneScope(scope Scope) Scope {
	out := scope
	if scope.Kinds != nil {
		out.Kinds = append([]string(nil), scope.Kinds...)
	}
	return out
}

func cloneWindow(w Window) Window {
	w.Scope = cloneScope(w.Scope)
	return w
}
