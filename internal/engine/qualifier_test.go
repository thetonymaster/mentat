package engine

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/comparator"
	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/trace"
)

// wantQualifier5s is the canonical completeness qualifier (contracts §3) for a
// bounded target whose effective settle window is 5s. The engine must attach exactly
// this text — the report layer renders Verdict.Qualifiers verbatim.
const wantQualifier5s = "trace-completeness: bounded by ingestion window (settle 5s); spans exported later are not observed"

// stubVerdictComparator returns a fixed verdict/error so a test drives Compare's
// qualifier-attachment join (pass, fail, error) without a real comparator or trace.
type stubVerdictComparator struct {
	v   core.Verdict
	err error
}

func (stubVerdictComparator) Name() string { return "stub-verdict" }
func (s stubVerdictComparator) Compare(context.Context, core.Evidence, core.Expectation) (core.Verdict, error) {
	return s.v, s.err
}

// qualifierHTTP completes the http targets, which config.Resolve requires. Nothing is sent.
var qualifierHTTP = config.HTTP{URL: "http://localhost:8080", Method: "POST"}

// qualifierEngine builds an engine with a request-scoped (http, 5s settle → bounded)
// target "web" and a spawned (shell → unbounded) target "cli", plus the caller's
// stub comparator registered as "stub-verdict".
func qualifierEngine(t *testing.T, cmp core.Comparator) *Engine {
	t.Helper()
	cfg := config.Config{
		OTLPEndpoint: "x",
		Targets: map[string]config.Target{
			"web": {Adapter: "http", HTTP: qualifierHTTP, MaxConcurrency: 1, Completeness: config.Completeness{Mode: "settle", Settle: 5 * time.Second}},
			"cli": {Adapter: "shell", Command: []string{"true"}, MaxConcurrency: 1, Completeness: config.Completeness{Mode: "settle", Settle: 2 * time.Second}},
			// Strict-mode counterparts (FR-009): a strict contract asserts exact
			// completeness, so it must NOT carry the ingestion-window qualifier on ANY
			// adapter kind — including the request-scoped "web-strict".
			"web-strict": {Adapter: "http", HTTP: qualifierHTTP, MaxConcurrency: 1, Completeness: config.Completeness{Mode: "strict", Settle: 5 * time.Second}},
			"cli-strict": {Adapter: "shell", Command: []string{"true"}, MaxConcurrency: 1, Completeness: config.Completeness{Mode: "strict", Settle: 2 * time.Second}},
			// Ledger-mode counterparts: no settle window, so neither may carry the
			// ingestion-window text; both carry the ledger qualifier instead.
			"web-ledger": {Adapter: "http", HTTP: qualifierHTTP, MaxConcurrency: 1, Completeness: config.Completeness{Mode: "ledger"}},
			"cli-ledger": {Adapter: "shell", Command: []string{"true"}, MaxConcurrency: 1, Completeness: config.Completeness{Mode: "ledger"}},
		},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraComparator("stub-verdict", stubComparatorFactory(cmp)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return eng
}

// TestCompareAttachesBoundedQualifier pins the T017 join: the engine appends the
// canonical completeness qualifier to a comparator's Verdict when the expectation is
// completeness-sensitive AND the target's contract is bounded (request-scoped,
// non-strict) — on pass AND fail alike. Spawned targets and non-sensitive
// expectations get no qualifier; a comparator error propagates unqualified.
func TestCompareAttachesBoundedQualifier(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		verdict   core.Verdict
		cmpErr    error
		sensitive bool
		wantQual  bool
		wantErr   bool
	}{
		{name: "bounded_sensitive_pass_attaches", target: "web", verdict: core.Verdict{Pass: true}, sensitive: true, wantQual: true},
		{name: "bounded_sensitive_fail_attaches", target: "web", verdict: core.Verdict{Pass: false, Reasons: []string{"nope"}}, sensitive: true, wantQual: true},
		{name: "spawned_sensitive_no_qualifier", target: "cli", verdict: core.Verdict{Pass: true}, sensitive: true, wantQual: false},
		{name: "bounded_non_sensitive_no_qualifier", target: "web", verdict: core.Verdict{Pass: true}, sensitive: false, wantQual: false},
		{name: "comparator_error_propagates_unqualified", target: "web", cmpErr: errors.New("boom"), sensitive: true, wantErr: true, wantQual: false},
		{name: "unknown_target_no_qualifier", target: "ghost", verdict: core.Verdict{Pass: true}, sensitive: true, wantQual: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := qualifierEngine(t, stubVerdictComparator{v: tt.verdict, err: tt.cmpErr})
			v, err := eng.Compare(context.Background(), tt.target, "stub-verdict", core.Evidence{}, nil, tt.sensitive)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
			gotQual := len(v.Qualifiers) > 0
			if gotQual != tt.wantQual {
				t.Fatalf("Qualifiers=%v, wantQual=%v", v.Qualifiers, tt.wantQual)
			}
			if tt.wantQual && v.Qualifiers[0] != wantQualifier5s {
				t.Fatalf("Qualifiers[0] = %q, want %q", v.Qualifiers[0], wantQualifier5s)
			}
		})
	}
}

// TestCompareStrictSuppressesQualifierFR009 pins FR-009: a strict-mode contract
// asserts EXACT completeness (the SUT declares its own span count), so the engine
// must NOT attach the ingestion-window qualifier to a strict-mode verdict on ANY
// adapter kind — including a request-scoped ("http") target, where a non-strict run
// WOULD carry it. This is the explicit FR-009 guard: the completeness-sensitive
// expectation is present and the verdict is bounded-eligible by kind, yet strict mode
// suppresses the caveat.
func TestCompareStrictSuppressesQualifierFR009(t *testing.T) {
	tests := []struct {
		name   string
		target string
	}{
		// The load-bearing FR-009 row: request-scoped + strict → still no qualifier.
		{name: "request_scoped_strict_no_qualifier", target: "web-strict"},
		{name: "spawned_strict_no_qualifier", target: "cli-strict"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := qualifierEngine(t, stubVerdictComparator{v: core.Verdict{Pass: true}})
			// sensitive=true: the expectation IS completeness-sensitive, so the only
			// thing that can suppress the qualifier here is the strict contract itself.
			v, err := eng.Compare(context.Background(), tt.target, "stub-verdict", core.Evidence{}, nil, true)
			if err != nil {
				t.Fatalf("Compare: %v", err)
			}
			if len(v.Qualifiers) != 0 {
				t.Fatalf("strict target %q attached qualifiers %v; FR-009 forbids the ingestion-window caveat on strict-mode verdicts", tt.target, v.Qualifiers)
			}
		})
	}
}

// TestComparePinnedSuppressesQualifier pins the known-complete guard: a pinned
// engine resolves through ResolveComplete (replay/diff), whose evidence is exact by
// definition. Even against the bounded request-scoped "web" target with a
// completeness-sensitive expectation — the case that DOES carry the qualifier when
// unpinned (TestCompareAttachesBoundedQualifier) — a pinned engine must attach none:
// labelling known-complete evidence as ingestion-window bounded is a false claim about
// certainty. Guards both Compare and Aggregate.
func TestComparePinnedSuppressesQualifier(t *testing.T) {
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	evs := []core.Evidence{{RunID: "r1", Trace: tr}, {RunID: "r2", Trace: tr}}

	t.Run("compare", func(t *testing.T) {
		eng := qualifierEngine(t, stubVerdictComparator{v: core.Verdict{Pass: true}})
		eng.PinRun("saved-run")
		v, err := eng.Compare(context.Background(), "web", "stub-verdict", core.Evidence{}, nil, true)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if len(v.Qualifiers) != 0 {
			t.Fatalf("pinned Compare attached %v; known-complete evidence must carry no ingestion-window qualifier", v.Qualifiers)
		}
	})

	t.Run("aggregate", func(t *testing.T) {
		eng := qualifierEngine(t, stubVerdictComparator{})
		eng.PinRun("saved-run")
		v, err := eng.Aggregate(context.Background(), "web", "aggregate-cel", evs, comparator.AggregateCELExpectation{Expr: "count(r, r.failed) == 0"}, true)
		if err != nil {
			t.Fatalf("Aggregate: %v", err)
		}
		if len(v.Qualifiers) != 0 {
			t.Fatalf("pinned Aggregate attached %v; known-complete evidence must carry no ingestion-window qualifier", v.Qualifiers)
		}
	})
}

// TestCompareUnknownComparator proves Compare hard-errors on an unregistered
// comparator name rather than silently returning a zero verdict (Constitution IV).
func TestCompareUnknownComparator(t *testing.T) {
	eng := qualifierEngine(t, stubVerdictComparator{})
	if _, err := eng.Compare(context.Background(), "web", "nope", core.Evidence{}, nil, true); err == nil {
		t.Fatal("expected an error for an unknown comparator, got nil")
	}
}

// TestAggregateAttachesBoundedQualifier pins the aggregate sibling of the join: the
// CEL-aggregate path (the runs satisfy) is completeness-sensitive, so a bounded
// target carries the qualifier and a spawned target does not.
func TestAggregateAttachesBoundedQualifier(t *testing.T) {
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	evs := []core.Evidence{{RunID: "r1", Trace: tr}, {RunID: "r2", Trace: tr}}
	tests := []struct {
		name      string
		target    string
		sensitive bool
		wantQual  bool
	}{
		{name: "bounded_sensitive_attaches", target: "web", sensitive: true, wantQual: true},
		{name: "spawned_sensitive_no_qualifier", target: "cli", sensitive: true, wantQual: false},
		{name: "bounded_non_sensitive_no_qualifier", target: "web", sensitive: false, wantQual: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := qualifierEngine(t, stubVerdictComparator{})
			v, err := eng.Aggregate(context.Background(), tt.target, "aggregate-cel", evs, comparator.AggregateCELExpectation{Expr: "count(r, r.failed) == 0"}, tt.sensitive)
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			gotQual := len(v.Qualifiers) > 0
			if gotQual != tt.wantQual {
				t.Fatalf("Qualifiers=%v, wantQual=%v", v.Qualifiers, tt.wantQual)
			}
			if tt.wantQual && v.Qualifiers[0] != wantQualifier5s {
				t.Fatalf("Qualifiers[0] = %q, want %q", v.Qualifiers[0], wantQualifier5s)
			}
		})
	}
}

// TestAggregateUnknownComparator proves Aggregate hard-errors on an unregistered
// aggregate comparator name.
func TestAggregateUnknownComparator(t *testing.T) {
	eng := qualifierEngine(t, stubVerdictComparator{})
	if _, err := eng.Aggregate(context.Background(), "web", "nope", nil, nil, true); err == nil {
		t.Fatal("expected an error for an unknown aggregate comparator, got nil")
	}
}

// wantLedgerQualifier is the ledger-mode completeness qualifier: ledger mode proves
// every routed message was processed, but not that spans outside the ledger (e.g. a
// handler's downstream HTTP call exported late by another service) all arrived, and
// it has no settle window to name.
const wantLedgerQualifier = "trace-completeness: message ledger closed (every routed message processed); spans outside the ledger are bounded by the stability gate only"

// TestCompareLedgerQualifier pins the ledger-mode qualifier: a completeness-sensitive
// verdict on a ledger-mode target carries the ledger qualifier (never the settle
// window text) on request-scoped AND spawned targets, on pass and fail; a
// non-sensitive verdict carries none.
func TestCompareLedgerQualifier(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		verdict   core.Verdict
		sensitive bool
		pinned    bool // engine pinned to a saved run (known-complete evidence)
		aggregate bool // drive Aggregate (CEL over runs) instead of Compare
		oneFailed bool // Aggregate: the second sample failed resolution (Failed, no trace)
		want      []string
	}{
		// A Failed sample's ledger never closed (resolution failed), so claiming
		// "message ledger closed" over the sample set would be false.
		{name: "aggregate_ledger_failed_sample_no_qualifier", target: "web-ledger", sensitive: true, aggregate: true, oneFailed: true},
		// The bounded (settle) qualifier names the window, not a closure: unchanged.
		{name: "aggregate_settle_failed_sample_keeps_qualifier", target: "web", sensitive: true, aggregate: true, oneFailed: true, want: []string{wantQualifier5s}},
		{name: "request_scoped_ledger_pass", target: "web-ledger", verdict: core.Verdict{Pass: true}, sensitive: true, want: []string{wantLedgerQualifier}},
		{name: "request_scoped_ledger_fail", target: "web-ledger", verdict: core.Verdict{Reasons: []string{"nope"}}, sensitive: true, want: []string{wantLedgerQualifier}},
		{name: "spawned_ledger_pass", target: "cli-ledger", verdict: core.Verdict{Pass: true}, sensitive: true, want: []string{wantLedgerQualifier}},
		{name: "ledger_non_sensitive_no_qualifier", target: "web-ledger", verdict: core.Verdict{Pass: true}, sensitive: false},
		// Known-complete (pinned) evidence is exact: no qualifier, ledger mode included.
		{name: "pinned_ledger_no_qualifier", target: "web-ledger", verdict: core.Verdict{Pass: true}, sensitive: true, pinned: true},
		{name: "aggregate_ledger_sensitive", target: "web-ledger", sensitive: true, aggregate: true, want: []string{wantLedgerQualifier}},
		{name: "aggregate_spawned_ledger_sensitive", target: "cli-ledger", sensitive: true, aggregate: true, want: []string{wantLedgerQualifier}},
		{name: "aggregate_pinned_ledger_no_qualifier", target: "web-ledger", sensitive: true, aggregate: true, pinned: true},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	evs := []core.Evidence{{RunID: "r1", Trace: tr}, {RunID: "r2", Trace: tr}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := qualifierEngine(t, stubVerdictComparator{v: tt.verdict})
			if tt.pinned {
				eng.PinRun("saved-run")
			}
			var v core.Verdict
			var err error
			if tt.aggregate {
				samples := evs
				if tt.oneFailed {
					samples = []core.Evidence{evs[0], {RunID: "r2", Failed: true, FailureKind: "resolve", FailureMsg: "ledger open within 100ms"}}
				}
				v, err = eng.Aggregate(context.Background(), tt.target, "aggregate-cel", samples, comparator.AggregateCELExpectation{Expr: "count(r, r.failed) == 0"}, tt.sensitive)
			} else {
				v, err = eng.Compare(context.Background(), tt.target, "stub-verdict", core.Evidence{}, nil, tt.sensitive)
			}
			if err != nil {
				t.Fatalf("compare: %v", err)
			}
			if !slices.Equal(v.Qualifiers, tt.want) {
				t.Fatalf("Qualifiers = %q, want %q", v.Qualifiers, tt.want)
			}
		})
	}
}
