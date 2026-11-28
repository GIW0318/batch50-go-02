package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch50-go-safety-auth-03"
)

var arbiterBase = time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

const arbiterIssuer = "https://idp.example"

func arbiterPolicy() impl.IssuerPolicy {
	return impl.IssuerPolicy{
		MaxTTL:         5 * time.Minute,
		ClockTolerance: 30 * time.Second,
		MaxSkewStep:    time.Second,
		MaxSamples:     8,
	}
}

func arbiterFixture(t *testing.T) *impl.AssertionTimeArbiter {
	t.Helper()
	a := impl.NewAssertionTimeArbiter(impl.ArbiterConfig{GraceWindow: 2 * time.Minute, MaxIssuers: 4})
	a.SetNow(arbiterBase)
	if err := a.RegisterIssuer(arbiterIssuer, arbiterPolicy()); err != nil {
		t.Fatalf("RegisterIssuer failed: %v", err)
	}
	if err := a.RegisterKey(arbiterIssuer, "k1", arbiterBase.Add(-time.Hour), arbiterBase.Add(time.Hour)); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	return a
}

func goodAssertion() impl.Assertion {
	return impl.Assertion{
		Issuer:       arbiterIssuer,
		Subject:      "user-1",
		KeyID:        "k1",
		IssuedAt:     arbiterBase,
		NotBefore:    arbiterBase.Add(-10 * time.Second),
		NotOnOrAfter: arbiterBase.Add(time.Minute),
		ReceivedAt:   arbiterBase.Add(20 * time.Second),
	}
}

func TestRegisterIssuerRejectsBlankName(t *testing.T) {
	a := impl.NewAssertionTimeArbiter(impl.ArbiterConfig{GraceWindow: time.Minute, MaxIssuers: 4})

	if err := a.RegisterIssuer("  ", arbiterPolicy()); !errors.Is(err, impl.ErrInvalidIssuer) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidIssuer", err)
	}
}

func TestRegisterIssuerRejectsNonPositiveTTL(t *testing.T) {
	a := impl.NewAssertionTimeArbiter(impl.ArbiterConfig{GraceWindow: time.Minute, MaxIssuers: 4})

	noTTL := arbiterPolicy()
	noTTL.MaxTTL = 0
	if err := a.RegisterIssuer(arbiterIssuer, noTTL); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("zero TTL policy error = %v, want ErrInvalidPolicy", err)
	}
	noStep := arbiterPolicy()
	noStep.MaxSkewStep = 0
	if err := a.RegisterIssuer(arbiterIssuer, noStep); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("zero skew step policy error = %v, want ErrInvalidPolicy", err)
	}
}

func TestRegisterIssuerRejectsDuplicate(t *testing.T) {
	a := arbiterFixture(t)

	if err := a.RegisterIssuer(arbiterIssuer, arbiterPolicy()); !errors.Is(err, impl.ErrIssuerExists) {
		t.Fatalf("duplicate issuer error = %v, want ErrIssuerExists", err)
	}
}

func TestPolicyReportsStoredPolicy(t *testing.T) {
	a := arbiterFixture(t)

	policy, ok := a.Policy(arbiterIssuer)
	if !ok {
		t.Fatalf("Policy(%q) not found", arbiterIssuer)
	}
	if policy.MaxTTL != 5*time.Minute || policy.ClockTolerance != 30*time.Second || policy.MaxSamples != 8 {
		t.Fatalf("stored policy = %+v", policy)
	}
	if _, ok := a.Policy("https://other.example"); ok {
		t.Fatalf("unknown issuer reported a policy")
	}
}

func TestObserveClockRequiresKnownIssuer(t *testing.T) {
	a := impl.NewAssertionTimeArbiter(impl.ArbiterConfig{GraceWindow: time.Minute, MaxIssuers: 4})
	a.SetNow(arbiterBase)

	if err := a.ObserveClock("https://unknown.example", arbiterBase); !errors.Is(err, impl.ErrUnknownIssuer) {
		t.Fatalf("unknown issuer clock error = %v, want ErrUnknownIssuer", err)
	}
}

func TestObserveClockAppliesStepLimit(t *testing.T) {
	a := arbiterFixture(t)

	if err := a.ObserveClock(arbiterIssuer, arbiterBase.Add(3*time.Second)); err != nil {
		t.Fatalf("ObserveClock failed: %v", err)
	}
	if got := a.Skew(arbiterIssuer); got != time.Second {
		t.Fatalf("skew after first observation = %v, want 1s", got)
	}
	if err := a.ObserveClock(arbiterIssuer, arbiterBase.Add(30*time.Second)); err != nil {
		t.Fatalf("second ObserveClock failed: %v", err)
	}
	if got := a.Skew(arbiterIssuer); got != 2*time.Second {
		t.Fatalf("skew after second observation = %v, want 2s", got)
	}
	if got := a.SampleCount(arbiterIssuer); got != 2 {
		t.Fatalf("SampleCount = %d, want 2", got)
	}
}

func TestAdmitRejectsUnknownIssuer(t *testing.T) {
	a := arbiterFixture(t)
	assertion := goodAssertion()
	assertion.Issuer = "https://unknown.example"

	if _, err := a.Admit(assertion); !errors.Is(err, impl.ErrUnknownIssuer) {
		t.Fatalf("unknown issuer admit error = %v, want ErrUnknownIssuer", err)
	}
}

func TestAdmitRejectsUnknownKey(t *testing.T) {
	a := arbiterFixture(t)
	assertion := goodAssertion()
	assertion.KeyID = "k9"

	if _, err := a.Admit(assertion); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("unknown key admit error = %v, want ErrUnknownKey", err)
	}
}

func TestAdmitAcceptsAssertionInsideWindow(t *testing.T) {
	a := arbiterFixture(t)

	verdict, err := a.Admit(goodAssertion())
	if err != nil {
		t.Fatalf("Admit failed: %v", err)
	}
	if !verdict.Accepted || verdict.Reason != impl.ReasonAccepted {
		t.Fatalf("verdict = %+v, want accepted", verdict)
	}
	if !verdict.EffectiveNotBefore.Equal(arbiterBase.Add(-10 * time.Second)) {
		t.Fatalf("effective not before = %v", verdict.EffectiveNotBefore)
	}
	if !verdict.EffectiveNotAfter.Equal(arbiterBase.Add(time.Minute)) {
		t.Fatalf("effective not after = %v", verdict.EffectiveNotAfter)
	}
}

func TestAdmitRejectsExpiredAssertion(t *testing.T) {
	a := arbiterFixture(t)
	assertion := goodAssertion()
	assertion.ReceivedAt = arbiterBase.Add(2 * time.Minute)

	verdict, err := a.Admit(assertion)
	if err != nil {
		t.Fatalf("Admit returned error: %v", err)
	}
	if verdict.Accepted || verdict.Reason != impl.ReasonExpired {
		t.Fatalf("verdict = %+v, want expired", verdict)
	}
}

func TestAdmitRejectsInconsistentWindow(t *testing.T) {
	a := arbiterFixture(t)
	assertion := goodAssertion()
	assertion.NotBefore = arbiterBase.Add(2 * time.Minute)
	assertion.NotOnOrAfter = arbiterBase.Add(time.Minute)

	verdict, err := a.Admit(assertion)
	if err != nil {
		t.Fatalf("Admit returned error: %v", err)
	}
	if verdict.Accepted || verdict.Reason != impl.ReasonWindowInvalid {
		t.Fatalf("verdict = %+v, want window_invalid", verdict)
	}
}

func TestAdmitFillsMissingUpperBoundFromMaxTTL(t *testing.T) {
	a := arbiterFixture(t)
	assertion := goodAssertion()
	assertion.NotOnOrAfter = time.Time{}
	assertion.ReceivedAt = arbiterBase.Add(time.Minute)

	verdict, err := a.Admit(assertion)
	if err != nil {
		t.Fatalf("Admit failed: %v", err)
	}
	if !verdict.Accepted {
		t.Fatalf("verdict = %+v, want accepted within max lifetime", verdict)
	}
	if !verdict.EffectiveNotAfter.Equal(arbiterBase.Add(5 * time.Minute)) {
		t.Fatalf("effective not after = %v, want issuedAt+5m", verdict.EffectiveNotAfter)
	}
}

func TestKeyStateReportsActiveWindow(t *testing.T) {
	a := arbiterFixture(t)

	state, err := a.KeyState(arbiterIssuer, "k1", arbiterBase)
	if err != nil {
		t.Fatalf("KeyState failed: %v", err)
	}
	if state.State != impl.KeyActive || state.KeyID != "k1" {
		t.Fatalf("key state = %+v, want active k1", state)
	}
	if !state.NotBefore.Equal(arbiterBase.Add(-time.Hour)) || !state.NotAfter.Equal(arbiterBase.Add(time.Hour)) {
		t.Fatalf("key window = %v..%v", state.NotBefore, state.NotAfter)
	}
}

func TestRetireKeyRequiresKnownKey(t *testing.T) {
	a := arbiterFixture(t)

	if err := a.RetireKey(arbiterIssuer, "k9", arbiterBase); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("retire unknown key error = %v, want ErrUnknownKey", err)
	}
}

func TestSnapshotRestorePreservesIssuerState(t *testing.T) {
	a := arbiterFixture(t)
	if err := a.ObserveClock(arbiterIssuer, arbiterBase.Add(3*time.Second)); err != nil {
		t.Fatalf("ObserveClock failed: %v", err)
	}

	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewAssertionTimeArbiter(impl.ArbiterConfig{GraceWindow: 2 * time.Minute, MaxIssuers: 4})
	restored.SetNow(arbiterBase)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	policy, ok := restored.Policy(arbiterIssuer)
	if !ok || policy.MaxTTL != 5*time.Minute {
		t.Fatalf("restored policy = %+v ok=%v", policy, ok)
	}
	if got := restored.Skew(arbiterIssuer); got != time.Second {
		t.Fatalf("restored skew = %v, want 1s", got)
	}
	state, err := restored.KeyState(arbiterIssuer, "k1", arbiterBase)
	if err != nil || state.State != impl.KeyActive {
		t.Fatalf("restored key state = %+v err=%v", state, err)
	}
}
