package comparator

import (
	"fmt"
	"math"
	"strconv"

	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/trace"
)

// costItem is one amount to add to the run's cost: a span's emitted cost, or the
// tokens counted on a span, to be priced.
type costItem struct {
	span    int
	keys    tokenKeySet // token keys that tie this amount to a span above it
	emitted bool
	cost    float64    // when emitted
	tokens  spanTokens // when not
	nested  bool       // under an invoke_agent below the span being folded
	mixed   bool       // emitted cost that includes agents nested below its span
}

type costFold struct {
	t       *trace.Trace
	tree    usageTree
	emitted []*float64
	tokens  tokenUsage // empty slices when no cost is derived
}

// costItems returns the amounts that make up the run's cost, each call once. With
// derive false only emitted cost counts (§4.3 final paragraph).
//
// When a span emits cost and spans below it carry cost or derivable tokens:
//   - all of those emit cost: the match-or-error rule applies to the amounts;
//   - some have only tokens: the emitted cost replaces the calls that the span's own
//     tokens match. It is an error if the span has no tokens to match, if a replaced
//     call shares no token key with it, or if a replaced amount also includes a nested
//     agent that the span's tokens leave out.
//
// A span whose counted tokens sit above an emitted cost is also an error: the two
// would count the same call twice, and nothing shows that they do not.
func costItems(t *trace.Trace, derive bool) ([]costItem, error) {
	f := costFold{t: t, emitted: make([]*float64, len(t.Spans))}
	tokensToPrice := false
	for i, s := range t.Spans {
		c, ok, err := costAttr(s)
		if err != nil {
			return nil, fmt.Errorf("budgets: span[%d] (%q) %w", i, s.Name, err)
		}
		if ok {
			f.emitted[i] = &c
		} else if s.Attr(genai.InTokens) != "" || s.Attr(genai.OutTokens) != "" {
			tokensToPrice = true
		}
	}
	// Tokens are only read when some cost has to come from them, so a trace that emits
	// every cost never fails over its token attributes.
	if derive && tokensToPrice {
		u, err := countTokens(t)
		if err != nil {
			return nil, err
		}
		f.tokens = u
	} else {
		f.tokens = tokenUsage{raw: make([]spanTokens, len(t.Spans)), counted: make([]spanTokens, len(t.Spans)), below: make([][2]tokenSums, len(t.Spans))}
	}
	tree, err := newUsageTree(t)
	if err != nil {
		return nil, err
	}
	f.tree = tree

	var items []costItem
	for _, r := range tree.roots {
		sub, err := f.fold(r)
		if err != nil {
			return nil, err
		}
		items = append(items, sub...)
	}
	return items, nil
}

func (f costFold) fold(i int) ([]costItem, error) {
	var below []costItem
	for _, kid := range f.tree.kids[i] {
		sub, err := f.fold(kid)
		if err != nil {
			return nil, err
		}
		for _, it := range sub {
			it.nested = it.nested || isAgent(f.t.Spans[kid])
			below = append(below, it)
		}
	}
	if f.emitted[i] != nil {
		return f.foldEmitted(i, *f.emitted[i], below)
	}
	if !f.tokens.counted[i].any() {
		return below, nil
	}
	for _, it := range below {
		if it.emitted {
			return nil, fmt.Errorf("budgets: span[%d] (%q): cannot derive cost from its tokens: span[%d] (%q) below it emits %s without those tokens, and adding both would count them twice",
				i, f.t.Spans[i].Name, it.span, f.t.Spans[it.span].Name, genai.CostUSD)
		}
	}
	return append(below, costItem{span: i, keys: f.tokens.raw[i].keys(), tokens: f.tokens.counted[i]}), nil
}

// foldEmitted combines span i's emitted cost with the items below it.
//
//revive:disable:max-control-nesting baseline 2026-12-21: nesting deeper than 3; flatten, then delete this and the enable below
func (f costFold) foldEmitted(i int, cost float64, below []costItem) ([]costItem, error) {
	keys := f.tokens.raw[i].keys()
	self := costItem{span: i, keys: keys, emitted: true, cost: cost}
	if len(below) == 0 {
		return []costItem{self}, nil
	}
	name := f.t.Spans[i].Name

	var all, own float64 // emitted amounts below
	var nested []costItem
	allEmitted := true
	for _, it := range below {
		allEmitted = allEmitted && it.emitted
		all += it.cost
		if it.nested {
			nested = append(nested, it)
		} else {
			own += it.cost
		}
	}
	if allEmitted {
		if sameCost(cost, all) || sameCost(cost, own) {
			// This span restates the amounts below, so its tokens stand for them too.
			// With a nested agent below, its tokens may or may not include the agent's,
			// so they tie nothing and an outer cost that needs the tie is an error.
			if len(nested) == 0 {
				for j := range below {
					below[j].keys = below[j].keys.union(keys)
				}
			}
			return below, nil
		}
		return nil, fmt.Errorf("budgets: span[%d] (%q) %s=%v does not match the spans below it: they total %v, or %v without nested agents; cannot tell repeated cost from extra cost",
			i, name, genai.CostUSD, cost, all, own)
	}

	coversAll, coversOwn := f.tokens.covers(i)
	if coversAll == coversOwn && (!coversAll || len(nested) > 0) {
		return nil, fmt.Errorf("budgets: span[%d] (%q) %s=%v: cannot tell which calls below it this cost covers: its tokens do not single them out",
			i, name, genai.CostUSD, cost)
	}
	for _, it := range below {
		if !coversAll && it.nested {
			continue // left out of this cost, and kept
		}
		if !it.keys.intersects(keys) {
			return nil, fmt.Errorf("budgets: span[%d] (%q) %s=%v: cannot tell whether this cost covers span[%d] (%q), which reports no token count to match",
				i, name, genai.CostUSD, cost, it.span, f.t.Spans[it.span].Name)
		}
		if !coversAll && it.mixed {
			return nil, fmt.Errorf("budgets: span[%d] (%q) %s=%v leaves nested agents out, but the cost of span[%d] (%q) below it includes a nested agent and cannot be split",
				i, name, genai.CostUSD, cost, it.span, f.t.Spans[it.span].Name)
		}
	}
	replaced, rest := all, []costItem(nil)
	if coversAll {
		for _, it := range below {
			self.mixed = self.mixed || it.nested || it.mixed
		}
	} else {
		replaced, rest = own, nested
	}
	if cost < replaced && !sameCost(cost, replaced) {
		return nil, fmt.Errorf("budgets: span[%d] (%q) %s=%v is less than the %v emitted by the calls it covers",
			i, name, genai.CostUSD, cost, replaced)
	}
	return append(rest, self), nil
}

//revive:enable:max-control-nesting

// costAttr parses the emitted cost. ok is false when the attribute is absent.
func costAttr(s *trace.Span) (float64, bool, error) {
	raw := s.Attr(genai.CostUSD)
	if raw == "" {
		return 0, false, nil
	}
	c, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false, fmt.Errorf("invalid %s=%q: %w", genai.CostUSD, raw, err)
	}
	if c < 0 || math.IsNaN(c) || math.IsInf(c, 0) {
		return 0, false, fmt.Errorf("%s=%q out of range: must be a finite value >= 0", genai.CostUSD, raw)
	}
	return c, true, nil
}
