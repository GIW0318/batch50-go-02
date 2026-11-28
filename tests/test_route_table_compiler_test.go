package task

import (
	"errors"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch50-go-app-server2-03"
)

const routeHost = "api.example.com"

func routeLimits() impl.RouteLimits {
	return impl.RouteLimits{MaxRoutes: 8, MaxPatternSegments: 6}
}

func routeSpec(method, pattern, handler string) impl.RouteSpec {
	return impl.RouteSpec{Host: routeHost, Method: method, Pattern: pattern, Handler: handler}
}

func compiledTable(t *testing.T, limits impl.RouteLimits, specs ...impl.RouteSpec) *impl.RouteTableCompiler {
	t.Helper()
	compiler := impl.NewRouteTableCompiler(limits)
	for _, spec := range specs {
		if err := compiler.Register(spec); err != nil {
			t.Fatalf("Register(%q) failed: %v", spec.Pattern, err)
		}
	}
	if _, err := compiler.Compile(); err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	return compiler
}

func TestRegisterRejectsBlankFields(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())

	cases := []struct {
		spec impl.RouteSpec
		want error
	}{
		{impl.RouteSpec{Host: "  ", Method: "GET", Pattern: "/orders", Handler: "h1"}, impl.ErrBlankHost},
		{impl.RouteSpec{Host: routeHost, Method: "", Pattern: "/orders", Handler: "h1"}, impl.ErrBlankMethod},
		{impl.RouteSpec{Host: routeHost, Method: "GET", Pattern: "   ", Handler: "h1"}, impl.ErrBlankPattern},
	}
	for _, tc := range cases {
		if err := compiler.Register(tc.spec); !errors.Is(err, tc.want) {
			t.Fatalf("Register(%+v) error = %v, want %v", tc.spec, err, tc.want)
		}
	}
	if got := len(compiler.Routes()); got != 0 {
		t.Fatalf("Routes length after rejected registrations = %d, want 0", got)
	}
}

func TestRegisterRejectsInvalidPatternAndDuplicateParam(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())

	if err := compiler.Register(routeSpec("GET", "orders/{id}", "h1")); !errors.Is(err, impl.ErrInvalidPattern) {
		t.Fatalf("pattern without leading slash error = %v, want ErrInvalidPattern", err)
	}
	if err := compiler.Register(routeSpec("GET", "/orders/{id}/{id}", "h1")); !errors.Is(err, impl.ErrDuplicateParam) {
		t.Fatalf("duplicate param error = %v, want ErrDuplicateParam", err)
	}
}

func TestRegisterDuplicateTemplateIdempotent(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())

	if err := compiler.Register(routeSpec("GET", "/orders/{id}", "handler-first")); err != nil {
		t.Fatalf("first Register failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/orders/{id}", "handler-second")); err != nil {
		t.Fatalf("duplicate Register failed: %v", err)
	}
	if got := len(compiler.Routes()); got != 1 {
		t.Fatalf("Routes length = %d, want 1", got)
	}
	stored, ok := compiler.Lookup(routeHost, "GET", "/orders/{id}")
	if !ok {
		t.Fatal("Lookup did not find the registered template")
	}
	if stored.Handler != "handler-first" {
		t.Fatalf("handler = %q, want the first registration handler-first", stored.Handler)
	}
}

func TestRegisterEnforcesRouteLimit(t *testing.T) {
	limits := routeLimits()
	limits.MaxRoutes = 2
	compiler := impl.NewRouteTableCompiler(limits)

	if err := compiler.Register(routeSpec("GET", "/orders", "h-orders")); err != nil {
		t.Fatalf("Register /orders failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/users", "h-users")); err != nil {
		t.Fatalf("Register /users failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/health", "h-health")); !errors.Is(err, impl.ErrRouteLimit) {
		t.Fatalf("third route error = %v, want ErrRouteLimit", err)
	}
	if got := len(compiler.Routes()); got != 2 {
		t.Fatalf("Routes length after rejected route = %d, want 2", got)
	}
}

func TestRegisterEnforcesSegmentLimit(t *testing.T) {
	limits := routeLimits()
	limits.MaxPatternSegments = 3
	compiler := impl.NewRouteTableCompiler(limits)

	if err := compiler.Register(routeSpec("GET", "/a/b/c", "h-abc")); err != nil {
		t.Fatalf("Register within segment limit failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/a/b/c/d", "h-abcd")); !errors.Is(err, impl.ErrSegmentLimit) {
		t.Fatalf("over-long pattern error = %v, want ErrSegmentLimit", err)
	}
	if got := len(compiler.Routes()); got != 1 {
		t.Fatalf("Routes length = %d, want 1", got)
	}
}

func TestCompileBuildsTableAndVersion(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())
	if err := compiler.Register(routeSpec("GET", "/health", "h-health")); err != nil {
		t.Fatalf("Register /health failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/users/{id}", "h-user")); err != nil {
		t.Fatalf("Register /users/{id} failed: %v", err)
	}

	stats, err := compiler.Compile()
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if stats.Version != 1 {
		t.Fatalf("stats version = %d, want 1", stats.Version)
	}
	if stats.Routes != 2 || stats.Static != 1 || stats.Param != 1 || stats.Wildcard != 0 {
		t.Fatalf("stats = %+v, want 2 routes with 1 static and 1 param", stats)
	}
	if got := compiler.Version(); got != 1 {
		t.Fatalf("Version = %d, want 1", got)
	}
	if got := compiler.Stats(); got.Routes != 2 || got.Version != 1 {
		t.Fatalf("Stats() = %+v, want the compiled stats", got)
	}
	if got := len(compiler.Routes()); got != 2 {
		t.Fatalf("Routes length = %d, want 2", got)
	}
}

func TestMatchExtractsParams(t *testing.T) {
	compiler := compiledTable(t, routeLimits(), routeSpec("GET", "/users/{id}/files/{file}", "h-file"))

	match, err := compiler.Match(routeHost, "GET", "/users/42/files/report.txt")
	if err != nil {
		t.Fatalf("Match failed: %v", err)
	}
	if match.Template != "/users/{id}/files/{file}" || match.Handler != "h-file" {
		t.Fatalf("match = %+v, want template and handler", match)
	}
	if len(match.Params) != 2 {
		t.Fatalf("params = %v, want 2 entries", match.Params)
	}
	if match.Params["id"] != "42" {
		t.Fatalf("param id = %q, want 42", match.Params["id"])
	}
	if match.Params["file"] != "report.txt" {
		t.Fatalf("param file = %q, want report.txt", match.Params["file"])
	}
}

func TestMatchTrailingWildcard(t *testing.T) {
	compiler := compiledTable(t, routeLimits(), routeSpec("GET", "/assets/*", "h-assets"))

	match, err := compiler.Match(routeHost, "GET", "/assets/css/app.css")
	if err != nil {
		t.Fatalf("Match wildcard failed: %v", err)
	}
	if match.Template != "/assets/*" || match.Handler != "h-assets" {
		t.Fatalf("match = %+v, want the wildcard template", match)
	}
	if match.Params["path"] != "css/app.css" {
		t.Fatalf("wildcard value = %q, want css/app.css", match.Params["path"])
	}
}

func TestMatchUnknownRoute(t *testing.T) {
	compiler := compiledTable(t, routeLimits(), routeSpec("GET", "/health", "h-health"))

	cases := []struct {
		host, method, path string
	}{
		{"other.example.com", "GET", "/health"},
		{routeHost, "POST", "/health"},
		{routeHost, "GET", "/missing"},
	}
	for _, tc := range cases {
		if _, err := compiler.Match(tc.host, tc.method, tc.path); !errors.Is(err, impl.ErrNoMatch) {
			t.Fatalf("Match(%q,%q,%q) error = %v, want ErrNoMatch", tc.host, tc.method, tc.path, err)
		}
	}
}

func TestMatchRequiresCompile(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())
	if err := compiler.Register(routeSpec("GET", "/health", "h-health")); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if _, err := compiler.Match(routeHost, "GET", "/health"); !errors.Is(err, impl.ErrNotCompiled) {
		t.Fatalf("Match before Compile error = %v, want ErrNotCompiled", err)
	}
	if got := compiler.Version(); got != 0 {
		t.Fatalf("Version before Compile = %d, want 0", got)
	}
}

func TestCompileReportsAmbiguousTemplates(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())
	if err := compiler.Register(routeSpec("GET", "/users/{id}", "h-by-id")); err != nil {
		t.Fatalf("Register /users/{id} failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/users/{name}", "h-by-name")); err != nil {
		t.Fatalf("Register /users/{name} failed: %v", err)
	}

	if _, err := compiler.Compile(); !errors.Is(err, impl.ErrAmbiguousRoute) {
		t.Fatalf("Compile ambiguous error = %v, want ErrAmbiguousRoute", err)
	}
	conflicts := compiler.Conflicts()
	if len(conflicts) != 1 {
		t.Fatalf("Conflicts length = %d, want 1", len(conflicts))
	}
	conflict := conflicts[0]
	if conflict.Host != routeHost || conflict.Method != "GET" {
		t.Fatalf("conflict host/method = %q/%q, want %q/GET", conflict.Host, conflict.Method, routeHost)
	}
	pair := []string{conflict.First, conflict.Second}
	sort.Strings(pair)
	if pair[0] != "/users/{id}" || pair[1] != "/users/{name}" {
		t.Fatalf("conflict templates = %v, want the two registered templates", pair)
	}
	if got := compiler.Version(); got != 0 {
		t.Fatalf("Version after failed Compile = %d, want 0", got)
	}
}

func TestFailedCompileKeepsOldTable(t *testing.T) {
	compiler := compiledTable(t, routeLimits(), routeSpec("GET", "/health", "h-health"))
	if err := compiler.Register(routeSpec("GET", "/users/{id}", "h-by-id")); err != nil {
		t.Fatalf("Register /users/{id} failed: %v", err)
	}
	if err := compiler.Register(routeSpec("GET", "/users/{name}", "h-by-name")); err != nil {
		t.Fatalf("Register /users/{name} failed: %v", err)
	}
	if _, err := compiler.Compile(); !errors.Is(err, impl.ErrAmbiguousRoute) {
		t.Fatalf("Compile error = %v, want ErrAmbiguousRoute", err)
	}
	match, err := compiler.Match(routeHost, "GET", "/health")
	if err != nil {
		t.Fatalf("Match after failed Compile failed: %v", err)
	}
	if match.Handler != "h-health" {
		t.Fatalf("handler after failed Compile = %q, want h-health", match.Handler)
	}
	if got := compiler.Version(); got != 1 {
		t.Fatalf("Version after failed Compile = %d, want 1", got)
	}
}

func TestRemoveDropsRoute(t *testing.T) {
	compiler := compiledTable(t, routeLimits(), routeSpec("GET", "/health", "h-health"))

	if err := compiler.Remove(routeHost, "GET", "/health"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if err := compiler.Remove(routeHost, "GET", "/health"); !errors.Is(err, impl.ErrRouteNotFound) {
		t.Fatalf("second Remove error = %v, want ErrRouteNotFound", err)
	}
	if _, err := compiler.Compile(); err != nil {
		t.Fatalf("Compile after Remove failed: %v", err)
	}
	if _, err := compiler.Match(routeHost, "GET", "/health"); !errors.Is(err, impl.ErrNoMatch) {
		t.Fatalf("Match after Remove error = %v, want ErrNoMatch", err)
	}
}

func TestLookupFindsRegisteredTemplate(t *testing.T) {
	compiler := impl.NewRouteTableCompiler(routeLimits())
	if err := compiler.Register(routeSpec("POST", "/orders/{id}", "h-order")); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	found, ok := compiler.Lookup(routeHost, "POST", "/orders/{id}")
	if !ok {
		t.Fatal("Lookup did not find the registered template")
	}
	if found.Handler != "h-order" || found.Method != "POST" {
		t.Fatalf("lookup result = %+v, want the registered handler", found)
	}
	if _, ok := compiler.Lookup(routeHost, "POST", "/orders/{orderID}"); ok {
		t.Fatal("Lookup matched a template that was never registered")
	}
}

func TestConcurrentMatchDuringRecompile(t *testing.T) {
	compiler := compiledTable(t, routeLimits(), routeSpec("GET", "/health", "h-health"))

	const readers = 8
	const rounds = 40
	var wg sync.WaitGroup
	errs := make(chan error, readers)
	start := make(chan struct{})

	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for round := 0; round < rounds; round++ {
				match, err := compiler.Match(routeHost, "GET", "/health")
				if err != nil {
					errs <- err
					return
				}
				if match.Handler != "h-health" {
					errs <- errors.New("unexpected handler while recompiling")
					return
				}
			}
		}()
	}

	close(start)
	for i := 0; i < 30; i++ {
		if _, err := compiler.Compile(); err != nil {
			t.Fatalf("Compile round %d failed: %v", i, err)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Match failed: %v", err)
	}
	if got := compiler.Version(); got < 31 {
		t.Fatalf("Version = %d, want at least 31 after repeated compiles", got)
	}
}
