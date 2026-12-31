package comparator

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/store"
	"github.com/thetonymaster/mentat/internal/trace"
)

func TestCELName(t *testing.T) {
	if got := NewCEL(nil).Name(); got != "cel" {
		t.Fatalf("Name() = %q, want %q", got, "cel")
	}
}

func TestCELWrongExpectationType(t *testing.T) {
	_, err := NewCEL(nil).Compare(context.Background(), core.Evidence{}, "not a CELExpectation")
	if err == nil {
		t.Fatal("want error for wrong expectation type, got nil")
	}
}

func TestCELOutputVars(t *testing.T) {
	tests := []struct {
		name      string
		expr      string
		out       core.Output
		wantPass  bool
		reasonSub string // substring required in the failure reason (when !wantPass)
	}{
		{name: "status pass", expr: `status == 201`, out: core.Output{Status: 201}, wantPass: true},
		{name: "status fail shows value", expr: `status == 200`, out: core.Output{Status: 201}, wantPass: false, reasonSub: "status=201"},
		{name: "exitCode pass", expr: `exitCode == 0`, out: core.Output{ExitCode: 0}, wantPass: true},
		{name: "answer contains macro", expr: `answer.contains("revenue")`, out: core.Output{Answer: "Q3 revenue up"}, wantPass: true},
		{name: "bodyText startsWith", expr: `bodyText.startsWith("{")`, out: core.Output{Body: []byte(`{"a":1}`)}, wantPass: true},
		{name: "compound fail shows offending value", expr: `status == 201 && exitCode == 0`, out: core.Output{Status: 500, ExitCode: 0}, wantPass: false, reasonSub: "status=500"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ev := core.Evidence{Output: tt.out}
			v, err := NewCEL(nil).Compare(context.Background(), ev, CELExpectation{Expr: tt.expr})
			if err != nil {
				t.Fatalf("Compare(%q): %v", tt.expr, err)
			}
			if v.Pass != tt.wantPass {
				t.Fatalf("Pass=%v want %v; reasons=%v", v.Pass, tt.wantPass, v.Reasons)
			}
			if tt.reasonSub != "" {
				if len(v.Reasons) == 0 || !strings.Contains(v.Reasons[0], tt.reasonSub) {
					t.Fatalf("want reason containing %q, got %v", tt.reasonSub, v.Reasons)
				}
			}
		})
	}
}

func TestCELTraceVars(t *testing.T) {
	tests := []struct {
		name      string
		dir       string
		fixture   string
		expr      string
		wantPass  bool
		reasonSub string
	}{
		{name: "tokens under cap (researchbot happy 1800)", dir: "researchbot", fixture: "happy.json", expr: `tokens < 5000`, wantPass: true},
		{name: "tokens over cap (over_budget) shows value", dir: "researchbot", fixture: "over_budget.json", expr: `tokens < 5000`, wantPass: false, reasonSub: "tokens="},
		{name: "cost under cap (researchbot happy 0.018)", dir: "researchbot", fixture: "happy.json", expr: `cost < 1.0`, wantPass: true},
		{name: "tools present via macro", dir: "researchbot", fixture: "happy.json", expr: `"search" in tools && "summarize" in tools`, wantPass: true},
		{name: "errors zero (researchbot happy)", dir: "researchbot", fixture: "happy.json", expr: `errors == 0`, wantPass: true},
		{name: "services exclude legacy (orderflow happy)", dir: "orderflow", fixture: "happy.json", expr: `!("legacy-pricing" in services)`, wantPass: true},
		{name: "services include legacy (orderflow legacy_path) red", dir: "orderflow", fixture: "legacy_path.json", expr: `!("legacy-pricing" in services)`, wantPass: false, reasonSub: "services="},
		{name: "errors present (orderflow payment_decline)", dir: "orderflow", fixture: "payment_decline.json", expr: `errors > 0`, wantPass: true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			data, err := os.ReadFile("../../testdata/traces/" + tt.dir + "/" + tt.fixture)
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			tr, err := store.LoadFixture(data)
			if err != nil {
				t.Fatalf("parse fixture: %v", err)
			}
			ev := core.Evidence{Trace: tr}
			v, err := NewCEL(nil).Compare(context.Background(), ev, CELExpectation{Expr: tt.expr})
			if err != nil {
				t.Fatalf("Compare(%q): %v", tt.expr, err)
			}
			if v.Pass != tt.wantPass {
				t.Fatalf("Pass=%v want %v; reasons=%v", v.Pass, tt.wantPass, v.Reasons)
			}
			if tt.reasonSub != "" && (len(v.Reasons) == 0 || !strings.Contains(v.Reasons[0], tt.reasonSub)) {
				t.Fatalf("want reason containing %q, got %v", tt.reasonSub, v.Reasons)
			}
		})
	}
}

// TestCELCostAbsentHardError pins decision 1: referencing cost on a trace with
// no cost_usd is a hard error (reuses budgets' costSum), never a 0.0 fallback.
func TestCELCostAbsentHardError(t *testing.T) {
	tr := &trace.Trace{Spans: []*trace.Span{{
		Name:  "invoke_agent",
		Attrs: map[string]string{genai.Op: genai.OpInvokeAgent, genai.InTokens: "100"},
	}}}
	_, err := NewCEL(nil).Compare(context.Background(), core.Evidence{Trace: tr}, CELExpectation{Expr: `cost < 1.0`})
	if err == nil {
		t.Fatal("want hard error for cost-absent trace, got nil")
	}
	if !strings.Contains(err.Error(), "cost not available") {
		t.Fatalf("want 'cost not available' error, got %v", err)
	}
}

// TestCELTokensGuard: referencing tokens on a trace with no usage attribute is a hard
// error, and an expression that does not reference tokens never reaches the guard.
func TestCELTokensGuard(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		expr       string
		ev         core.Evidence
		wantErrSub string
	}{
		{name: "tokens referenced", expr: `tokens < 100`, ev: core.Evidence{Trace: httpOnlyTrace()}, wantErrSub: tokensGuardText},
		{name: "tokens not referenced", expr: `size(answer) > 0`, ev: core.Evidence{Trace: httpOnlyTrace(), Output: core.Output{Answer: "ok"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := NewCEL(nil).Compare(context.Background(), tt.ev, CELExpectation{Expr: tt.expr})
			if tt.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("Compare(%q): verdict = %+v, error = %v, want an error containing %q", tt.expr, v, err, tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Compare(%q): %v", tt.expr, err)
			}
			if !v.Pass {
				t.Fatalf("Compare(%q): want pass, got reasons %v", tt.expr, v.Reasons)
			}
		})
	}
}

// TestCELToolsGuard: referencing tools on a trace with no gen_ai operation is a hard
// error. An expression that does not reference tools never reaches the guard, and an
// instrumented agent that called no tools still reads a real empty list.
func TestCELToolsGuard(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		expr       string
		ev         core.Evidence
		wantErrSub string
	}{
		{name: "tools referenced", expr: `!("delete_db" in tools)`, ev: core.Evidence{Trace: httpOnlyTrace()}, wantErrSub: "cel: binding tools: " + toolsGuardText},
		{name: "tools not referenced", expr: `size(answer) > 0`, ev: core.Evidence{Trace: httpOnlyTrace(), Output: core.Output{Answer: "ok"}}},
		{name: "instrumented agent called no tools", expr: `size(tools) == 0`, ev: core.Evidence{Trace: traceWithTools()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := NewCEL(nil).Compare(context.Background(), tt.ev, CELExpectation{Expr: tt.expr})
			if tt.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("Compare(%q): verdict = %+v, error = %v, want an error containing %q", tt.expr, v, err, tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Compare(%q): %v", tt.expr, err)
			}
			if !v.Pass {
				t.Fatalf("Compare(%q): want pass, got reasons %v", tt.expr, v.Reasons)
			}
		})
	}
}

// TestCELLatencyCraftedTrace: goldens carry no timestamps (latencyMs==0), so
// latency is exercised with a hand-built trace that has real Start/End.
func TestCELLatencyCraftedTrace(t *testing.T) {
	now := time.Now()
	tr := &trace.Trace{Spans: []*trace.Span{{
		Name:  "invoke_agent",
		Start: now,
		End:   now.Add(50 * time.Millisecond),
		Attrs: map[string]string{genai.Op: genai.OpInvokeAgent},
	}}}
	v, err := NewCEL(nil).Compare(context.Background(), core.Evidence{Trace: tr}, CELExpectation{Expr: `latencyMs >= 50`})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if !v.Pass {
		t.Fatalf("want pass for latencyMs>=50; reasons=%v", v.Reasons)
	}
}

// TestCELNilTraceReferencedError: a referenced trace var with a nil Trace is a
// descriptive error, not a panic (no silent fallback).
func TestCELNilTraceReferencedError(t *testing.T) {
	_, err := NewCEL(nil).Compare(context.Background(), core.Evidence{}, CELExpectation{Expr: `tokens < 5000`})
	if err == nil {
		t.Fatal("want error when a trace var is referenced but Trace is nil, got nil")
	}
	if !strings.Contains(err.Error(), "evidence has no trace") {
		t.Fatalf("want error containing %q, got %v", "evidence has no trace", err)
	}
}

func TestCELBodyHandling(t *testing.T) {
	tests := []struct {
		name     string
		expr     string
		body     []byte
		wantPass bool
		wantErr  bool
		errSub   string
	}{
		{name: "valid json field match", expr: `body.status == "confirmed"`, body: []byte(`{"status":"confirmed"}`), wantPass: true},
		{name: "valid json field mismatch", expr: `body.status == "confirmed"`, body: []byte(`{"status":"declined"}`), wantPass: false},
		{name: "empty body binds null", expr: `body == null`, body: []byte(``), wantPass: true},
		{name: "invalid json referenced is hard error", expr: `body.x == 1`, body: []byte(`not json`), wantErr: true, errSub: "not valid JSON"},
		{name: "invalid json unreferenced is no error", expr: `status == 201`, body: []byte(`not json`), wantPass: true},
		{name: "numeric body field as double", expr: `body.count == 3.0`, body: []byte(`{"count":3}`), wantPass: true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ev := core.Evidence{Output: core.Output{Status: 201, Body: tt.body}}
			v, err := NewCEL(nil).Compare(context.Background(), ev, CELExpectation{Expr: tt.expr})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.errSub != "" && (err == nil || !strings.Contains(err.Error(), tt.errSub)) {
				t.Fatalf("want error containing %q, got %v", tt.errSub, err)
			}
			if !tt.wantErr && v.Pass != tt.wantPass {
				t.Fatalf("Pass=%v want %v; reasons=%v", v.Pass, tt.wantPass, v.Reasons)
			}
		})
	}
}

// TestCostParityBudgetsAndCEL pins spec §5: the cel `cost` variable and budgets
// derive the same value from the same trace + pricing table. The trace carries
// tokens + model but no emitted cost, so both must derive 30.0.
func TestCostParityBudgetsAndCEL(t *testing.T) {
	pricing := core.Pricing{"m": {InputPerMTok: 10, OutputPerMTok: 20}}
	tr := derivableTrace(1_000_000, 1_000_000, "m") // derives to $30.00
	ev := core.Evidence{Trace: tr}

	// budgets: $30.00 is within a $30.00 budget but over a $29.99 budget.
	within := floatPtr(30.0)
	over := floatPtr(29.99)
	if v, err := NewBudgets(pricing).Compare(context.Background(), ev, BudgetExpectation{MaxCostUSD: within}); err != nil || !v.Pass {
		t.Fatalf("budgets within: pass=%v err=%v", v.Pass, err)
	}
	if v, err := NewBudgets(pricing).Compare(context.Background(), ev, BudgetExpectation{MaxCostUSD: over}); err != nil || v.Pass {
		t.Fatalf("budgets over: pass=%v err=%v", v.Pass, err)
	}

	// cel: the same derived value satisfies `cost == 30.0`.
	if v, err := NewCEL(pricing).Compare(context.Background(), ev, CELExpectation{Expr: `cost == 30.0`}); err != nil || !v.Pass {
		t.Fatalf("cel cost==30.0: pass=%v err=%v reasons=%v", v.Pass, err, v.Reasons)
	}
}

func TestCELNeedsTrace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		expr    string
		want    bool
		wantErr string // fragment; empty means no error
	}{
		{name: "status", expr: `status == 200`},
		{name: "exit code", expr: `exitCode == 0`},
		{name: "body", expr: `body.id == "7"`},
		{name: "body text", expr: `bodyText == ""`},
		{name: "answer", expr: `answer == "x"`},
		{name: "no variable", expr: `true`},
		{name: "a trace variable's name in a string", expr: `answer == "tokens"`},
		{name: "a macro variable named like a trace variable", expr: `body.amounts.exists(cost, cost > 0.0)`},
		{name: "tokens", expr: `tokens < 10`, want: true},
		{name: "cost", expr: `cost < 0.5`, want: true},
		{name: "errors", expr: `errors == 0`, want: true},
		{name: "latency", expr: `latencyMs < 10`, want: true},
		{name: "tools", expr: `"search" in tools`, want: true},
		{name: "services", expr: `services.size() == 1`, want: true},
		{name: "response and trace", expr: `status == 200 || tokens < 10`, want: true},
		{name: "syntax error", expr: `status ==`, wantErr: `cel: compiling "status =="`},
		{name: "unknown variable", expr: `nope == 1`, wantErr: "undeclared reference to 'nope'"},
		{name: "not a bool", expr: `tokens`, wantErr: `cel: expression "tokens" must evaluate to bool`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, ok := NewCEL(nil).(interface{ NeedsTrace(string) (bool, error) })
			if !ok {
				t.Fatal("the cel comparator has no NeedsTrace method")
			}
			got, err := c.NeedsTrace(tt.expr)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("NeedsTrace(%q) = %v, %v; want %v", tt.expr, got, err, tt.want)
			}
		})
	}
}

// capturer is the part of the cel comparator that the chain steps save values with.
type capturer interface {
	CompileCapture(expr string) error
	Capture(expr string, out core.Output) (string, error)
}

func newCapturer(t *testing.T) capturer {
	t.Helper()
	c, ok := NewCEL(nil).(capturer)
	if !ok {
		t.Fatal("the cel comparator cannot capture")
	}
	return c
}

// TestCELCompileCapture: Capture refuses the same expressions, with the same error, so a
// caller that skipped the check cannot save a computed value.
func TestCELCompileCapture(t *testing.T) {
	t.Parallel()
	const notSelection = "capture must be a selection such as body.items[0].id"
	tests := []struct {
		name    string
		expr    string
		wantErr string // prefix; empty means the expression is accepted
	}{
		{name: "field", expr: `body.id`},
		{name: "index", expr: `body.items[0].id`},
		{name: "quoted key", expr: `body["order-id"]`},
		{name: "whole body", expr: `body`},
		{name: "status", expr: `status`},
		{name: "exit code", expr: `exitCode`},
		{name: "answer", expr: `answer`},
		{name: "body text", expr: `bodyText`},
		{name: "tokens", expr: `tokens`, wantErr: `references trace variable "tokens"`},
		{name: "element of a trace list", expr: `services[0]`, wantErr: `references trace variable "services"`},
		{name: "trace variable in an index", expr: `body.items[errors]`, wantErr: `references trace variable "errors"`},
		{name: "arithmetic", expr: `body.n * 2.0`, wantErr: notSelection},
		{name: "conversion", expr: `int(double(body.n))`, wantErr: notSelection},
		{name: "comparison", expr: `status == 201`, wantErr: notSelection},
		{name: "literal", expr: `"x"`, wantErr: notSelection},
		{name: "list literal", expr: `[1, 2]`, wantErr: notSelection},
		{name: "syntax error", expr: `body.`, wantErr: `cel: compiling "body."`},
		{name: "unknown variable", expr: `headers.id`, wantErr: `cel: compiling "headers.id"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := newCapturer(t)
			for range 2 { // the second call must not find a refused expression in a cache
				err := c.CompileCapture(tt.expr)
				if tt.wantErr == "" {
					if err != nil {
						t.Fatalf("CompileCapture(%q): %v", tt.expr, err)
					}
					continue
				}
				if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Fatalf("CompileCapture error = %v, want prefix %q", err, tt.wantErr)
				}
				got, cerr := c.Capture(tt.expr, core.Output{Body: []byte(`{"n":1,"items":[1]}`)})
				if cerr == nil || cerr.Error() != err.Error() || got != "" {
					t.Errorf("Capture = %q, %v; want the error %q", got, cerr, err)
				}
			}
		})
	}
}

func TestCELCompilePoll(t *testing.T) {
	t.Parallel()
	c, ok := NewCEL(nil).(interface{ CompilePoll(expr string) error })
	if !ok {
		t.Fatal("the cel comparator cannot check a poll condition")
	}
	tests := []struct {
		name    string
		expr    string
		wantErr string // prefix; empty means the condition is accepted
	}{
		{name: "response variables", expr: `status == 200 && body.status in ["shipped", "rejected"] && bodyText != answer`},
		{name: "computed value", expr: `size(body.items) > 2`},
		{name: "macro variable named like a trace variable", expr: `body.amounts.exists(cost, cost > 0.0)`},
		{name: "the trace variable next to such a macro", expr: `cost < 0.5 && body.amounts.exists(cost, cost > 0.0)`, wantErr: `references trace variable "cost"`},
		{name: "trace variable", expr: `body.done == true && tokens < 10`, wantErr: `references trace variable "tokens"`},
		{name: "trace list", expr: `"api" in services`, wantErr: `references trace variable "services"`},
		{name: "not a condition", expr: `status`, wantErr: `cel: expression "status" must evaluate to bool, got int`},
		{name: "syntax error", expr: `status ==`, wantErr: `cel: compiling "status =="`},
		{name: "unknown variable", expr: `stauts == 200`, wantErr: `cel: compiling "stauts == 200"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for range 2 { // an expression that `the run satisfies` accepts is cached, and still refused here
				err := c.CompilePoll(tt.expr)
				if (err == nil) != (tt.wantErr == "") || err != nil && !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Errorf("CompilePoll error = %v, want prefix %q", err, tt.wantErr)
				}
			}
		})
	}
}

func TestCELCapture(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		expr    string // empty means body.n
		body    string
		want    string
		wantErr string // fragment; empty means a value is captured
	}{
		{name: "string", body: `{"n":"abc"}`, want: "abc"},
		{name: "empty string", body: `{"n":""}`},
		{name: "string with JSON syntax", body: `{"n":"a\"b\\\u0041\n"}`, want: "a\"b\\A\n"},
		{name: "true", body: `{"n":true}`, want: "true"},
		{name: "false", body: `{"n":false}`, want: "false"},
		{name: "integer", body: `{"n":42}`, want: "42"},
		{name: "negative integer", body: `{"n":-42}`, want: "-42"},
		{name: "integer with a fraction part", body: `{"n":42.0}`, want: "42"},
		{name: "integer with an exponent", body: `{"n":1e2}`, want: "100"},
		{name: "integer that a double rounds", body: `{"n":9007199254740993}`, want: "9007199254740993"},
		{name: "the same with a fraction part", body: `{"n":9007199254740993.0}`, want: "9007199254740993"},
		{name: "largest integer", body: `{"n":9223372036854775807}`, want: "9223372036854775807"},
		{name: "smallest integer", body: `{"n":-9223372036854775808}`, want: "-9223372036854775808"},
		{name: "integer beyond int64", body: `{"n":9223372036854775808}`, wantErr: "is not an integer that fits in 64 bits"},
		{name: "fraction", body: `{"n":1.5}`, wantErr: "is not an integer that fits in 64 bits"},
		{name: "fraction that a double rounds away", body: `{"n":1.0000000000000001}`, wantErr: "is not an integer that fits in 64 bits"},
		{name: "number beyond a double", body: `{"n":1e400}`, wantErr: "is not an integer that fits in 64 bits"},
		{name: "number beyond a double, next to the value", body: `{"n":7,"price":1e400,"low":[-1e400]}`, want: "7"},
		{name: "number that cannot be saved, next to the value", body: `{"n":7,"price":1.5}`, want: "7"},
		{name: "null", body: `{"n":null}`, wantErr: "is null"},
		{name: "list", body: `{"n":[1,2]}`, wantErr: "is a list"},
		{name: "map", body: `{"n":{"a":1}}`, wantErr: "is a map"},
		{name: "whole body", expr: `body`, body: `{"n":1}`, wantErr: "is a map"},
		{name: "missing key", body: `{"m":1}`, wantErr: `cel: evaluating "body.n": no such key: n`},
		{name: "integer inside a list", expr: `body.items[1].id`, body: `{"items":[{"id":1},{"id":9007199254740993}]}`, want: "9007199254740993"},
		{name: "index out of range", expr: `body.items[1]`, body: `{"items":[1]}`, wantErr: `cel: evaluating "body.items[1]"`},
		{name: "quoted key", expr: `body["order-id"]`, body: `{"order-id":"o1"}`, want: "o1"},
		{name: "body that is a scalar", expr: `body`, body: `7`, want: "7"},
		{name: "body that is not JSON", body: `<html>`, wantErr: "cel: response body is not valid JSON"},
		{name: "text after the JSON", body: `{"n":1} {"n":2}`, wantErr: "cel: response body is not valid JSON"},
		{name: "empty body", body: " \n", wantErr: "cel: response body is empty"},
		{name: "body that is not JSON is not read", expr: `status`, body: `<html>`, want: "201"},
		{name: "body text", expr: `bodyText`, body: `<html>`, want: "<html>"},
		{name: "answer", expr: `answer`, want: "the answer"},
		{name: "exit code", expr: `exitCode`, want: "3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			expr := tt.expr
			if expr == "" {
				expr = `body.n`
			}
			got, err := newCapturer(t).Capture(expr, core.Output{Status: 201, ExitCode: 3, Answer: "the answer", Body: []byte(tt.body)})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || got != "" {
					t.Errorf("Capture = %q, %v; want an error containing %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("Capture = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// TestCELCaptureKeepsItsOwnPrograms: a capture and `the run satisfies` may use the same
// text, and each keeps its own rules about it.
func TestCELCaptureKeepsItsOwnPrograms(t *testing.T) {
	t.Parallel()
	const expr = `body.ok`
	out := core.Output{Body: []byte(`{"ok":true}`)}
	c := NewCEL(nil)
	if got, err := c.(capturer).Capture(expr, out); err != nil || got != "true" {
		t.Fatalf("Capture = %q, %v; want true", got, err)
	}
	const wantErr = `cel: expression "body.ok" must evaluate to bool`
	if _, err := c.Compare(context.Background(), core.Evidence{Output: out}, CELExpectation{Expr: expr}); err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Errorf("Compare error = %v, want one containing %q", err, wantErr)
	}
}
