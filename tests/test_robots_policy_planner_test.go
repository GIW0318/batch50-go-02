package task

import (
	"errors"
	"strings"
	"testing"
	"time"

	impl "gsb/batch50-go-data-crawl-01"
)

var policyClock = time.Date(2026, 11, 27, 2, 0, 0, 0, time.UTC)

const portalRobots = `# portal policy
user-agent: *
disallow: /private
sitemap: https://portal.example/sitemap.xml

User-agent: CrawlerX
Disallow: /tmp
Allow: /tmp/open
Crawl-delay: 0.5

User-agent: Depth
Allow: /p
Disallow: /p/q

User-agent: Wild
Disallow: /*/cart

User-agent: Quiet
Disallow: /noise
`

func policyConfig() impl.Config {
	return impl.Config{
		Budget:       impl.Budget{MaxGroups: 8, MaxRules: 32, MaxRuleLength: 120},
		DefaultDelay: 2 * time.Second,
		TTL:          time.Hour,
	}
}

func loadedPlanner(t *testing.T, host, body string) *impl.RobotsPolicyPlanner {
	t.Helper()
	p := impl.NewRobotsPolicyPlanner(policyConfig())
	p.SetNow(policyClock)
	if err := p.Load(host, body); err != nil {
		t.Fatalf("Load(%q) failed: %v", host, err)
	}
	return p
}

func TestLoadRejectsBlankHost(t *testing.T) {
	p := impl.NewRobotsPolicyPlanner(policyConfig())
	if err := p.Load("   ", portalRobots); !errors.Is(err, impl.ErrBlankHost) {
		t.Fatalf("blank host error = %v, want ErrBlankHost", err)
	}
	if err := p.Load("", portalRobots); !errors.Is(err, impl.ErrBlankHost) {
		t.Fatalf("empty host error = %v, want ErrBlankHost", err)
	}
}

func TestLoadRejectsOverlongRulePattern(t *testing.T) {
	p := impl.NewRobotsPolicyPlanner(policyConfig())
	body := "User-agent: *\nDisallow: /" + strings.Repeat("x", 140) + "\n"
	if err := p.Load("long.example", body); !errors.Is(err, impl.ErrRuleTooLong) {
		t.Fatalf("overlong rule error = %v, want ErrRuleTooLong", err)
	}
}

func TestLoadEnforcesGroupLimitAndKeepsOldPolicy(t *testing.T) {
	p := impl.NewRobotsPolicyPlanner(impl.Config{
		Budget:       impl.Budget{MaxGroups: 2, MaxRules: 32, MaxRuleLength: 120},
		DefaultDelay: time.Second,
		TTL:          time.Hour,
	})
	p.SetNow(policyClock)
	if err := p.Load("limit.example", "User-agent: *\nDisallow: /private\n"); err != nil {
		t.Fatalf("first Load failed: %v", err)
	}

	over := "User-agent: A\nDisallow: /a\n\nUser-agent: B\nDisallow: /b\n\nUser-agent: C\nDisallow: /c\n"
	if err := p.Load("limit.example", over); !errors.Is(err, impl.ErrGroupLimit) {
		t.Fatalf("third group error = %v, want ErrGroupLimit", err)
	}
	allowed, err := p.Allows("*", "/private/x")
	if err != nil {
		t.Fatalf("Allows after rejected Load failed: %v", err)
	}
	if allowed {
		t.Fatal("rejected Load replaced the previously loaded policy")
	}
}

func TestGroupPicksMostSpecificAgentPrefix(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	group, err := p.Group("CrawlerX/2.1")
	if err != nil {
		t.Fatalf("Group failed: %v", err)
	}
	if group.Agent != "crawlerx" {
		t.Fatalf("matched agent = %q, want crawlerx", group.Agent)
	}
	if group.RuleCount != 2 {
		t.Fatalf("rule count = %d, want 2", group.RuleCount)
	}
	if group.CrawlDelay != 500*time.Millisecond {
		t.Fatalf("group delay = %v, want 500ms", group.CrawlDelay)
	}
}

func TestGroupFallsBackToStarGroup(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	group, err := p.Group("MysteryBot/9.9")
	if err != nil {
		t.Fatalf("Group for unlisted agent failed: %v", err)
	}
	if group.Agent != "*" {
		t.Fatalf("fallback agent = %q, want *", group.Agent)
	}
	if group.RuleCount != 1 {
		t.Fatalf("fallback rule count = %d, want 1", group.RuleCount)
	}
}

func TestAllowsPrefersLongestPattern(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	allowed, err := p.Allows("CrawlerX/2.1", "/tmp/open/file")
	if err != nil {
		t.Fatalf("Allows for allow-longer case failed: %v", err)
	}
	if !allowed {
		t.Fatal("/tmp/open/file should be allowed by the longer Allow rule")
	}

	allowed, err = p.Allows("CrawlerX/2.1", "/tmp/closed")
	if err != nil {
		t.Fatalf("Allows for deny-longer case failed: %v", err)
	}
	if allowed {
		t.Fatal("/tmp/closed should be denied by the shorter Disallow rule")
	}

	allowed, err = p.Allows("Depth/1.0", "/p/q/r")
	if err != nil {
		t.Fatalf("Allows for depth deny case failed: %v", err)
	}
	if allowed {
		t.Fatal("/p/q/r should be denied because /p/q is longer than /p")
	}

	allowed, err = p.Allows("Depth/1.0", "/p/z")
	if err != nil {
		t.Fatalf("Allows for depth allow case failed: %v", err)
	}
	if !allowed {
		t.Fatal("/p/z should be allowed by the shorter Allow rule")
	}
}

func TestAllowsWildcardMatchesAnyRun(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	allowed, err := p.Allows("Wild/1.0", "/shop/cart")
	if err != nil {
		t.Fatalf("Allows for wildcard hit failed: %v", err)
	}
	if allowed {
		t.Fatal("/shop/cart should be denied by /*/cart")
	}

	allowed, err = p.Allows("Wild/1.0", "/shop/cartx")
	if err != nil {
		t.Fatalf("Allows for wildcard miss failed: %v", err)
	}
	if !allowed {
		t.Fatal("/shop/cartx should be allowed because /*/cart does not match")
	}
}

func TestExplainReportsLongestMatch(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	rule, err := p.Explain("CrawlerX/2.1", "/tmp/open/file")
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if rule.Agent != "crawlerx" || rule.Pattern != "/tmp/open" {
		t.Fatalf("explain rule = %+v, want agent crawlerx and pattern /tmp/open", rule)
	}
	if !rule.Allow || rule.Reason != impl.ReasonLongestMatch {
		t.Fatalf("explain verdict = %+v, want allow with longest_match", rule)
	}
}

func TestCrawlDelayUsesMatchedGroup(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	delay, err := p.CrawlDelay("CrawlerX/2.1")
	if err != nil {
		t.Fatalf("CrawlDelay failed: %v", err)
	}
	if delay != 500*time.Millisecond {
		t.Fatalf("crawl delay = %v, want 500ms", delay)
	}
}

func TestCrawlDelayFallsBackToDefault(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	delay, err := p.CrawlDelay("Quiet/1.0")
	if err != nil {
		t.Fatalf("CrawlDelay for group without delay failed: %v", err)
	}
	if delay != 2*time.Second {
		t.Fatalf("crawl delay = %v, want the 2s default", delay)
	}
}

func TestSetDefaultDelayRejectsNegative(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)

	if err := p.SetDefaultDelay(-time.Second); !errors.Is(err, impl.ErrInvalidDelay) {
		t.Fatalf("negative delay error = %v, want ErrInvalidDelay", err)
	}
	if err := p.SetDefaultDelay(3 * time.Second); err != nil {
		t.Fatalf("valid SetDefaultDelay failed: %v", err)
	}
	delay, err := p.CrawlDelay("Quiet/1.0")
	if err != nil {
		t.Fatalf("CrawlDelay after SetDefaultDelay failed: %v", err)
	}
	if delay != 3*time.Second {
		t.Fatalf("crawl delay = %v, want 3s", delay)
	}
}

func TestSitemapsDedupedAndSorted(t *testing.T) {
	p := impl.NewRobotsPolicyPlanner(policyConfig())
	p.SetNow(policyClock)
	first := "User-agent: *\ndisallow: /a\nsitemap: https://portal.example/sitemap.xml\nSitemap: https://portal.example/news.xml\n"
	second := "User-agent: *\nDisallow: /b\nSitemap: https://portal.example/sitemap.xml\nSitemap: https://b.example/sitemap.xml\n"
	if err := p.Load("portal.example", first); err != nil {
		t.Fatalf("Load first host failed: %v", err)
	}
	if err := p.Load("b.example", second); err != nil {
		t.Fatalf("Load second host failed: %v", err)
	}

	got := p.Sitemaps()
	want := []string{
		"https://b.example/sitemap.xml",
		"https://portal.example/news.xml",
		"https://portal.example/sitemap.xml",
	}
	if len(got) != len(want) {
		t.Fatalf("sitemaps = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sitemaps = %v, want %v", got, want)
		}
	}
}

func TestExpireDropsStaleHost(t *testing.T) {
	p := impl.NewRobotsPolicyPlanner(policyConfig())
	p.SetNow(policyClock)
	if err := p.Load("stale.example", "User-agent: *\nDisallow: /old\n"); err != nil {
		t.Fatalf("Load stale host failed: %v", err)
	}
	p.SetNow(policyClock.Add(2 * time.Hour))
	if err := p.Load("fresh.example", "User-agent: *\nDisallow: /new\n"); err != nil {
		t.Fatalf("Load fresh host failed: %v", err)
	}

	if dropped := p.Expire(policyClock.Add(2 * time.Hour)); dropped != 1 {
		t.Fatalf("Expire returned %d, want 1", dropped)
	}
	if err := p.SelectHost("stale.example"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("SelectHost for expired host error = %v, want ErrHostNotFound", err)
	}
	allowed, err := p.Allows("*", "/anything")
	if err != nil {
		t.Fatalf("Allows for fresh host failed: %v", err)
	}
	if !allowed {
		t.Fatal("fresh host should still allow /anything")
	}
}

func TestLoadParseFailureDeniesAllWithReason(t *testing.T) {
	p := loadedPlanner(t, "broken.example", "User-agent: *\nDisallow: /still\n")
	if err := p.Load("broken.example", "Disallow: /orphan\nUser-agent: *\nDisallow: /x\n"); !errors.Is(err, impl.ErrParseFailed) {
		t.Fatalf("rule before group error = %v, want ErrParseFailed", err)
	}
	allowed, err := p.Allows("*", "/x")
	if !errors.Is(err, impl.ErrPolicyDenied) {
		t.Fatalf("Allows after parse failure error = %v, want ErrPolicyDenied", err)
	}
	if allowed {
		t.Fatal("Allows after parse failure must deny every path")
	}
	rule, err := p.Explain("*", "/x")
	if err != nil {
		t.Fatalf("Explain after parse failure failed: %v", err)
	}
	if rule.Reason != impl.ReasonParseFailed {
		t.Fatalf("explain reason = %q, want %q", rule.Reason, impl.ReasonParseFailed)
	}
	if err := p.Load("broken.example", "User-agent: *\nCrawl-delay: soon\n"); !errors.Is(err, impl.ErrParseFailed) {
		t.Fatalf("bad crawl delay error = %v, want ErrParseFailed", err)
	}
}

func TestSnapshotRestoreKeepsPoliciesAndRejectsCorrupt(t *testing.T) {
	p := loadedPlanner(t, "portal.example", portalRobots)
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}

	restored := impl.NewRobotsPolicyPlanner(policyConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	allowed, err := restored.Allows("CrawlerX/2.1", "/tmp/closed")
	if err != nil {
		t.Fatalf("Allows after Restore failed: %v", err)
	}
	if allowed {
		t.Fatal("/tmp/closed must stay denied after Restore")
	}
	delay, err := restored.CrawlDelay("CrawlerX/2.1")
	if err != nil {
		t.Fatalf("CrawlDelay after Restore failed: %v", err)
	}
	if delay != 500*time.Millisecond {
		t.Fatalf("restored crawl delay = %v, want 500ms", delay)
	}

	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	allowed, err = restored.Allows("CrawlerX/2.1", "/tmp/open/file")
	if err != nil {
		t.Fatalf("Allows after corrupt Restore failed: %v", err)
	}
	if !allowed {
		t.Fatal("corrupt Restore dropped the last valid policy")
	}
}
