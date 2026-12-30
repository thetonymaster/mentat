package comparator

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/trace"
)

// traceWithTools builds a minimal agent trace whose tool sequence is `tools`.
func traceWithTools(tools ...string) *trace.Trace {
	root := &trace.Span{Name: "invoke_agent", Attrs: map[string]string{genai.Op: genai.OpInvokeAgent}}
	spans := []*trace.Span{root}
	for _, tl := range tools {
		spans = append(spans, &trace.Span{Name: "tool " + tl, Attrs: map[string]string{genai.Op: genai.OpExecuteTool, genai.ToolName: tl}})
	}
	return &trace.Trace{Roots: []*trace.Span{root}, Spans: spans}
}

func evidence(tools ...string) core.Evidence {
	return core.Evidence{RunID: "r", Trace: traceWithTools(tools...), Output: core.Output{}}
}

func TestAggregateRateHappyPath(t *testing.T) {
	c := NewAggregateCEL(nil)
	evs := []core.Evidence{
		evidence("search", "summarize"),
		evidence("summarize"),
		evidence("search"),
		evidence("search", "summarize"),
	}
	tests := []struct {
		name     string
		expr     string
		wantPass bool
	}{
		{"rate met", `rate(r, "search" in r.tools) >= 0.75`, true},
		{"rate missed", `rate(r, "search" in r.tools) >= 0.8`, false},
		{"count failed zero", `count(r, r.failed) == 0`, true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			v, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: tt.expr})
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if v.Pass != tt.wantPass {
				t.Fatalf("Pass = %v, want %v (reasons %v)", v.Pass, tt.wantPass, v.Reasons)
			}
		})
	}
}

func TestAggregateReferenceGating(t *testing.T) {
	c := NewAggregateCEL(nil) // nil pricing
	evs := []core.Evidence{evidence("search"), evidence("search")}
	// tools-only expression must NOT compute cost/services (which would hard-error).
	v, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `rate(r, "search" in r.tools) >= 0.9`})
	if err != nil {
		t.Fatalf("tools-only aggregate must not error on absent cost/services: %v", err)
	}
	if !v.Pass {
		t.Fatalf("expected pass, reasons=%v", v.Reasons)
	}
	// referencing cost with no pricing + no cost data must be a HARD error (no silent fallback).
	if _, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `mean(r, r.cost) < 1.0`}); err == nil {
		t.Fatalf("expected a hard error binding cost when there is no pricing/cost data")
	}
}

func TestAggregateWrongExpectationType(t *testing.T) {
	c := NewAggregateCEL(nil)
	if _, err := c.Aggregate(context.Background(), nil, "nope"); err == nil {
		t.Fatalf("expected error for wrong expectation type")
	}
}

func failedEvidence(runID, kind string) core.Evidence {
	return core.Evidence{RunID: runID, Failed: true, FailureKind: kind}
}

func TestAggregateFailedSamples(t *testing.T) {
	c := NewAggregateCEL(nil)
	evs := []core.Evidence{
		evidence("search"),
		failedEvidence("r-bad", core.FailureKindResolve),
		evidence("search"),
	}

	// rate over r.failed works even though a run has no trace.
	v, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `rate(r, r.failed) < 0.5`})
	if err != nil {
		t.Fatalf("Aggregate(rate failed): %v", err)
	}
	if !v.Pass {
		t.Fatalf("rate(r, r.failed) < 0.5 should pass with 1/3 failed")
	}

	// scoped metric skips the failed run via short-circuit &&.
	v, err = c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `rate(r, !r.failed && "search" in r.tools) >= 0.66`})
	if err != nil {
		t.Fatalf("Aggregate(scoped): %v", err)
	}
	if !v.Pass {
		t.Fatalf("scoped rate should pass: 2/3 runs have search")
	}

	// UNscoped metric over a failed run is a hard error (missing key), not a guess.
	if _, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `mean(r, r.latencyMs) < 9999.0`}); err == nil {
		t.Fatalf("expected hard error for metric over a failed run")
	}
}

func TestAggregateReasonHasPerRunTable(t *testing.T) {
	c := NewAggregateCEL(nil)
	evs := []core.Evidence{evidence("summarize"), failedEvidence("r-2", core.FailureKindDriver)}
	v, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `rate(r, !r.failed && "search" in r.tools) >= 0.9`})
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if v.Pass {
		t.Fatalf("expected fail")
	}
	reason := v.Reasons[0]
	// canonical expression: new message shows computed-vs-expected + value column, not the raw expr.
	for _, sub := range []string{"r-2", "driver", "run", "value", "rate = ", "want >="} {
		if !strings.Contains(reason, sub) {
			t.Fatalf("reason %q missing %q", reason, sub)
		}
	}
}

// TestAggregateBoundaryBindingGuard pins R4 rule 3 (A6): boundary fields bind only
// from a real Output. A resolve-failed sample retains its Output so its boundary
// fields are usable; a driver-failed sample has no real Output, so an expression
// referencing a boundary field over it is a hard error (never a fabricated zero).
func TestAggregateBoundaryBindingGuard(t *testing.T) {
	c := NewAggregateCEL(nil)
	tests := []struct {
		name        string
		evs         []core.Evidence
		expr        string
		wantErr     bool
		wantPass    bool
		errContains []string
	}{
		{
			name: "resolve-failed sample binds boundary status from retained Output",
			evs: []core.Evidence{
				{RunID: "a", Output: core.Output{Status: 200}},
				{RunID: "b", Failed: true, FailureKind: core.FailureKindResolve, Output: core.Output{Status: 200}},
			},
			expr:     `rate(r, r.status == 200) >= 1.0`,
			wantPass: true,
		},
		{
			name: "driver-failed sample + boundary reference is a hard error",
			evs: []core.Evidence{
				{RunID: "a", Output: core.Output{Status: 200}},
				{RunID: "bad-run", Failed: true, FailureKind: core.FailureKindDriver, FailureMsg: `engine: drive "x": boom`},
			},
			expr:        `rate(r, r.status == 200) >= 1.0`,
			wantErr:     true,
			errContains: []string{"bad-run", "r.failed", "no boundary output"},
		},
		{
			name: "driver-failed sample without boundary reference still computes",
			evs: []core.Evidence{
				evidence("search"),
				{RunID: "bad", Failed: true, FailureKind: core.FailureKindDriver},
			},
			expr:     `count(r, r.failed) == 1`,
			wantPass: true,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			v, err := c.Aggregate(context.Background(), tt.evs, AggregateCELExpectation{Expr: tt.expr})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantErr {
				for _, sub := range tt.errContains {
					if !strings.Contains(err.Error(), sub) {
						t.Fatalf("error %q missing %q", err.Error(), sub)
					}
				}
				return
			}
			if v.Pass != tt.wantPass {
				t.Fatalf("Pass=%v want %v (reasons %v)", v.Pass, tt.wantPass, v.Reasons)
			}
		})
	}
}

// boundarySample is [200 ok, driver-failed, 500 ok]: run 1 never produced an Output.
func boundarySample() []core.Evidence {
	return []core.Evidence{
		{RunID: "ok-200", Output: core.Output{Status: 200, Answer: "yes"}},
		{RunID: "bad-run", Failed: true, FailureKind: core.FailureKindDriver, FailureMsg: `engine: drive "x": boom`},
		{RunID: "ok-500", Output: core.Output{Status: 500, Answer: "no"}},
	}
}

// TestAggregateBoundaryGuardHonored pins the escape hatch R4 rule 3 advertises: an
// expression that consults failed/failureKind may read boundary fields over a sample
// containing a driver-failed run, and the verdict plus Detail come from evaluation.
func TestAggregateBoundaryGuardHonored(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		expr       string
		wantPass   bool
		wantDetail *core.AggregateDetail // nil for a non-canonical expression; Expr filled from expr
	}{
		{
			name:       "r.failed guard passes",
			expr:       `rate(r, !r.failed && r.status == 200) >= 0.3`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "rate", Op: ">=", Computed: 1.0 / 3.0, Expected: 0.3, PerRun: []float64{1, 0, 0}},
		},
		{
			name:       "r.failed guard fails by verdict",
			expr:       `rate(r, !r.failed && r.status == 200) >= 0.5`,
			wantDetail: &core.AggregateDetail{Macro: "rate", Op: ">=", Computed: 1.0 / 3.0, Expected: 0.5, PerRun: []float64{1, 0, 0}},
		},
		{
			name:       "failureKind guard, reversed operands",
			expr:       `1 == count(r, r.failureKind != "driver" && r.answer == "yes")`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "count", Op: "==", Computed: 1, Expected: 1, PerRun: []float64{1, 0, 0}},
		},
		{
			name:       "guard written after the read",
			expr:       `count(r, r.status == 200 && !r.failed) == 1`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "count", Op: "==", Computed: 1, Expected: 1, PerRun: []float64{1, 0, 0}},
		},
		{
			name:       "ternary guard in a numeric macro",
			expr:       `max(r, r.failed ? 0 : r.status) < 500`,
			wantDetail: &core.AggregateDetail{Macro: "max", Op: "<", Computed: 500, Expected: 500, PerRun: []float64{200, 0, 500}},
		},
		{
			name:       "guard around a nested macro",
			expr:       `count(r, !r.failed && [200, 201].exists(s, s == r.status)) == 1`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "count", Op: "==", Computed: 1, Expected: 1, PerRun: []float64{1, 0, 0}},
		},
		{
			// Unbound, not null or zero: presence is false on the driver-failed run only.
			name:       "boundary field is absent on the driver-failed run",
			expr:       `count(r, r.failed && has(r.exitCode)) == 0`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "count", Op: "==", Computed: 0, Expected: 0, PerRun: []float64{0, 0, 0}},
		},
		{
			name:       "indexed guard, selected read",
			expr:       `rate(r, !r["failed"] && r.status == 200) >= 0.3`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "rate", Op: ">=", Computed: 1.0 / 3.0, Expected: 0.3, PerRun: []float64{1, 0, 0}},
		},
		{
			name:       "indexed failureKind guard, indexed read",
			expr:       `count(r, r["failureKind"] != "driver" && r["answer"] == "yes") == 1`,
			wantPass:   true,
			wantDetail: &core.AggregateDetail{Macro: "count", Op: "==", Computed: 1, Expected: 1, PerRun: []float64{1, 0, 0}},
		},
		{name: "runs.all guarded passes", expr: `runs.all(r, r.failed || r.status >= 200)`, wantPass: true},
		{name: "runs.all guarded fails by verdict", expr: `runs.all(r, r.failed || r.status == 200)`},
		{name: "runs.exists guarded fails by verdict", expr: `runs.exists(r, !r.failed && r.status == 404)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := NewAggregateCEL(nil).Aggregate(context.Background(), boundarySample(), AggregateCELExpectation{Expr: tt.expr})
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if v.Pass != tt.wantPass {
				t.Fatalf("Pass = %v, want %v (reasons %v)", v.Pass, tt.wantPass, v.Reasons)
			}
			if !tt.wantPass && len(v.Reasons) == 0 {
				t.Errorf("failing verdict carries no reason")
			}
			if tt.wantDetail != nil {
				tt.wantDetail.Expr = tt.expr
			}
			if !reflect.DeepEqual(v.Detail, tt.wantDetail) {
				t.Errorf("Detail = %+v, want %+v", v.Detail, tt.wantDetail)
			}
		})
	}
}

// TestAggregateBoundaryGuardIneffective pins the error when an expression mentions
// failed/failureKind but still reads a boundary field of a driver-failed run: CEL's own
// "no such key" names neither the run nor the cause. An evaluation failure with any other
// cause must not be blamed on missing boundary output.
func TestAggregateBoundaryGuardIneffective(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		evs     []core.Evidence
		expr    string
		want    []string
		wantNot []string
	}{
		{
			name: "guard on the wrong side of a disjunction",
			evs:  boundarySample(),
			expr: `rate(r, !r.failed || r.status == 200) >= 0.5`,
			want: []string{"run 1 (bad-run) has no boundary output", "boom", `"status"`, "no such key: status"},
		},
		{
			name: "guard on the wrong branch of a ternary",
			evs:  boundarySample(),
			expr: `mean(r, r.failed ? r.exitCode : 0) < 1.0`,
			want: []string{"run 1 (bad-run) has no boundary output", `"exitCode"`, "no such key: exitCode"},
		},
		{
			name: "guard in a separate runs.all does not cover the read",
			evs:  boundarySample(),
			expr: `runs.exists(r, r.failed) && runs.all(r, r.bodyText == "")`,
			want: []string{"run 1 (bad-run) has no boundary output", `"bodyText"`, "no such key: bodyText"},
		},
		{
			name: "every driver-failed run is listed, with the kind standing in for a missing message",
			evs: append(boundarySample(),
				core.Evidence{RunID: "kept", Failed: true, FailureKind: core.FailureKindResolve, Output: core.Output{Status: 200}},
				failedEvidence("bad-two", core.FailureKindDriver)),
			expr:    `rate(r, !r.failed || r.status == 200) >= 0.5`,
			want:    []string{"run 1 (bad-run)", "run 4 (bad-two) has no boundary output (driver failed: driver)"},
			wantNot: []string{"kept", "ok-200"},
		},
		{
			name: "computed key that static field detection cannot see",
			evs:  boundarySample(),
			expr: `rate(r, r["sta" + "tus"] == 200) >= 0.5`,
			want: []string{"run 1 (bad-run) has no boundary output", `"status"`},
		},
		{
			name:    "missing trace field on the driver-failed run is not blamed on the boundary",
			evs:     boundarySample()[1:2],
			expr:    `rate(r, (!r.failed && r.status == 200) || r.latencyMs < 10) >= 0.5`,
			want:    []string{"no such key: latencyMs"},
			wantNot: []string{"boundary output", "effective r.failed guard"},
		},
		{
			name:    "division by zero is not blamed on the boundary",
			evs:     boundarySample(),
			expr:    `sum(r, r.failed ? 1 / 0 : r.status) > 0`,
			want:    []string{"division by zero"},
			wantNot: []string{"boundary output", "effective r.failed guard"},
		},
		{
			name:    "missing status key with no driver-failed run is not blamed on one",
			evs:     boundarySample()[:1],
			expr:    `rate(r, !r.failed && {"other": 1}["status"] == 1) >= 0.5`,
			want:    []string{"no such key: status"},
			wantNot: []string{"boundary output", "effective r.failed guard"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := NewAggregateCEL(nil).Aggregate(context.Background(), tt.evs, AggregateCELExpectation{Expr: tt.expr})
			if err == nil {
				t.Fatalf("want an error, got verdict %+v", v)
			}
			for _, sub := range tt.want {
				if !strings.Contains(err.Error(), sub) {
					t.Errorf("error %q missing %q", err, sub)
				}
			}
			for _, sub := range tt.wantNot {
				if strings.Contains(err.Error(), sub) {
					t.Errorf("error %q must not contain %q", err, sub)
				}
			}
		})
	}
}

// TestAggregateBoundaryUnguardedStaysStatic pins that an expression mentioning neither
// failed nor failureKind is refused before evaluation, even where CEL would short-circuit
// past the driver-failed run and return a verdict.
func TestAggregateBoundaryUnguardedStaysStatic(t *testing.T) {
	t.Parallel()
	const want = `aggregate-cel: run 1 (bad-run) has no boundary output (driver failed: engine: drive "x": boom); guard with r.failed or fix the run`
	for _, expr := range []string{
		`rate(r, r.status == 200) >= 0.5`,
		`mean(r, r.exitCode) < 1.0`,
		`count(r, r.answer == "yes") == 1`,
		`rate(r, has(r.bodyText)) >= 0.5`,
		`runs.exists(r, r.status == 200)`, // run 0 already satisfies it
		`runs.all(r, r.status == 500)`,    // run 0 already refutes it
		`rate(r, r["status"] == 200) >= 0.5`,
		`runs.exists(r, r["status"] == 200)`, // run 0 already satisfies it
		`runs.all(r, r["exitCode"] == 1)`,    // run 0 already refutes it
	} {
		t.Run(expr, func(t *testing.T) {
			t.Parallel()
			v, err := NewAggregateCEL(nil).Aggregate(context.Background(), boundarySample(), AggregateCELExpectation{Expr: expr})
			if err == nil {
				t.Fatalf("want an error, got verdict %+v", v)
			}
			if err.Error() != want {
				t.Errorf("error = %q, want %q", err, want)
			}
		})
	}
}

func TestAggregateCELName(t *testing.T) {
	if n := NewAggregateCEL(nil).Name(); n != "aggregate-cel" {
		t.Fatalf("Name() = %q, want aggregate-cel", n)
	}
}

func TestAggregateCELCompileMalformed(t *testing.T) {
	c, ok := NewAggregateCEL(nil).(interface{ Compile(string) error })
	if !ok {
		t.Fatalf("aggregate-cel must expose Compile")
	}
	if err := c.Compile("this is not valid cel +++"); err == nil {
		t.Fatalf("expected a compile error for a malformed expression")
	}
}

func TestAggregateCEL_Detail(t *testing.T) {
	c := NewAggregateCEL(nil)
	evs := []core.Evidence{
		{RunID: "a", Output: core.Output{Status: 200}},
		{RunID: "b", Failed: true, FailureKind: core.FailureKindResolve},
		{RunID: "c", Output: core.Output{Status: 200}},
	}
	tests := []struct {
		name          string
		expr          string
		wantPass      bool
		wantDetailNil bool
		wantMacro     string
		wantOp        string
		wantExpected  float64
	}{
		// rate(r, !r.failed) = 2/3 ≈ 0.667; assertion >= 0.8 -> FAIL, but Detail still set.
		{"failing canonical carries detail", `rate(r, !r.failed) >= 0.8`, false, false, "rate", ">=", 0.8},
		// Passing canonical assertion also carries Detail.
		{"passing canonical carries detail", `rate(r, !r.failed) >= 0.5`, true, false, "rate", ">=", 0.5},
		// Non-canonical -> Detail nil.
		{"non-canonical -> nil detail", `count(r, r.failed) == 0 && count(r, !r.failed) == 3`, false, true, "", "", 0},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			v, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: tt.expr})
			if err != nil {
				t.Fatalf("aggregate: %v", err)
			}
			if v.Pass != tt.wantPass {
				t.Fatalf("Pass = %v, want %v (reasons %v)", v.Pass, tt.wantPass, v.Reasons)
			}
			if tt.wantDetailNil {
				if v.Detail != nil {
					t.Errorf("want nil Detail, got %+v", v.Detail)
				}
				return
			}
			if v.Detail == nil {
				t.Fatalf("want Detail populated")
			}
			if v.Detail.Macro != tt.wantMacro || v.Detail.Op != tt.wantOp || v.Detail.Expected != tt.wantExpected {
				t.Errorf("detail = %+v", v.Detail)
			}
			if v.Detail.Expr != tt.expr {
				t.Errorf("expr = %q, want %q", v.Detail.Expr, tt.expr)
			}
		})
	}
}

func TestAggregateReason(t *testing.T) {
	evs := []core.Evidence{
		{RunID: "aaa", Output: core.Output{Status: 200}},
		{RunID: "bbb", Failed: true, FailureKind: core.FailureKindResolve},
	}
	tests := []struct {
		name        string
		expr        string
		detail      *core.AggregateDetail
		wantContain []string
		wantAbsent  []string
	}{
		{
			name: "canonical -> computed-vs-expected + value column",
			expr: `rate(r, !r.failed) >= 0.8`,
			detail: &core.AggregateDetail{
				Expr: `rate(r, !r.failed) >= 0.8`, Macro: "rate", Op: ">=",
				Computed: 0.5, Expected: 0.8, PerRun: []float64{1, 0},
			},
			// A value entry per run: both run ids appear, and the failed run carries
			// its kind alongside its per-run value column.
			wantContain: []string{"rate = 0.50, want >= 0.80", "value", "aaa", "bbb", "resolve"},
		},
		{
			name:   "nil detail -> legacy message",
			expr:   `count(r, r.failed) == 0 && true`,
			detail: nil,
			// The non-canonical branch embeds the raw expression verbatim (no
			// computed-vs-expected) so the reader can still see what was asserted.
			wantContain: []string{"aggregate false:", "count(r, r.failed) == 0 && true"},
			wantAbsent:  []string{"want"},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got := aggregateReason(tt.expr, evs, tt.detail)
			for _, sub := range tt.wantContain {
				if !strings.Contains(got, sub) {
					t.Errorf("missing %q:\n%s", sub, got)
				}
			}
			for _, sub := range tt.wantAbsent {
				if strings.Contains(got, sub) {
					t.Errorf("unexpected %q present:\n%s", sub, got)
				}
			}
		})
	}
}

func TestAggregateToolBindingError(t *testing.T) {
	// an execute_tool span with no tool name makes toolSequence hard-error when
	// `tools` is referenced — a binding error must propagate, not be swallowed.
	badTrace := &trace.Trace{
		Roots: []*trace.Span{{Name: "invoke_agent", Attrs: map[string]string{genai.Op: genai.OpInvokeAgent}}},
		Spans: []*trace.Span{
			{Name: "invoke_agent", Attrs: map[string]string{genai.Op: genai.OpInvokeAgent}},
			{Name: "tool", Attrs: map[string]string{genai.Op: genai.OpExecuteTool}}, // missing tool name
		},
	}
	c := NewAggregateCEL(nil)
	evs := []core.Evidence{{RunID: "r", Trace: badTrace}}
	if _, err := c.Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: `count(r, "x" in r.tools) == 0`}); err == nil {
		t.Fatalf("expected a hard error from toolSequence on a tool span missing its name")
	}
}

// TestAggregateCELTokensGuard: one non-failed run without usage fails the whole
// expression, while a failed run binds no tokens and so never reaches the guard.
func TestAggregateCELTokensGuard(t *testing.T) {
	t.Parallel()
	const expr = `runs.filter(r, !r.failed).all(r, r.tokens < 100)`
	tests := []struct {
		name       string
		runB       core.Evidence
		wantErrSub string
	}{
		{name: "non-failed run without usage", runB: core.Evidence{RunID: "b", Trace: httpOnlyTrace()}, wantErrSub: tokensGuardText},
		{name: "failed run is skipped", runB: failedEvidence("b", core.FailureKindDriver)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			evs := []core.Evidence{{RunID: "a", Trace: tokenTrace(10, 5)}, tt.runB}
			v, err := NewAggregateCEL(nil).Aggregate(context.Background(), evs, AggregateCELExpectation{Expr: expr})
			if tt.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("Aggregate: verdict = %+v, error = %v, want an error containing %q", v, err, tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if !v.Pass {
				t.Fatalf("Aggregate: want pass, got reasons %v", v.Reasons)
			}
		})
	}
}

// TestAggregateCELToolsGuard: one non-failed run with no gen_ai operation fails the whole
// expression that reads r.tools. An expression that does not read it never reaches the
// guard, and an instrumented run that called no tools still reads a real empty list.
func TestAggregateCELToolsGuard(t *testing.T) {
	t.Parallel()
	uninstrumented := core.Evidence{RunID: "a", Trace: httpOnlyTrace(), Output: core.Output{Status: 200}}
	tests := []struct {
		name       string
		expr       string
		evs        []core.Evidence
		wantErrSub string
	}{
		{name: "tools referenced", expr: `runs.all(r, !("x" in r.tools))`, evs: []core.Evidence{uninstrumented}, wantErrSub: "binding tools: " + toolsGuardText},
		{name: "one uninstrumented run among healthy ones", expr: `runs.all(r, !("x" in r.tools))`, evs: []core.Evidence{evidence("search"), uninstrumented}, wantErrSub: "binding tools: " + toolsGuardText},
		{name: "failed run is skipped", expr: `runs.filter(r, !r.failed).all(r, !("x" in r.tools))`, evs: []core.Evidence{evidence("search"), failedEvidence("b", core.FailureKindDriver)}},
		{name: "tools not referenced", expr: `runs.all(r, r.status == 200)`, evs: []core.Evidence{uninstrumented}},
		{name: "instrumented agent called no tools", expr: `runs.all(r, size(r.tools) == 0)`, evs: []core.Evidence{evidence()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := NewAggregateCEL(nil).Aggregate(context.Background(), tt.evs, AggregateCELExpectation{Expr: tt.expr})
			if tt.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("Aggregate(%q): verdict = %+v, error = %v, want an error containing %q", tt.expr, v, err, tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Aggregate(%q): %v", tt.expr, err)
			}
			if !v.Pass {
				t.Fatalf("Aggregate(%q): want pass, got reasons %v", tt.expr, v.Reasons)
			}
		})
	}
}
