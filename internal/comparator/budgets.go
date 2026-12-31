package comparator

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/trace"
)

// BudgetExpectation holds optional upper-bound budgets for tokens, cost, latency
// and error-span count. Nil fields are skipped.
type BudgetExpectation struct {
	MaxTokens  *int
	MaxCostUSD *float64
	MaxLatency *time.Duration
	MaxErrors  *int
}

// IntPtr is a convenience helper: returns a pointer to i.
func IntPtr(i int) *int { return &i }

type budgets struct{ pricing core.Pricing }

// NewBudgets returns a Comparator that enforces BudgetExpectation thresholds.
// pricing derives cost from tokens when a span carries no emitted cost (§4.3);
// a nil/empty table preserves the emitted-cost-only behaviour.
func NewBudgets(pricing core.Pricing) core.Comparator { return budgets{pricing: pricing} }
func (budgets) Name() string                          { return "budgets" }

func (b budgets) Compare(_ context.Context, ev core.Evidence, e core.Expectation) (core.Verdict, error) {
	exp, ok := e.(BudgetExpectation)
	if !ok {
		return core.Verdict{}, fmt.Errorf("budgets: expectation must be BudgetExpectation, got %T", e)
	}
	if ev.Trace == nil {
		return core.Verdict{}, fmt.Errorf("budgets: Evidence.Trace is nil")
	}

	v := core.Verdict{Pass: true}

	if exp.MaxTokens != nil {
		total, err := tokenSum(ev.Trace)
		if err != nil {
			return core.Verdict{}, err
		}
		if total > *exp.MaxTokens {
			v.Pass = false
			v.Reasons = append(v.Reasons, fmt.Sprintf("total tokens %d exceed budget %d", total, *exp.MaxTokens))
		}
	}

	if exp.MaxCostUSD != nil {
		cost, err := costSum(ev.Trace, b.pricing)
		if err != nil {
			return core.Verdict{}, err
		}
		if cost > *exp.MaxCostUSD {
			v.Pass = false
			v.Reasons = append(v.Reasons, fmt.Sprintf("total cost $%.4f exceeds budget $%.4f", cost, *exp.MaxCostUSD))
		}
	}

	if exp.MaxLatency != nil {
		if env := ev.Trace.Envelope(); env > *exp.MaxLatency {
			v.Pass = false
			v.Reasons = append(v.Reasons, fmt.Sprintf("run latency %v exceeds budget %v", env, *exp.MaxLatency))
		}
	}

	if exp.MaxErrors != nil {
		if errs := errorCount(ev.Trace); errs > *exp.MaxErrors {
			v.Pass = false
			v.Reasons = append(v.Reasons, fmt.Sprintf("%d error spans exceed budget %d", errs, *exp.MaxErrors))
		}
	}

	return v, nil
}

// tokenSum returns the run's total gen_ai input+output tokens. It is TokensInOut
// added up, so budgets and cel always agree (§5). They also match the summary whenever
// usage is present; without it tokenSum errors and the summary prints 0.
//
// Usage must be present: when no span carries an input or output token attribute the
// total is unknown, not 0, and that is an error (018). A value of "0" is present.
// TokensInOut stays lenient, because reports and mentatctl render such a run. It runs
// first, so malformed or mismatched usage keeps its own error. The guard text has no
// "budgets: " prefix: the step layer adds the comparator name.
func tokenSum(t *trace.Trace) (int, error) {
	in, out, err := TokensInOut(t)
	if err != nil {
		return 0, err
	}
	if !hasTokenUsage(t) {
		return 0, errors.New("tokens not available: no span carries " + genai.InTokens + " or " + genai.OutTokens +
			"; instrument the agent's model calls with gen_ai usage attributes, or drop the token assertion" +
			" (on a request-scoped target, the spans carrying usage may also have arrived after the completeness window)")
	}
	total, ok := addCounts(in, out)
	if !ok {
		return 0, fmt.Errorf("budgets: %d input and %d output tokens overflow int", in, out)
	}
	return total, nil
}

// hasTokenUsage reports whether any span carries an input or output token attribute.
func hasTokenUsage(t *trace.Trace) bool {
	for _, s := range t.Spans {
		if s.Attr(genai.InTokens) != "" || s.Attr(genai.OutTokens) != "" {
			return true
		}
	}
	return false
}

// deriveCost adds up the run's cost items (see costItems) and reports whether any
// cost signal was seen. seen=false means no span carried emitted cost or derivable
// tokens — the caller decides whether that is an error (budgets) or a 0 (reporter).
//
// Model resolution order for counted tokens that no emitted cost covers:
//  1. If the span has its own non-empty gen_ai.request.model → use it (per-span wins).
//  2. Else fall back to the trace's single distinct gen_ai.request.model across all spans
//     (trace-level fallback for the OTel-GenAI split-span layout where the aggregated
//     invoke_agent span carries tokens but no model).
//  3. If the trace has two or more distinct models → hard error (ambiguous; invariant 4).
//  4. If no model is found anywhere → the existing "not in pricing table" error fires.
func deriveCost(t *trace.Trace, pricing core.Pricing) (cost float64, seen bool, err error) {
	items, err := costItems(t, len(pricing) > 0)
	if err != nil {
		return 0, false, err
	}
	fallbackModel, ambiguous := traceModel(t)
	for _, it := range items {
		if it.emitted {
			cost += it.cost
			continue
		}
		s := t.Spans[it.span]
		// Resolve model: per-span wins; fall back to trace-level when absent.
		model := s.Attr(genai.RequestModel)
		if model == "" {
			if ambiguous {
				return 0, false, fmt.Errorf("budgets: span[%d] (%q): cannot derive cost: span carries no %s and the trace has multiple distinct models", it.span, s.Name, genai.RequestModel)
			}
			model = fallbackModel
		}
		rate, ok := pricing[model]
		if model == "" || !ok {
			return 0, false, fmt.Errorf("budgets: span[%d] (%q): cannot derive cost: model %q not in pricing table", it.span, s.Name, model)
		}
		cost += float64(it.tokens[inKey].n)/1e6*rate.InputPerMTok + float64(it.tokens[outKey].n)/1e6*rate.OutputPerMTok
	}
	return cost, len(items) > 0, nil
}

// costSum returns the run's total gen_ai cost in USD, applying the precedence in
// spec §4.3: an emitted gen_ai.usage.cost_usd always wins; otherwise a token-bearing
// span (an LLM call) derives cost from its tokens and the per-model pricing table;
// spans with neither cost nor tokens contribute 0. Cost repeated on nested spans is
// counted once, and nested cost that does not match is a hard error (costItems).
// Absent cost across all spans is a hard error (the cel comparator inherits this
// via the shared function — §5). A malformed/out-of-range value is a hard error.
// When the pricing table is empty, derivation is skipped and the legacy
// emitted-cost-only behaviour applies verbatim.
func costSum(t *trace.Trace, pricing core.Pricing) (float64, error) {
	cost, seen, err := deriveCost(t, pricing)
	if err != nil {
		return 0, err
	}
	if !seen {
		return 0, fmt.Errorf("budgets: cost not available (no %s attribute); add a pricing table or drop the cost assertion", genai.CostUSD)
	}
	return cost, nil
}

// TokensInOut returns the run's gen_ai input and output tokens. Usage repeated on
// nested spans is counted once; nested usage that does not match is a hard error, as is
// a malformed or negative value (see countTokens). A nil trace yields (0, 0, nil),
// consistent with CostOrZero.
func TokensInOut(t *trace.Trace) (in, out int, err error) {
	if t == nil {
		return 0, 0, nil
	}
	u, err := countTokens(t)
	if err != nil {
		return 0, 0, err
	}
	var totals [len(tokenKeys)]int
	for _, c := range u.counted {
		for k, key := range tokenKeys {
			sum, ok := addCounts(totals[k], c[k].n)
			if !ok {
				return 0, 0, fmt.Errorf("budgets: the run's sum of %s overflows int", key)
			}
			totals[k] = sum
		}
	}
	return totals[inKey], totals[outKey], nil
}

// CostOrZero is the reporter-facing cost: absent cost (incl. a nil trace) yields 0;
// malformed/ambiguous/out-of-range values still error (no silent fallback on corruption).
func CostOrZero(t *trace.Trace, pricing core.Pricing) (float64, error) {
	if t == nil {
		return 0, nil
	}
	cost, _, err := deriveCost(t, pricing)
	if err != nil {
		return 0, err
	}
	return cost, nil
}

// traceModel resolves the trace-level fallback model for token-bearing spans
// that carry no gen_ai.request.model of their own (e.g. the aggregated invoke_agent
// span in the OTel-GenAI split-span layout). It returns the single distinct
// gen_ai.request.model across all spans; ambiguous is true when two or more
// distinct models appear, in which case aggregate tokens cannot be attributed
// to one rate and the caller must hard-error (invariant 4 — no guessed rate).
func traceModel(t *trace.Trace) (model string, ambiguous bool) {
	for _, s := range t.Spans {
		m := s.Attr(genai.RequestModel)
		if m == "" {
			continue
		}
		if model == "" {
			model = m
			continue
		}
		if m != model {
			return "", true
		}
	}
	return model, false
}

// tokenAttr parses a non-negative integer token attribute. ok is false when the
// attribute is absent. A malformed or negative value is an error (no silent
// fallback).
func tokenAttr(s *trace.Span, key string) (int, bool, error) {
	raw := s.Attr(key)
	if raw == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false, fmt.Errorf("invalid %s=%q: %w", key, raw, err)
	}
	if n < 0 {
		return 0, false, fmt.Errorf("%s=%q out of range: must be a value >= 0", key, raw)
	}
	return n, true, nil
}

// errorCount returns the number of spans whose Status is the canonical
// trace.StatusError. It compares the constant (not a bare literal) so the
// comparator stays anchored to the canonical status vocabulary (R1) and never
// re-introduces a transport spelling. The cel comparator's `errors` binding
// reuses this function, so both count identically.
func errorCount(t *trace.Trace) int {
	errs := 0
	for _, s := range t.Spans {
		if s.Status == trace.StatusError {
			errs++
		}
	}
	return errs
}
