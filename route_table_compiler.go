package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

const (
	SegmentStatic   = "static"
	SegmentParam    = "param"
	SegmentWildcard = "wildcard"
)

var (
	ErrBlankHost        = errors.New("host is required")
	ErrBlankMethod      = errors.New("method is required")
	ErrBlankPattern     = errors.New("path pattern is required")
	ErrInvalidPattern   = errors.New("path pattern must start with /")
	ErrDuplicateParam   = errors.New("duplicate parameter name in pattern")
	ErrRouteLimit       = errors.New("route limit reached")
	ErrSegmentLimit     = errors.New("path segment limit reached")
	ErrWildcardPosition = errors.New("wildcard must be the last segment")
	ErrAmbiguousRoute   = errors.New("ambiguous route pattern")
	ErrRouteNotFound    = errors.New("route not found")
	ErrNotCompiled      = errors.New("route table is not compiled")
	ErrNoMatch          = errors.New("no matching route")
)

type RouteLimits struct {
	MaxRoutes          int
	MaxPatternSegments int
}

type RouteSpec struct {
	Host    string `json:"host"`
	Method  string `json:"method"`
	Pattern string `json:"pattern"`
	Handler string `json:"handler"`
}

type RouteMatch struct {
	Template string            `json:"template"`
	Handler  string            `json:"handler"`
	Params   map[string]string `json:"params"`
}

type RouteConflict struct {
	Host   string `json:"host"`
	Method string `json:"method"`
	First  string `json:"first"`
	Second string `json:"second"`
}

type CompileStats struct {
	Version  int64 `json:"version"`
	Routes   int   `json:"routes"`
	Static   int   `json:"static"`
	Param    int   `json:"param"`
	Wildcard int   `json:"wildcard"`
}

type RouteTableCompiler struct {
	mu        sync.RWMutex
	limits    RouteLimits
	specs     map[string]RouteSpec
	conflicts []RouteConflict
	stats     CompileStats
}

func NewRouteTableCompiler(limits RouteLimits) *RouteTableCompiler {
	return &RouteTableCompiler{limits: limits}
}

func (c *RouteTableCompiler) Register(spec RouteSpec) error {
	return errNotImplemented
}

func (c *RouteTableCompiler) Remove(host, method, pattern string) error {
	return errNotImplemented
}

func (c *RouteTableCompiler) Compile() (CompileStats, error) {
	return CompileStats{}, errNotImplemented
}

func (c *RouteTableCompiler) Match(host, method, path string) (RouteMatch, error) {
	return RouteMatch{}, errNotImplemented
}

func (c *RouteTableCompiler) Routes() []RouteSpec {
	return nil
}

func (c *RouteTableCompiler) Lookup(host, method, pattern string) (RouteSpec, bool) {
	return RouteSpec{}, false
}

func (c *RouteTableCompiler) Version() int64 {
	return 0
}

func (c *RouteTableCompiler) Conflicts() []RouteConflict {
	return nil
}

func (c *RouteTableCompiler) Stats() CompileStats {
	return CompileStats{}
}

func (c *RouteTableCompiler) Reset() error {
	return errNotImplemented
}
