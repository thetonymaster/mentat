package comparator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"

	celengine "github.com/thetonymaster/mentat/internal/cel"
	"github.com/thetonymaster/mentat/internal/core"
)

// CELExpectation carries a single boolean CEL expression over a run's Evidence.
type CELExpectation struct {
	Expr string
}

type celComparator struct {
	engine   *celengine.Engine
	pricing  core.Pricing
	mu       sync.RWMutex
	programs map[string]*celengine.Program
	// captures holds the accepted capture expressions. They have rules of their own, so
	// they never share an entry with programs.
	captures map[string]*celengine.ValueProgram
}

// NewCEL returns the standalone, trace-aware CEL comparator (Name() == "cel").
// pricing is reused by the `cost` variable so it derives identically to budgets
// (§5, single source of truth).
func NewCEL(pricing core.Pricing) core.Comparator {
	engine, err := celengine.NewEngine()
	if err != nil {
		panic(fmt.Sprintf("cel: static schema failed to build: %v", err))
	}
	return &celComparator{
		engine: engine, pricing: pricing,
		programs: map[string]*celengine.Program{}, captures: map[string]*celengine.ValueProgram{},
	}
}

func (c *celComparator) Name() string { return "cel" }

// Compile type-checks and caches expr's program. It is called at scenario-init
// (§7) so a malformed expression fails before any SUT is driven. Safe for
// concurrent scenarios.
func (c *celComparator) Compile(expr string) error {
	c.mu.RLock()
	_, ok := c.programs[expr]
	c.mu.RUnlock()
	if ok {
		return nil
	}
	prg, err := c.engine.Compile(expr)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.programs[expr] = prg
	c.mu.Unlock()
	return nil
}

func (c *celComparator) program(expr string) (*celengine.Program, error) {
	c.mu.RLock()
	prg, ok := c.programs[expr]
	c.mu.RUnlock()
	if ok {
		return prg, nil
	}
	if err := c.Compile(expr); err != nil {
		return nil, err
	}
	c.mu.RLock()
	prg = c.programs[expr]
	c.mu.RUnlock()
	return prg, nil
}

// NeedsTrace reports whether expr reads any variable that is computed from the trace. An
// expression that does not compile is an error, not a guess.
func (c *celComparator) NeedsTrace(expr string) (bool, error) {
	prg, err := c.program(expr)
	if err != nil {
		return false, err
	}
	_, reads := traceVar(prg.References())
	return reads, nil
}

// CompilePoll checks a condition that a poll step evaluates over each response. A poll runs
// while the trace is still incomplete, so its condition cannot read it.
func (c *celComparator) CompilePoll(expr string) error {
	prg, err := c.program(expr)
	if err != nil {
		return err
	}
	return refuseTrace(prg.References())
}

// refuseTrace returns an error when one of the variables is computed from the trace.
func refuseTrace(refs []string) error {
	if name, reads := traceVar(refs); reads {
		return fmt.Errorf("references trace variable %q", name)
	}
	return nil
}

// traceVar returns the first of the variables that is computed from the trace.
func traceVar(refs []string) (string, bool) {
	i := slices.IndexFunc(refs, func(name string) bool { return traceVars[name] })
	if i < 0 {
		return "", false
	}
	return refs[i], true
}

// CompileCapture checks an expression that a chain step saves a value with. It must pick a
// value out of the response: a computed value could lose digits on the way.
func (c *celComparator) CompileCapture(expr string) error {
	_, err := c.capture(expr)
	return err
}

func (c *celComparator) capture(expr string) (*celengine.ValueProgram, error) {
	c.mu.RLock()
	prg, ok := c.captures[expr]
	c.mu.RUnlock()
	if ok {
		return prg, nil
	}
	prg, err := c.engine.CompileValue(expr)
	if err != nil {
		return nil, err
	}
	if err := refuseTrace(prg.References()); err != nil {
		return nil, err
	}
	if !prg.IsSelection() {
		return nil, errors.New("capture must be a selection such as body.items[0].id")
	}
	c.mu.Lock()
	c.captures[expr] = prg
	c.mu.Unlock()
	return prg, nil
}

// Capture evaluates expr over a response and returns the value as text, exactly as the
// response has it. A value that text cannot stand for is an error.
func (c *celComparator) Capture(expr string, out core.Output) (string, error) {
	prg, err := c.capture(expr)
	if err != nil {
		return "", err
	}
	vars, err := bindVars(prg.References(), core.Evidence{Output: out}, c.pricing, parseBodyExact)
	if err != nil {
		return "", err
	}
	v, err := prg.Eval(vars)
	if err != nil {
		return "", err
	}
	switch v := v.(type) {
	case string:
		return v, nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case bool:
		return strconv.FormatBool(v), nil
	case float64:
		// parseBodyExact leaves a double only where the number is not an exact int64.
		return "", fmt.Errorf("the value (about %v) is not an integer that fits in 64 bits, so it may have lost digits", v)
	case []any:
		return "", errors.New("the value is a list; select one of its elements")
	case map[string]any:
		return "", errors.New("the value is a map; select one of its fields")
	case nil:
		return "", errors.New("the value is null")
	default:
		return "", fmt.Errorf("the value has type %T; only a string, an integer or a boolean can be saved", v)
	}
}

// Compare binds only the schema variables the expression references (§6),
// evaluates the program, and on a false result reports the expression plus a
// snapshot of the referenced bound values (§9).
func (c *celComparator) Compare(_ context.Context, ev core.Evidence, e core.Expectation) (core.Verdict, error) {
	exp, ok := e.(CELExpectation)
	if !ok {
		return core.Verdict{}, fmt.Errorf("cel: expectation must be CELExpectation, got %T", e)
	}
	prg, err := c.program(exp.Expr)
	if err != nil {
		return core.Verdict{}, err
	}
	refs := prg.References()
	vars, err := bindVars(refs, ev, c.pricing, parseBody)
	if err != nil {
		return core.Verdict{}, err
	}
	pass, err := prg.Eval(vars)
	if err != nil {
		return core.Verdict{}, err
	}
	if pass {
		return core.Verdict{Pass: true}, nil
	}
	return core.Verdict{Pass: false, Reasons: []string{reason(exp.Expr, refs, vars)}}, nil
}

// traceVars are the schema variables that require ev.Trace.
var traceVars = map[string]bool{
	celengine.VarTokens:    true,
	celengine.VarCost:      true,
	celengine.VarErrors:    true,
	celengine.VarLatencyMs: true,
	celengine.VarTools:     true,
	celengine.VarServices:  true,
}

// bindVars binds ONLY the referenced variables, so a variable an expression does
// not mention is never computed. That covers the whole schema: the trace aggregates
// via traceVars above, and body JSON via parse.
func bindVars(refs []string, ev core.Evidence, pricing core.Pricing, parse func([]byte) (any, error)) (map[string]any, error) {
	for _, name := range refs {
		if traceVars[name] && ev.Trace == nil {
			return nil, fmt.Errorf("cel: binding %q: evidence has no trace", name)
		}
	}
	vars := make(map[string]any, len(refs))
	for _, name := range refs {
		switch name {
		case celengine.VarStatus:
			vars[name] = int64(ev.Output.Status)
		case celengine.VarExitCode:
			vars[name] = int64(ev.Output.ExitCode)
		case celengine.VarBodyText:
			vars[name] = string(ev.Output.Body)
		case celengine.VarAnswer:
			vars[name] = ev.Output.Answer
		case celengine.VarTokens:
			n, err := tokenSum(ev.Trace)
			if err != nil {
				return nil, fmt.Errorf("cel: binding tokens: %w", err)
			}
			vars[name] = int64(n)
		case celengine.VarCost:
			v, err := costSum(ev.Trace, pricing)
			if err != nil {
				return nil, fmt.Errorf("cel: binding cost: %w", err)
			}
			vars[name] = v
		case celengine.VarErrors:
			vars[name] = int64(errorCount(ev.Trace))
		case celengine.VarLatencyMs:
			vars[name] = ev.Trace.Envelope().Milliseconds() // already int64
		case celengine.VarTools:
			if err := requireGenAIOps(ev.Trace); err != nil {
				return nil, fmt.Errorf("cel: binding tools: %w", err)
			}
			seq, err := toolSequence(ev.Trace)
			if err != nil {
				return nil, fmt.Errorf("cel: binding tools: %w", err)
			}
			vars[name] = seq
		case celengine.VarServices:
			seq, err := serviceSequence(ev.Trace)
			if err != nil {
				return nil, fmt.Errorf("cel: binding services: %w", err)
			}
			vars[name] = seq
		case celengine.VarBody:
			v, err := parse(ev.Output.Body)
			if err != nil {
				return nil, err
			}
			vars[name] = v
		default:
			return nil, fmt.Errorf("cel: unknown variable %q in references", name)
		}
	}
	return vars, nil
}

// parseBody implements §6: body is parsed as JSON only when referenced.
//
//	empty   → null (binds to nil)
//	valid   → parsed value (dyn)
//	invalid → hard, descriptive error (never a guessed empty object)
//
// JSON numbers decode to float64 (CEL double); compare with a double literal
// (body.count == 3.0) or int(body.count) == 3.
func parseBody(body []byte) (any, error) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("cel: response body is not valid JSON: %w", err)
	}
	return v, nil
}

// parseBodyExact parses body for a capture. Unlike parseBody it keeps every integer exact,
// and it has no value for an empty body.
func parseBodyExact(body []byte) (any, error) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, errors.New("cel: response body is empty")
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("cel: response body is not valid JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) { // Decode stops after the first value
		return nil, errors.New("cel: response body is not valid JSON: it has more text after the first value")
	}
	return exactNumbers(v)
}

// exactNumbers replaces each json.Number in v. One that is exactly an int64 becomes it, in
// any notation; the rest become the nearest float64, or an infinity.
func exactNumbers(v any) (any, error) {
	var err error
	switch v := v.(type) {
	case json.Number:
		// One beyond a double becomes an infinity, which only a capture that selects it
		// refuses. It never gets to the exact form, which its exponent could make huge.
		f, err := v.Float64()
		if math.IsInf(f, 0) {
			return f, nil
		}
		if err != nil {
			return nil, fmt.Errorf("cel: response body: number %s: %w", v, err)
		}
		if r, ok := new(big.Rat).SetString(v.String()); ok && r.IsInt() && r.Num().IsInt64() {
			return r.Num().Int64(), nil
		}
		return f, nil
	case map[string]any:
		for k := range v {
			if v[k], err = exactNumbers(v[k]); err != nil {
				return nil, err
			}
		}
	case []any:
		for i := range v {
			if v[i], err = exactNumbers(v[i]); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}

// reason renders the §9 failure message: the expression plus a snapshot of the
// referenced bound values, in the deterministic (sorted) reference order.
func reason(expr string, refs []string, vars map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "cel false: %q", expr)
	if len(refs) > 0 {
		b.WriteString("  [")
		for i, name := range refs {
			if i > 0 {
				b.WriteString(" ")
			}
			fmt.Fprintf(&b, "%s=%v", name, vars[name])
		}
		b.WriteString("]")
	}
	return b.String()
}
