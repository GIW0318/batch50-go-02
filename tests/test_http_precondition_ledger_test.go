package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch50-go-app-server-01"
)

func newPreconditionLedger() *impl.HttpPreconditionLedger {
	return impl.NewHttpPreconditionLedger(impl.LedgerOptions{MaxHistory: 8, MaxBodySize: 4096})
}

func mustCreate(t *testing.T, l *impl.HttpPreconditionLedger, key, body string) impl.Version {
	t.Helper()
	v, err := l.Create(key, []byte(body))
	if err != nil {
		t.Fatalf("Create(%q) failed: %v", key, err)
	}
	return v
}

func condition(kind string, tags ...string) impl.Condition {
	return impl.Condition{Kind: kind, Tags: tags}
}

func TestCreateRejectsBlankKey(t *testing.T) {
	l := newPreconditionLedger()
	if _, err := l.Create("   ", []byte("payload")); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("blank key error = %v, want ErrInvalidKey", err)
	}
	if _, err := l.Create("", []byte("payload")); !errors.Is(err, impl.ErrInvalidKey) {
		t.Fatalf("empty key error = %v, want ErrInvalidKey", err)
	}
}

func TestCreateRejectsEmptyBody(t *testing.T) {
	l := newPreconditionLedger()
	if _, err := l.Create("doc/empty", nil); !errors.Is(err, impl.ErrEmptyBody) {
		t.Fatalf("nil body error = %v, want ErrEmptyBody", err)
	}
	if _, err := l.Create("doc/empty", []byte{}); !errors.Is(err, impl.ErrEmptyBody) {
		t.Fatalf("zero length body error = %v, want ErrEmptyBody", err)
	}
}

func TestCreateDuplicateKeyRejected(t *testing.T) {
	l := newPreconditionLedger()
	first := mustCreate(t, l, "doc/dup", "one")
	if _, err := l.Create("doc/dup", []byte("two")); !errors.Is(err, impl.ErrKeyExists) {
		t.Fatalf("duplicate create error = %v, want ErrKeyExists", err)
	}
	rec, err := l.Read("doc/dup")
	if err != nil {
		t.Fatalf("Read after rejected create: %v", err)
	}
	if string(rec.Body) != "one" || rec.Gen != 1 || rec.Tag != first.Tag {
		t.Fatalf("rejected create altered record: body=%q gen=%d tag=%q", rec.Body, rec.Gen, rec.Tag)
	}
}

func TestCreateReturnsInitialStrongVersion(t *testing.T) {
	l := newPreconditionLedger()
	v, err := l.Create("doc/one", []byte("hello"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if v.Key != "doc/one" || v.Gen != 1 {
		t.Fatalf("version = %+v, want key doc/one gen 1", v)
	}
	if v.Weak {
		t.Fatalf("first generation must not be weak: %+v", v)
	}
	if !strings.HasPrefix(v.Tag, impl.TagStrongPrefix) || len(v.Tag) <= len(impl.TagStrongPrefix) {
		t.Fatalf("initial tag = %q, want strong prefix plus a content digest", v.Tag)
	}
}

func TestReadReturnsDetachedBody(t *testing.T) {
	l := newPreconditionLedger()
	if _, err := l.Read("doc/missing"); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("read missing = %v, want ErrKeyNotFound", err)
	}
	mustCreate(t, l, "doc/detach", "original")
	rec, err := l.Read("doc/detach")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	rec.Body[0] = 'X'
	again, err := l.Read("doc/detach")
	if err != nil {
		t.Fatalf("second Read: %v", err)
	}
	if string(again.Body) != "original" {
		t.Fatalf("stored body mutated through returned slice: %q", again.Body)
	}
}

func TestUpdateWithoutConditionRejected(t *testing.T) {
	l := newPreconditionLedger()
	v := mustCreate(t, l, "doc/no-cond", "keep")
	if _, err := l.Update("doc/no-cond", []byte("overwrite"), impl.Condition{}); !errors.Is(err, impl.ErrPreconditionRequired) {
		t.Fatalf("unconditional update = %v, want ErrPreconditionRequired", err)
	}
	rec, err := l.Read("doc/no-cond")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(rec.Body) != "keep" || rec.Gen != v.Gen {
		t.Fatalf("record changed: body=%q gen=%d", rec.Body, rec.Gen)
	}
}

func TestUpdateStaleTagRejected(t *testing.T) {
	l := newPreconditionLedger()
	mustCreate(t, l, "doc/stale", "v1")
	if _, err := l.Update("doc/stale", []byte("v2"), condition(impl.CondIfMatch, "s-deadbeef")); !errors.Is(err, impl.ErrPreconditionFailed) {
		t.Fatalf("stale tag update = %v, want ErrPreconditionFailed", err)
	}
	rec, err := l.Read("doc/stale")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(rec.Body) != "v1" || rec.Gen != 1 {
		t.Fatalf("stale update touched record: body=%q gen=%d", rec.Body, rec.Gen)
	}
}

func TestUpdateMatchingTagBumpsGeneration(t *testing.T) {
	l := newPreconditionLedger()
	v1 := mustCreate(t, l, "doc/bump", "first")
	v2, err := l.Update("doc/bump", []byte("second"), condition(impl.CondIfMatch, v1.Tag))
	if err != nil {
		t.Fatalf("Update with current tag: %v", err)
	}
	if v2.Gen != v1.Gen+1 {
		t.Fatalf("generation = %d, want %d", v2.Gen, v1.Gen+1)
	}
	if v2.Tag == v1.Tag {
		t.Fatalf("tag did not change across generations: %q", v2.Tag)
	}
	rec, err := l.Read("doc/bump")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(rec.Body) != "second" || rec.Tag != v2.Tag || rec.Gen != 2 {
		t.Fatalf("record = %+v, want body second gen 2 tag %q", rec, v2.Tag)
	}
	if _, err := l.Update("doc/bump", []byte("third"), condition(impl.CondIfMatch, v1.Tag)); !errors.Is(err, impl.ErrPreconditionFailed) {
		t.Fatalf("replayed old tag = %v, want ErrPreconditionFailed", err)
	}
}

func TestIfNoneMatchStarOnlyForExisting(t *testing.T) {
	l := newPreconditionLedger()
	mustCreate(t, l, "doc/star", "body")
	if _, err := l.Update("doc/star", []byte("overwrite"), condition(impl.CondIfNoneMatch, "*")); !errors.Is(err, impl.ErrPreconditionFailed) {
		t.Fatalf("star on existing key = %v, want ErrPreconditionFailed", err)
	}
	if _, err := l.Update("doc/absent", []byte("body"), condition(impl.CondIfNoneMatch, "*")); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("star on absent key = %v, want ErrKeyNotFound", err)
	}
	if _, err := l.Update("doc/star", []byte("body"), condition("if_range", "s-abc")); !errors.Is(err, impl.ErrUnknownCondition) {
		t.Fatalf("unknown condition kind = %v, want ErrUnknownCondition", err)
	}
}

func TestDeleteRequiresConditionAndLeavesTombstone(t *testing.T) {
	l := newPreconditionLedger()
	v := mustCreate(t, l, "doc/del", "payload")
	if err := l.Delete("doc/del", impl.Condition{}); !errors.Is(err, impl.ErrPreconditionRequired) {
		t.Fatalf("delete without condition = %v, want ErrPreconditionRequired", err)
	}
	if err := l.Delete("doc/del", condition(impl.CondIfMatch, "s-other")); !errors.Is(err, impl.ErrPreconditionFailed) {
		t.Fatalf("delete with stale tag = %v, want ErrPreconditionFailed", err)
	}
	if _, err := l.Read("doc/del"); err != nil {
		t.Fatalf("record must survive a rejected delete: %v", err)
	}
	if err := l.Delete("doc/del", condition(impl.CondIfMatch, v.Tag)); err != nil {
		t.Fatalf("delete with current tag: %v", err)
	}
	if _, err := l.Read("doc/del"); !errors.Is(err, impl.ErrDeleted) {
		t.Fatalf("read after delete = %v, want ErrDeleted", err)
	}
	dead, err := l.Tag("doc/del")
	if err != nil {
		t.Fatalf("Tag after delete: %v", err)
	}
	if dead == "" || dead == v.Tag {
		t.Fatalf("tombstone tag = %q, must be non-empty and differ from %q", dead, v.Tag)
	}
	if _, err := l.Create("doc/del", []byte("again")); !errors.Is(err, impl.ErrKeyExists) {
		t.Fatalf("create over tombstone = %v, want ErrKeyExists", err)
	}
}

func TestCompareClassifiesTagStrength(t *testing.T) {
	l := newPreconditionLedger()
	cases := []struct {
		name string
		a    string
		b    string
		want impl.Match
	}{
		{"strong identical", "s-abc", "s-abc", impl.MatchStrong},
		{"strong different", "s-abc", "s-xyz", impl.MatchNone},
		{"strong versus weak same base", "s-abc", "w-abc", impl.MatchWeak},
		{"weak identical", "w-abc", "w-abc", impl.MatchWeak},
		{"empty operand", "", "s-abc", impl.MatchNone},
		{"missing prefix", "abc", "abc", impl.MatchNone},
	}
	for _, tc := range cases {
		if got := l.Compare(tc.a, tc.b); got != tc.want {
			t.Fatalf("%s: Compare(%q, %q) = %v, want %v", tc.name, tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSetWeakChangesPublishedTag(t *testing.T) {
	l := newPreconditionLedger()
	v1 := mustCreate(t, l, "doc/weak", "first")
	if err := l.SetWeak(true); err != nil {
		t.Fatalf("SetWeak(true): %v", err)
	}
	v2, err := l.Update("doc/weak", []byte("second"), condition(impl.CondIfMatch, v1.Tag))
	if err != nil {
		t.Fatalf("Update after enabling weak tags: %v", err)
	}
	if !v2.Weak {
		t.Fatalf("second generation should be marked weak: %+v", v2)
	}
	if !strings.HasPrefix(v2.Tag, impl.TagStrongPrefix) {
		t.Fatalf("canonical tag must stay strong, got %q", v2.Tag)
	}
	published, err := l.Tag("doc/weak")
	if err != nil {
		t.Fatalf("Tag: %v", err)
	}
	if !strings.HasPrefix(published, impl.TagWeakPrefix) {
		t.Fatalf("published read tag = %q, want weak prefix", published)
	}
	rec, err := l.Read("doc/weak")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !rec.Weak || rec.ReadTag != published {
		t.Fatalf("record weak=%v read tag=%q, want weak with %q", rec.Weak, rec.ReadTag, published)
	}
	if err := l.SetWeak(false); err != nil {
		t.Fatalf("SetWeak(false): %v", err)
	}
	if _, err := l.Update("doc/weak", []byte("third"), condition(impl.CondIfMatch, v2.Tag)); err != nil {
		t.Fatalf("Update after disabling weak tags: %v", err)
	}
	published, err = l.Tag("doc/weak")
	if err != nil {
		t.Fatalf("Tag after disable: %v", err)
	}
	if !strings.HasPrefix(published, impl.TagStrongPrefix) {
		t.Fatalf("published read tag after disable = %q, want strong prefix", published)
	}
}

func TestPruneRejectsInvalidKeep(t *testing.T) {
	l := newPreconditionLedger()
	v1 := mustCreate(t, l, "doc/prune", "v1")
	if err := l.Prune(0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("Prune(0) = %v, want ErrInvalidLimit", err)
	}
	current := v1
	for _, body := range []string{"v2", "v3", "v4"} {
		next, err := l.Update("doc/prune", []byte(body), condition(impl.CondIfMatch, current.Tag))
		if err != nil {
			t.Fatalf("Update to %s: %v", body, err)
		}
		current = next
	}
	if got := len(l.History("doc/prune")); got != 4 {
		t.Fatalf("history length = %d, want 4", got)
	}
	if err := l.Prune(1); err != nil {
		t.Fatalf("Prune(1): %v", err)
	}
	kept := l.History("doc/prune")
	if len(kept) != 1 || kept[0].Gen != 4 {
		t.Fatalf("kept history = %+v, want one entry with generation 4", kept)
	}
	gen, err := l.Generation("doc/prune")
	if err != nil || gen != 4 {
		t.Fatalf("generation after prune = %d err=%v, want 4", gen, err)
	}
	if tag, err := l.Tag("doc/prune"); err != nil || tag != current.Tag {
		t.Fatalf("tag after prune = %q err=%v, want %q", tag, err, current.Tag)
	}
}

func TestConcurrentWritersExactlyOneWins(t *testing.T) {
	l := newPreconditionLedger()
	base := mustCreate(t, l, "doc/race", "base")
	const writers = 8
	results := make([]error, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := l.Update("doc/race", []byte(fmt.Sprintf("writer-%d", i)), condition(impl.CondIfMatch, base.Tag))
			results[i] = err
		}(i)
	}
	close(start)
	wg.Wait()
	wins, failures := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, impl.ErrPreconditionFailed):
			failures++
		default:
			t.Fatalf("unexpected writer error: %v", err)
		}
	}
	if wins != 1 || failures != writers-1 {
		t.Fatalf("wins = %d failures = %d, want 1 and %d", wins, failures, writers-1)
	}
	gen, err := l.Generation("doc/race")
	if err != nil {
		t.Fatalf("Generation: %v", err)
	}
	if gen != 2 {
		t.Fatalf("generation after concurrent writes = %d, want 2", gen)
	}
	current, err := l.Tag("doc/race")
	if err != nil {
		t.Fatalf("Tag: %v", err)
	}
	if current == base.Tag || current == "" {
		t.Fatalf("current tag = %q, want a fresh tag distinct from %q", current, base.Tag)
	}
}

func TestSnapshotRestoreRoundTripRejectsGarbage(t *testing.T) {
	l := newPreconditionLedger()
	v := mustCreate(t, l, "doc/snap", "persisted")
	if _, err := l.Update("doc/snap", []byte("persisted-v2"), condition(impl.CondIfMatch, v.Tag)); err != nil {
		t.Fatalf("Update: %v", err)
	}
	want, err := l.Read("doc/snap")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	blob, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newPreconditionLedger()
	if err := restored.Restore(blob); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	got, err := restored.Read("doc/snap")
	if err != nil {
		t.Fatalf("Read after restore: %v", err)
	}
	if string(got.Body) != string(want.Body) || got.Gen != want.Gen || got.Tag != want.Tag {
		t.Fatalf("restored record = %+v, want %+v", got, want)
	}
	if err := restored.Restore([]byte("{not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore = %v, want ErrBadSnapshot", err)
	}
	if _, err := restored.Read("doc/snap"); err != nil {
		t.Fatalf("failed restore clobbered live state: %v", err)
	}
}
