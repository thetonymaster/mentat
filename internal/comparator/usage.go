package comparator

import (
	"fmt"
	"math"

	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/trace"
)

// Instrumentations repeat one LLM call's usage on nested spans (the agent run, the
// call, the provider request). The rule here, shared by tokens and emitted cost, is
// match or error. When a span and the spans below it both carry a value, the span's
// value must equal the sum below it, either of everything or of everything outside
// nested invoke_agent spans (an agent's total may leave its sub-agents out). It is
// then a restatement, and only the spans below are counted. Any other value is an
// error: nothing in the trace says whether it is extra usage or a partial total.

// usageTree is the parent/child structure of a trace, by span index.
type usageTree struct {
	roots []int
	kids  [][]int
}

// newUsageTree links spans by ParentID. A parent absent from the trace makes the span
// a root, as it does in the stores. A parent id carried by several spans, or a parent
// cycle, is an error: nesting cannot be decided.
func newUsageTree(t *trace.Trace) (usageTree, error) {
	byID := make(map[string]int, len(t.Spans))
	repeated := map[string]bool{}
	for i, s := range t.Spans {
		if _, dup := byID[s.ID]; dup {
			repeated[s.ID] = true
		}
		byID[s.ID] = i
	}
	tree := usageTree{kids: make([][]int, len(t.Spans))}
	for i, s := range t.Spans {
		p, ok := byID[s.ParentID]
		if s.ParentID == "" || !ok {
			tree.roots = append(tree.roots, i)
			continue
		}
		if repeated[s.ParentID] {
			return usageTree{}, fmt.Errorf("budgets: span[%d] (%q): cannot count nested usage: parent id %q belongs to more than one span", i, s.Name, s.ParentID)
		}
		tree.kids[p] = append(tree.kids[p], i)
	}

	seen := make([]bool, len(t.Spans))
	stack := append([]int(nil), tree.roots...)
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = append(stack[:len(stack)-1], tree.kids[i]...)
		seen[i] = true
	}
	for i, s := range t.Spans {
		if !seen[i] {
			return usageTree{}, fmt.Errorf("budgets: span[%d] (%q): cannot count nested usage: its parents form a cycle", i, s.Name)
		}
	}
	return tree, nil
}

func isAgent(s *trace.Span) bool { return s.Attr(genai.Op) == genai.OpInvokeAgent }

// tokenKeys are the counted attributes; spanTokens and tokenBelow index by them.
var tokenKeys = [2]string{genai.InTokens, genai.OutTokens}

const (
	inKey  = 0
	outKey = 1
)

type tokenCount struct {
	n       int
	present bool
}

type spanTokens [2]tokenCount

func (s spanTokens) any() bool { return s[inKey].present || s[outKey].present }

// tokenSums totals one key over a set of spans: all of them, and only those outside
// nested agents (own).
type tokenSums struct {
	all, own int
	present  bool
}

// tokenUsage is a trace's reconciled token usage, by span index.
type tokenUsage struct {
	raw     []spanTokens   // what each span carries
	counted []spanTokens   // the part of raw that is not a restatement
	below   [][2]tokenSums // what is counted below each span
}

// countTokens parses every token attribute and applies the match-or-error rule to
// each key on its own.
func countTokens(t *trace.Trace) (tokenUsage, error) {
	n := len(t.Spans)
	u := tokenUsage{raw: make([]spanTokens, n), counted: make([]spanTokens, n), below: make([][2]tokenSums, n)}
	for i, s := range t.Spans {
		for k, key := range tokenKeys {
			v, ok, err := tokenAttr(s, key)
			if err != nil {
				return tokenUsage{}, fmt.Errorf("budgets: span[%d] (%q) %w", i, s.Name, err)
			}
			u.raw[i][k] = tokenCount{n: v, present: ok}
		}
	}
	tree, err := newUsageTree(t)
	if err != nil {
		return tokenUsage{}, err
	}
	for _, r := range tree.roots {
		if _, err := u.fold(t, tree, r); err != nil {
			return tokenUsage{}, err
		}
	}
	return u, nil
}

// fold fills counted and below for span i and its descendants, and returns the sums
// of the whole subtree.
func (u *tokenUsage) fold(t *trace.Trace, tree usageTree, i int) ([2]tokenSums, error) {
	var sums [2]tokenSums
	for _, kid := range tree.kids[i] {
		sub, err := u.fold(t, tree, kid)
		if err != nil {
			return sums, err
		}
		for k := range sums {
			// own never exceeds all, so checking all covers both.
			all, ok := addCounts(sums[k].all, sub[k].all)
			if !ok {
				return sums, fmt.Errorf("budgets: span[%d] (%q): the sum of %s below it overflows int", i, t.Spans[i].Name, tokenKeys[k])
			}
			sums[k].all = all
			sums[k].present = sums[k].present || sub[k].present
			if !isAgent(t.Spans[kid]) {
				sums[k].own += sub[k].own
			}
		}
	}
	u.below[i] = sums
	for k, key := range tokenKeys {
		v := u.raw[i][k]
		switch {
		case !v.present:
		case !sums[k].present:
			u.counted[i][k] = v
			sums[k] = tokenSums{all: v.n, own: v.n, present: true}
		case v.n != sums[k].all && v.n != sums[k].own:
			return sums, fmt.Errorf("budgets: span[%d] (%q) %s=%d does not match the spans below it: they total %d, or %d without nested agents; cannot tell repeated usage from extra usage",
				i, t.Spans[i].Name, key, v.n, sums[k].all, sums[k].own)
		}
	}
	return sums, nil
}

// covers reports whether span i's own tokens equal those below it, for every key it
// reports: below everything (all), and below excluding nested agents (own). Both are
// false when it shares no key with the spans below, which says nothing about the calls
// it covers.
func (u tokenUsage) covers(i int) (all, own bool) {
	all, own = true, true
	shared := false
	for k, v := range u.raw[i] {
		if !v.present {
			continue
		}
		shared = shared || u.below[i][k].present
		all = all && v.n == u.below[i][k].all
		own = own && v.n == u.below[i][k].own
	}
	return shared && all, shared && own
}

// tokenKeySet says which of tokenKeys are reported.
type tokenKeySet [2]bool

func (s spanTokens) keys() tokenKeySet { return tokenKeySet{s[inKey].present, s[outKey].present} }

func (a tokenKeySet) union(b tokenKeySet) tokenKeySet {
	return tokenKeySet{a[inKey] || b[inKey], a[outKey] || b[outKey]}
}

func (a tokenKeySet) intersects(b tokenKeySet) bool {
	return a[inKey] && b[inKey] || a[outKey] && b[outKey]
}

// addCounts adds two non-negative counts; ok is false when the sum overflows int.
func addCounts(a, b int) (sum int, ok bool) {
	if a > math.MaxInt-b {
		return 0, false
	}
	return a + b, true
}

// sameCost compares two USD amounts, allowing for float rounding only.
func sameCost(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}
