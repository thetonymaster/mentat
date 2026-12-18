package comparator

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/trace"
)

// usageSpan builds a linked span. attrs is key, value, key, value...
func usageSpan(id, parent, op string, attrs ...string) *trace.Span {
	m := map[string]string{genai.Op: op}
	for i := 0; i < len(attrs); i += 2 {
		m[attrs[i]] = attrs[i+1]
	}
	return &trace.Span{ID: id, ParentID: parent, Name: id, Attrs: m}
}

func toks(in, out string) []string { return []string{genai.InTokens, in, genai.OutTokens, out} }

func with(base []string, extra ...string) []string {
	return append(append([]string{}, base...), extra...)
}

func usageTrace(spans ...*trace.Span) *trace.Trace { return &trace.Trace{Spans: spans} }

// maxInt is the largest count an int holds, as an attribute value.
var maxInt = strconv.Itoa(math.MaxInt)

const (
	agentOp = genai.OpInvokeAgent
	chatOp  = genai.OpChat
	toolOp  = genai.OpExecuteTool
)

// TestNestedTokens pins the counting rule: a span's tokens either restate the
// tokens below it (counted once) or the trace is an error.
func TestNestedTokens(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		tr      *trace.Trace
		wantIn  int
		wantOut int
		errSubs []string
	}{
		{
			name: "three levels repeat one call",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("994", "48")...),
				usageSpan("chat", "run", chatOp, toks("994", "48")...),
				usageSpan("request", "chat", chatOp, toks("994", "48")...),
			),
			wantIn: 994, wantOut: 48,
		},
		{
			name: "children listed before their parent",
			tr: usageTrace(
				usageSpan("request", "chat", chatOp, toks("994", "48")...),
				usageSpan("chat", "run", chatOp, toks("994", "48")...),
				usageSpan("run", "", agentOp, toks("994", "48")...),
			),
			wantIn: 994, wantOut: 48,
		},
		{
			name: "only the agent carries tokens",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("1200", "600")...),
				usageSpan("chat", "run", chatOp),
			),
			wantIn: 1200, wantOut: 600,
		},
		{
			name: "sibling calls add up under a matching total",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("300", "30")...),
				usageSpan("chat1", "run", chatOp, toks("100", "10")...),
				usageSpan("chat2", "run", chatOp, toks("200", "20")...),
			),
			wantIn: 300, wantOut: 30,
		},
		{
			name: "identical siblings are two calls",
			tr: usageTrace(
				usageSpan("run", "", agentOp),
				usageSpan("chat1", "run", chatOp, toks("100", "10")...),
				usageSpan("chat2", "run", chatOp, toks("100", "10")...),
			),
			wantIn: 200, wantOut: 20,
		},
		{
			name: "several roots add up",
			tr: usageTrace(
				usageSpan("run1", "", agentOp, toks("100", "10")...),
				usageSpan("chat1", "run1", chatOp, toks("100", "10")...),
				usageSpan("run2", "not-in-trace", agentOp, toks("100", "10")...),
			),
			wantIn: 200, wantOut: 20,
		},
		{
			name: "total that includes the sub-agent",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("150", "15")...),
				usageSpan("chat", "run", chatOp, toks("100", "10")...),
				usageSpan("tool", "run", toolOp),
				usageSpan("sub", "tool", agentOp, toks("50", "5")...),
				usageSpan("subchat", "sub", chatOp, toks("50", "5")...),
			),
			wantIn: 150, wantOut: 15,
		},
		{
			name: "total that leaves the sub-agent out",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("100", "10")...),
				usageSpan("chat", "run", chatOp, toks("100", "10")...),
				usageSpan("tool", "run", toolOp),
				usageSpan("sub", "tool", agentOp, toks("50", "5")...),
				usageSpan("subchat", "sub", chatOp, toks("50", "5")...),
			),
			wantIn: 150, wantOut: 15,
		},
		{
			name: "parent above its children is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("500", "10")...),
				usageSpan("chat", "run", chatOp, toks("100", "10")...),
			),
			errSubs: []string{`span[0] ("run")`, genai.InTokens, "500", "100"},
		},
		{
			name: "parent below its children is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("100", "10")...),
				usageSpan("chat1", "run", chatOp, toks("100", "10")...),
				usageSpan("chat2", "run", chatOp, toks("100", "20")...),
			),
			errSubs: []string{`span[0] ("run")`, "100", "200"},
		},
		{
			name: "output mismatch alone is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("100", "11")...),
				usageSpan("chat", "run", chatOp, toks("100", "10")...),
			),
			errSubs: []string{genai.OutTokens, "11", "10"},
		},
		{
			name: "agent total that matches neither scope is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("120", "10")...),
				usageSpan("chat", "run", chatOp, toks("100", "10")...),
				usageSpan("sub", "run", agentOp, toks("50", "5")...),
			),
			errSubs: []string{"120", "150", "100"},
		},
		{
			name: "each key is counted where it is",
			tr: usageTrace(
				usageSpan("run", "", agentOp, genai.InTokens, "100"),
				usageSpan("chat", "run", chatOp, genai.OutTokens, "10"),
			),
			wantIn: 100, wantOut: 10,
		},
		{
			name: "parent link to a repeated span id is an error",
			tr: usageTrace(
				usageSpan("x", "", agentOp, toks("100", "10")...),
				usageSpan("x", "", agentOp, toks("100", "10")...),
				usageSpan("chat", "x", chatOp, toks("100", "10")...),
			),
			errSubs: []string{`"x"`, "more than one span"},
		},
		{
			name: "a sum below a span that overflows int is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, genai.InTokens, "0"),
				usageSpan("chat1", "run", chatOp, genai.InTokens, maxInt),
				usageSpan("chat2", "run", chatOp, genai.InTokens, maxInt),
				usageSpan("chat3", "run", chatOp, genai.InTokens, "2"),
			),
			errSubs: []string{`span[0] ("run")`, genai.InTokens, "overflows"},
		},
		{
			name: "a sum over roots that overflows int is an error",
			tr: usageTrace(
				usageSpan("run1", "", agentOp, genai.InTokens, maxInt),
				usageSpan("run2", "", agentOp, genai.InTokens, "1"),
			),
			errSubs: []string{genai.InTokens, "overflows"},
		},
		{
			name: "the largest int is a valid count",
			tr: usageTrace(
				usageSpan("run", "", agentOp, genai.InTokens, maxInt),
				usageSpan("chat", "run", chatOp, genai.InTokens, maxInt),
			),
			wantIn: math.MaxInt,
		},
		{
			name: "parent cycle is an error",
			tr: usageTrace(
				usageSpan("a", "b", agentOp, toks("100", "10")...),
				usageSpan("b", "a", chatOp, toks("100", "10")...),
			),
			errSubs: []string{"cycle"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in, out, err := TokensInOut(tt.tr)
			sum, sumErr := tokenSum(tt.tr)
			if len(tt.errSubs) > 0 {
				for which, e := range map[string]error{"TokensInOut": err, "tokenSum": sumErr} {
					if e == nil {
						t.Fatalf("%s: want error, got in=%d out=%d sum=%d", which, in, out, sum)
					}
					for _, sub := range tt.errSubs {
						if !strings.Contains(e.Error(), sub) {
							t.Errorf("%s error %q missing %q", which, e, sub)
						}
					}
				}
				return
			}
			if err != nil || sumErr != nil {
				t.Fatalf("unexpected errors: %v / %v", err, sumErr)
			}
			if in != tt.wantIn || out != tt.wantOut {
				t.Errorf("TokensInOut = %d/%d, want %d/%d", in, out, tt.wantIn, tt.wantOut)
			}
			if sum != in+out {
				t.Errorf("tokenSum = %d, want in+out = %d", sum, in+out)
			}
		})
	}
}

// TestNestedCost pins the same rule for emitted cost, and how emitted and derived
// cost combine. "m" costs $1 per million input tokens and $1 per million output.
func TestNestedCost(t *testing.T) {
	t.Parallel()
	pricing := core.Pricing{"m": {InputPerMTok: 1, OutputPerMTok: 1}}
	m := []string{genai.RequestModel, "m"}
	cost := func(c string) []string { return []string{genai.CostUSD, c} }
	const mtok = "1000000"

	tests := []struct {
		name    string
		tr      *trace.Trace
		pricing core.Pricing
		want    float64
		errSubs []string
	}{
		{
			name: "derived cost counts a three-level call once",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks(mtok, mtok)...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, mtok), m...)...),
				usageSpan("request", "chat", chatOp, with(toks(mtok, mtok), m...)...),
			),
			pricing: pricing, want: 2,
		},
		{
			name: "emitted cost repeated on three levels counts once",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.02")...),
				usageSpan("chat", "run", chatOp, cost("0.02")...),
				usageSpan("request", "chat", chatOp, cost("0.02")...),
			),
			want: 0.02,
		},
		{
			name: "emitted total tolerates float rounding",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.3")...),
				usageSpan("chat1", "run", chatOp, cost("0.1")...),
				usageSpan("chat2", "run", chatOp, cost("0.2")...),
			),
			want: 0.3,
		},
		{
			name: "emitted total that leaves the sub-agent out",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.1")...),
				usageSpan("chat", "run", chatOp, cost("0.1")...),
				usageSpan("sub", "run", agentOp, cost("0.05")...),
			),
			want: 0.15,
		},
		{
			name: "emitted total that includes the sub-agent tolerates float rounding",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.3")...),
				usageSpan("chat", "run", chatOp, cost("0.1")...),
				usageSpan("sub", "run", agentOp, cost("0.2")...),
			),
			want: 0.3,
		},
		{
			name: "outer emitted cost whose tokens fit two sets of calls is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks(mtok, "0"), cost("0.5")...)...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, "0"), m...)...),
				usageSpan("sub", "run", agentOp, cost("0.2")...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, "cannot tell which calls"},
		},
		{
			name: "outer emitted cost does not absorb an emitted sibling without tokens",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks(mtok, "0"), cost("0.5")...)...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, "0"), m...)...),
				usageSpan("rerank", "run", chatOp, cost("0.4")...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, `span[2] ("rerank")`},
		},
		{
			name: "outer emitted cost does not absorb a call that reports another key",
			tr: usageTrace(
				usageSpan("run", "", agentOp, genai.InTokens, mtok, genai.CostUSD, "0.5"),
				usageSpan("chat1", "run", chatOp, with(m, genai.InTokens, mtok)...),
				usageSpan("chat2", "run", chatOp, with(m, genai.OutTokens, mtok)...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, `span[2] ("chat2")`},
		},
		{
			name: "outer emitted cost cannot split an amount that includes a nested agent",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("120", "0"), cost("0.7")...)...),
				usageSpan("step", "run", toolOp, with(toks("150", "0"), cost("0.6")...)...),
				usageSpan("chat1", "step", chatOp, with(toks("100", "0"), m...)...),
				usageSpan("sub", "step", agentOp, with(toks("50", "0"), m...)...),
				usageSpan("chat2", "run", chatOp, with(toks("20", "0"), m...)...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, `span[1] ("step")`, "nested agent"},
		},
		{
			name: "outer emitted cost absorbs an amount that includes a nested agent when it covers both",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("170", "0"), cost("0.7")...)...),
				usageSpan("step", "run", toolOp, with(toks("150", "0"), cost("0.6")...)...),
				usageSpan("chat1", "step", chatOp, with(toks("100", "0"), m...)...),
				usageSpan("sub", "step", agentOp, with(toks("50", "0"), m...)...),
				usageSpan("chat2", "run", chatOp, with(toks("20", "0"), m...)...),
			),
			pricing: pricing, want: 0.7,
		},
		{
			name: "an uncovered sub-agent keeps an amount that includes its own nested agent",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("100", "0"), cost("0.5")...)...),
				usageSpan("chat", "run", chatOp, with(toks("100", "0"), m...)...),
				usageSpan("sub", "run", agentOp),
				usageSpan("step", "sub", toolOp, with(toks("150", "0"), cost("0.6")...)...),
				usageSpan("subchat", "step", chatOp, with(toks("100", "0"), m...)...),
				usageSpan("subsub", "step", agentOp, with(toks("50", "0"), m...)...),
			),
			pricing: pricing, want: 1.1,
		},
		{
			name: "an amount that replaced a mixed one still includes the nested agent",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("130", "0"), cost("0.8")...)...),
				usageSpan("b", "run", toolOp, with(toks("160", "0"), cost("0.7")...)...),
				usageSpan("a", "b", toolOp, with(toks("150", "0"), cost("0.6")...)...),
				usageSpan("chat1", "a", chatOp, with(toks("100", "0"), m...)...),
				usageSpan("sub", "a", agentOp, with(toks("50", "0"), m...)...),
				usageSpan("chat2", "b", chatOp, with(toks("10", "0"), m...)...),
				usageSpan("chat3", "run", chatOp, with(toks("20", "0"), m...)...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, `span[1] ("b")`, "nested agent"},
		},
		{
			name: "a cost without tokens is covered through the span that restates it",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("120", "0"), cost("0.7")...)...),
				usageSpan("chat", "run", chatOp, with(toks("100", "0"), cost("0.4")...)...),
				usageSpan("request", "chat", chatOp, cost("0.4")...),
				usageSpan("chat2", "run", chatOp, with(toks("20", "0"), m...)...),
			),
			pricing: pricing, want: 0.7,
		},
		{
			// step's tokens may include sub's, so run may already pay for sub.
			name: "a restated cost that spans a nested agent is not coverage",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("120", "0"), cost("0.7")...)...),
				usageSpan("step", "run", toolOp, with(toks("100", "0"), cost("0.5")...)...),
				usageSpan("request", "step", chatOp, cost("0.4")...),
				usageSpan("sub", "step", agentOp, cost("0.1")...),
				usageSpan("chat2", "run", chatOp, with(toks("20", "0"), m...)...),
				usageSpan("sub2", "run", agentOp, with(toks("50", "0"), m...)...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, `span[2] ("request")`},
		},
		{
			name: "outer emitted cost covers a call by the one key it reports",
			tr: usageTrace(
				usageSpan("run", "", agentOp, genai.InTokens, "100", genai.CostUSD, "0.5"),
				usageSpan("chat", "run", chatOp, with(toks("100", "10"), m...)...),
			),
			pricing: pricing, want: 0.5,
		},
		{
			name: "a zero count the calls do not report covers nothing",
			tr: usageTrace(
				usageSpan("run", "", agentOp, genai.InTokens, "0", genai.CostUSD, "0.5"),
				usageSpan("chat", "run", chatOp, with(m, genai.OutTokens, "10")...),
			),
			pricing: pricing,
			errSubs: []string{"cannot tell which calls"},
		},
		{
			name: "a trace that emits every cost does not read its tokens",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("7", "0"), cost("0.5")...)...),
				usageSpan("chat", "run", chatOp, with(toks("abc", "0"), cost("0.5")...)...),
			),
			pricing: pricing, want: 0.5,
		},
		{
			name: "emitted mismatch is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.5")...),
				usageSpan("chat", "run", chatOp, cost("0.1")...),
			),
			errSubs: []string{`span[0] ("run")`, genai.CostUSD, "0.5", "0.1"},
		},
		{
			name: "outer emitted cost replaces derived cost for the calls it covers",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks(mtok, mtok), cost("0.5")...)...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, mtok), genai.RequestModel, "unpriced")...),
			),
			pricing: pricing, want: 0.5,
		},
		{
			name: "outer emitted cost leaves an uncovered sub-agent to derivation",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks(mtok, "0"), cost("0.5")...)...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, "0"), m...)...),
				usageSpan("sub", "run", agentOp, with(toks("2000000", "0"), m...)...),
			),
			pricing: pricing, want: 2.5,
		},
		{
			name: "outer emitted cost without tokens over unpriced calls is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.5")...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, "0"), m...)...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, "cannot tell which calls"},
		},
		{
			name: "outer emitted cost below an emitted part is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks("2000000", "0"), cost("0.1")...)...),
				usageSpan("chat1", "run", chatOp, with(toks(mtok, "0"), cost("0.4")...)...),
				usageSpan("chat2", "run", chatOp, with(toks(mtok, "0"), m...)...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, "0.1", "0.4"},
		},
		{
			name: "inner emitted cost wins over the outer token total",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks(mtok, "0"), m...)...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, "0"), cost("0.4")...)...),
			),
			pricing: pricing, want: 0.4,
		},
		{
			name: "outer tokens over inner cost without tokens is an error",
			tr: usageTrace(
				usageSpan("run", "", agentOp, with(toks(mtok, "0"), m...)...),
				usageSpan("chat", "run", chatOp, cost("0.4")...),
			),
			pricing: pricing,
			errSubs: []string{`span[0] ("run")`, "would count them twice"},
		},
		{
			name: "without pricing token-only calls are ignored",
			tr: usageTrace(
				usageSpan("run", "", agentOp, cost("0.5")...),
				usageSpan("chat", "run", chatOp, with(toks(mtok, "0"), m...)...),
			),
			want: 0.5,
		},
		{
			name: "token mismatch is an error when cost is derived",
			tr: usageTrace(
				usageSpan("run", "", agentOp, toks("500", "0")...),
				usageSpan("chat", "run", chatOp, with(toks("100", "0"), m...)...),
			),
			pricing: pricing,
			errSubs: []string{genai.InTokens, "500", "100"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := costSum(tt.tr, tt.pricing)
			zero, zeroErr := CostOrZero(tt.tr, tt.pricing)
			if len(tt.errSubs) > 0 {
				if err == nil || zeroErr == nil {
					t.Fatalf("want errors, got costSum=%v (%v) CostOrZero=%v (%v)", got, err, zero, zeroErr)
				}
				for _, sub := range tt.errSubs {
					if !strings.Contains(err.Error(), sub) {
						t.Errorf("error %q missing %q", err, sub)
					}
				}
				return
			}
			if err != nil || zeroErr != nil {
				t.Fatalf("unexpected errors: %v / %v", err, zeroErr)
			}
			if math.Abs(got-tt.want) > 1e-9 || got != zero {
				t.Errorf("costSum = %v, CostOrZero = %v, want %v", got, zero, tt.want)
			}
		})
	}
}

// TestTokenSumOverflow pins that input and output that only overflow together fail the
// combined total and not the split one.
func TestTokenSumOverflow(t *testing.T) {
	t.Parallel()
	tr := usageTrace(usageSpan("run", "", agentOp, toks(maxInt, "1")...))
	if in, out, err := TokensInOut(tr); err != nil || in != math.MaxInt || out != 1 {
		t.Errorf("TokensInOut = %d/%d, %v", in, out, err)
	}
	if n, err := tokenSum(tr); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Errorf("tokenSum = %d, %v, want an overflow error", n, err)
	}
}

// TestNestedUsageConsumersAgree proves budgets and cel see the same single count.
func TestNestedUsageConsumersAgree(t *testing.T) {
	t.Parallel()
	ev := core.Evidence{Trace: usageTrace(
		usageSpan("run", "", agentOp, with(toks("994", "48"), genai.CostUSD, "0.02")...),
		usageSpan("chat", "run", chatOp, with(toks("994", "48"), genai.CostUSD, "0.02")...),
		usageSpan("request", "chat", chatOp, with(toks("994", "48"), genai.CostUSD, "0.02")...),
	)}
	tests := []struct {
		name string
		cmp  core.Comparator
		exp  core.Expectation
		want bool
	}{
		{"budgets at the single count", NewBudgets(nil), BudgetExpectation{MaxTokens: IntPtr(1042), MaxCostUSD: floatPtr(0.02)}, true},
		{"budgets just under it", NewBudgets(nil), BudgetExpectation{MaxTokens: IntPtr(1041)}, false},
		{"cel", NewCEL(nil), CELExpectation{Expr: "tokens == 1042 && cost == 0.02"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			v, err := tt.cmp.Compare(context.Background(), ev, tt.exp)
			if err != nil {
				t.Fatal(err)
			}
			if v.Pass != tt.want {
				t.Errorf("Pass = %v, want %v (%v)", v.Pass, tt.want, v.Reasons)
			}
		})
	}
}
