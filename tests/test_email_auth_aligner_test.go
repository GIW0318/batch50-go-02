package task

import (
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch50-go-safety-net2-01"
)

func baseAligner() *impl.EmailAuthAligner {
	return impl.NewEmailAuthAligner(impl.AlignerConfig{
		IncludeLimit:    10,
		RedirectLimit:   5,
		TotalQueryLimit: 20,
		SamplingPercent: 100,
	})
}

func passRecords() impl.RecordSet {
	return impl.RecordSet{
		TXT: map[string][]string{
			"mail.example.com":                      {"v=spf1 ip4:192.0.2.10 -all"},
			"_dmarc.mail.example.com":               {"v=DMARC1; p=reject; adkim=r; aspf=r"},
			"selector1._domainkey.mail.example.com": {"v=DKIM1; k=rsa; p=abc"},
		},
		Addrs: map[string][]netip.Addr{
			"mail.example.com": {netip.MustParseAddr("192.0.2.10")},
		},
		Reply: map[string]string{
			"mail.example.com": "ok",
		},
	}
}

func signedMessage(id string) impl.Message {
	return impl.Message{
		ID:       id,
		From:     "billing@mail.example.com",
		Envelope: "mail.example.com",
		RemoteIP: netip.MustParseAddr("192.0.2.10"),
		Headers: map[string][]string{
			"From": {"billing@mail.example.com"},
			"DKIM-Signature": {
				"v=1; a=rsa-sha256; d=mail.example.com; s=selector1; c=relaxed/relaxed; l=64; bh=abc; b=def",
			},
		},
		Body: []byte(strings.Repeat("x", 128)),
	}
}

func unsignedMessage(id string) impl.Message {
	msg := signedMessage(id)
	delete(msg.Headers, "DKIM-Signature")
	return msg
}

func policyRecords(policy string) impl.RecordSet {
	rec := passRecords()
	rec.TXT["_dmarc.mail.example.com"] = []string{"v=DMARC1; p=" + policy}
	rec.TXT["mail.example.com"] = []string{"v=spf1 ip4:198.51.100.7 -all"}
	rec.Addrs = map[string][]netip.Addr{
		"mail.example.com": {netip.MustParseAddr("198.51.100.7")},
	}
	return rec
}

func TestEvaluateRejectsBlankMessageFields(t *testing.T) {
	aligner := baseAligner()
	if _, err := aligner.Evaluate(impl.Message{}, impl.RecordSet{}); !errors.Is(err, impl.ErrInvalidMessage) {
		t.Fatalf("blank message error = %v, want ErrInvalidMessage", err)
	}
	msg := signedMessage("m-invalid")
	msg.RemoteIP = netip.Addr{}
	if _, err := aligner.Evaluate(msg, passRecords()); !errors.Is(err, impl.ErrInvalidMessage) {
		t.Fatalf("invalid source address error = %v, want ErrInvalidMessage", err)
	}
}

func TestEvaluateAcceptsAlignedAuthorizedSender(t *testing.T) {
	aligner := baseAligner()
	verdict, err := aligner.Evaluate(signedMessage("m-accept"), passRecords())
	if err != nil {
		t.Fatalf("Evaluate valid message failed: %v", err)
	}
	if verdict.Action != impl.ActionAccept {
		t.Fatalf("action = %q, want %q", verdict.Action, impl.ActionAccept)
	}
	if verdict.SPF.Result != impl.ResultPass {
		t.Fatalf("spf result = %q, want %q", verdict.SPF.Result, impl.ResultPass)
	}
	if len(verdict.DKIM) != 1 || verdict.DKIM[0].Result != impl.ResultPass {
		t.Fatalf("dkim results = %+v, want one pass", verdict.DKIM)
	}
	if verdict.DMARC.Result != impl.ResultPass || !verdict.DMARC.Aligned {
		t.Fatalf("dmarc = %+v, want aligned pass", verdict.DMARC)
	}
	if !verdict.Decided {
		t.Fatal("verdict should be marked decided")
	}
}

func TestEvaluateQuarantinesUnderQuarantinePolicy(t *testing.T) {
	aligner := baseAligner()
	verdict, err := aligner.Evaluate(unsignedMessage("m-quarantine"), policyRecords("quarantine"))
	if err != nil {
		t.Fatalf("Evaluate quarantine case failed: %v", err)
	}
	if verdict.SPF.Result != impl.ResultFail {
		t.Fatalf("spf result = %q, want %q", verdict.SPF.Result, impl.ResultFail)
	}
	if verdict.Action != impl.ActionQuarantine {
		t.Fatalf("action = %q, want %q", verdict.Action, impl.ActionQuarantine)
	}
	if verdict.Reason == "" {
		t.Fatal("quarantine verdict should carry a reason")
	}
}

func TestEvaluateRejectsUnderRejectPolicy(t *testing.T) {
	aligner := baseAligner()
	verdict, err := aligner.Evaluate(unsignedMessage("m-reject"), policyRecords("reject"))
	if err != nil {
		t.Fatalf("Evaluate reject case failed: %v", err)
	}
	if verdict.Action != impl.ActionReject {
		t.Fatalf("action = %q, want %q", verdict.Action, impl.ActionReject)
	}
	if verdict.DMARC.Policy != "reject" {
		t.Fatalf("policy = %q, want reject", verdict.DMARC.Policy)
	}
}

func TestEvaluateDefersOnTemporaryLookupFailure(t *testing.T) {
	aligner := baseAligner()
	rec := passRecords()
	rec.Reply["mail.example.com"] = "temperror"
	verdict, err := aligner.Evaluate(signedMessage("m-defer"), rec)
	if err != nil {
		t.Fatalf("Evaluate temporary failure case failed: %v", err)
	}
	if verdict.SPF.Result != impl.ResultTempError {
		t.Fatalf("spf result = %q, want %q", verdict.SPF.Result, impl.ResultTempError)
	}
	if verdict.Action != impl.ActionDefer {
		t.Fatalf("action = %q, want %q", verdict.Action, impl.ActionDefer)
	}
}

func TestCheckSPFReportsPassAndFail(t *testing.T) {
	aligner := baseAligner()
	aligner.SetRecords(passRecords())

	pass := aligner.CheckSPF(netip.MustParseAddr("192.0.2.10"), "mail.example.com")
	if pass.Result != impl.ResultPass {
		t.Fatalf("authorized spf result = %q, want %q", pass.Result, impl.ResultPass)
	}
	if pass.Queries < 1 {
		t.Fatalf("authorized queries = %d, want at least 1", pass.Queries)
	}
	fail := aligner.CheckSPF(netip.MustParseAddr("203.0.113.9"), "mail.example.com")
	if fail.Result != impl.ResultFail {
		t.Fatalf("unauthorized spf result = %q, want %q", fail.Result, impl.ResultFail)
	}
}

func TestCheckSPFCountsEmptyAnswer(t *testing.T) {
	aligner := baseAligner()
	rec := passRecords()
	rec.TXT["mail.example.com"] = []string{}
	aligner.SetRecords(rec)

	result := aligner.CheckSPF(netip.MustParseAddr("203.0.113.9"), "mail.example.com")
	if result.Result != impl.ResultNone {
		t.Fatalf("empty answer result = %q, want %q", result.Result, impl.ResultNone)
	}
	if result.Empty != 1 {
		t.Fatalf("empty answer counter = %d, want 1", result.Empty)
	}
	if aligner.Budget().EmptyResponses != 1 {
		t.Fatalf("budget empty responses = %d, want 1", aligner.Budget().EmptyResponses)
	}
}

func TestCheckDKIMReportsCanonicalization(t *testing.T) {
	aligner := baseAligner()
	results := aligner.CheckDKIM(signedMessage("m-dkim"))
	if len(results) != 1 {
		t.Fatalf("dkim result count = %d, want 1", len(results))
	}
	if results[0].Domain != "mail.example.com" || results[0].Selector != "selector1" {
		t.Fatalf("dkim identity = %+v, want mail.example.com/selector1", results[0])
	}
	if results[0].Canonical != "relaxed/relaxed" {
		t.Fatalf("canonicalization = %q, want relaxed/relaxed", results[0].Canonical)
	}
	if results[0].Result != impl.ResultPass {
		t.Fatalf("dkim result = %q, want %q", results[0].Result, impl.ResultPass)
	}
}

func TestCheckDKIMBodyLengthOverrun(t *testing.T) {
	aligner := baseAligner()
	msg := signedMessage("m-long")
	msg.Headers["DKIM-Signature"] = []string{
		"v=1; a=rsa-sha256; d=mail.example.com; s=selector1; c=simple/simple; l=4096; bh=abc; b=def",
	}
	results := aligner.CheckDKIM(msg)
	if len(results) != 1 {
		t.Fatalf("dkim result count = %d, want 1", len(results))
	}
	if results[0].Result != impl.ResultFail {
		t.Fatalf("overrun dkim result = %q, want %q", results[0].Result, impl.ResultFail)
	}
	if results[0].BodyLength != 4096 {
		t.Fatalf("body length = %d, want 4096", results[0].BodyLength)
	}
}

func TestCheckDMARCPolicyEvaluation(t *testing.T) {
	aligner := baseAligner()
	aligner.SetRecords(passRecords())

	result := aligner.CheckDMARC("mail.example.com", "mail.example.com", "other.example.net")
	if result.Result != impl.ResultPass {
		t.Fatalf("dmarc result = %q, want %q", result.Result, impl.ResultPass)
	}
	if result.Policy != "reject" {
		t.Fatalf("dmarc policy = %q, want reject", result.Policy)
	}
	if !result.Aligned {
		t.Fatal("dmarc should report alignment for matching spf domain")
	}
}

func TestAlignExactMatchOnly(t *testing.T) {
	aligner := baseAligner()
	if !aligner.Align("mail.example.com", "mail.example.com", impl.AlignStrict) {
		t.Fatal("strict alignment of identical domains should pass")
	}
	if !aligner.Align("mail.example.com", "mail.example.com", impl.AlignRelaxed) {
		t.Fatal("relaxed alignment of identical domains should pass")
	}
	if aligner.Align("mail.example.com", "evil.example.net", impl.AlignRelaxed) {
		t.Fatal("relaxed alignment of unrelated domains should fail")
	}
}

func TestBudgetAccumulatesQueries(t *testing.T) {
	aligner := baseAligner()
	if _, err := aligner.Evaluate(signedMessage("m-budget"), passRecords()); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	budget := aligner.Budget()
	if budget.IncludeQueries < 1 {
		t.Fatalf("include queries = %d, want at least 1", budget.IncludeQueries)
	}
	if budget.TotalQueries < 1 {
		t.Fatalf("total queries = %d, want at least 1", budget.TotalQueries)
	}
	if budget.Exhausted {
		t.Fatal("budget should not be exhausted after a single message")
	}
}

func TestEvaluateDuplicateDeliveryIdempotent(t *testing.T) {
	aligner := baseAligner()
	msg := signedMessage("m-dup")
	first, err := aligner.Evaluate(msg, passRecords())
	if err != nil {
		t.Fatalf("first delivery failed: %v", err)
	}
	firstBudget := aligner.Budget()

	second, err := aligner.Evaluate(msg, passRecords())
	if err != nil {
		t.Fatalf("duplicate delivery failed: %v", err)
	}
	if second.Action != first.Action || !second.Decided {
		t.Fatalf("duplicate verdict = %+v, want same action as %+v", second, first)
	}
	if aligner.Budget() != firstBudget {
		t.Fatalf("duplicate delivery changed budget: before=%+v after=%+v", firstBudget, aligner.Budget())
	}
}

func TestSnapshotRestoreRoundTripAndRejectCorrupt(t *testing.T) {
	aligner := baseAligner()
	if _, err := aligner.Evaluate(signedMessage("m-snap"), passRecords()); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	data, err := aligner.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty payload")
	}

	restored := impl.NewEmailAuthAligner(impl.AlignerConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore valid snapshot failed: %v", err)
	}
	if restored.Budget() != aligner.Budget() {
		t.Fatalf("restored budget = %+v, want %+v", restored.Budget(), aligner.Budget())
	}
	verdict, err := restored.Evaluate(signedMessage("m-snap"), passRecords())
	if err != nil {
		t.Fatalf("duplicate delivery after restore failed: %v", err)
	}
	if verdict.Action != impl.ActionAccept {
		t.Fatalf("restored duplicate action = %q, want %q", verdict.Action, impl.ActionAccept)
	}

	if err := restored.Restore([]byte(`{"broken":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Budget() != aligner.Budget() {
		t.Fatalf("corrupt Restore changed state: %+v", restored.Budget())
	}
}

func TestConcurrentEvaluateSameMessageCountsOnce(t *testing.T) {
	aligner := baseAligner()
	const workers = 8

	var wg sync.WaitGroup
	verdicts := make([]impl.Verdict, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			verdicts[i], errs[i] = aligner.Evaluate(signedMessage("m-shared"), passRecords())
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Evaluate error = %v", i, errs[i])
		}
		if verdicts[i].Action != impl.ActionAccept {
			t.Fatalf("worker %d action = %q, want %q", i, verdicts[i].Action, impl.ActionAccept)
		}
	}
	if budget := aligner.Budget(); budget.IncludeQueries != 1 || budget.TotalQueries != 1 {
		t.Fatalf("shared message budget = %+v, want exactly one query", budget)
	}
}
