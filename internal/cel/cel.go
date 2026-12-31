package cel

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	celgo "github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"
)

// Variable names declared in the CEL environment. They are the contract between
// the engine (which declares their CEL types) and the comparator (which binds
// their values from Evidence). Keep the two in sync via these constants.
const (
	VarStatus    = "status"
	VarExitCode  = "exitCode"
	VarBody      = "body"
	VarBodyText  = "bodyText"
	VarAnswer    = "answer"
	VarTokens    = "tokens"
	VarCost      = "cost"
	VarLatencyMs = "latencyMs"
	VarErrors    = "errors"
	VarTools     = "tools"
	VarServices  = "services"
)

// Engine is a compiled CEL environment carrying the Mentat variable schema (§5).
// It imports neither core nor trace: it owns only variable names + CEL types,
// which keeps it independently testable and reusable.
type Engine struct {
	env      *celgo.Env
	declared map[string]bool
}

// schema is the single source of truth for the CEL variable set (§5): each entry
// pairs a variable name with its CEL type. NewEngine derives BOTH the environment
// declarations and the declared-name set from this one list, so the two can never
// drift. (A variable present in the env but missing from declared would type-check
// yet be dropped from References, causing an eval-time unbound-variable error.)
var schema = []struct {
	name string
	typ  *celgo.Type
}{
	{VarStatus, celgo.IntType},
	{VarExitCode, celgo.IntType},
	{VarBody, celgo.DynType},
	{VarBodyText, celgo.StringType},
	{VarAnswer, celgo.StringType},
	{VarTokens, celgo.IntType},
	{VarCost, celgo.DoubleType},
	{VarLatencyMs, celgo.IntType},
	{VarErrors, celgo.IntType},
	{VarTools, celgo.ListType(celgo.StringType)},
	{VarServices, celgo.ListType(celgo.StringType)},
}

// NewEngine builds the CEL environment from the single-source schema.
func NewEngine() (*Engine, error) {
	opts := make([]celgo.EnvOption, 0, len(schema))
	declared := make(map[string]bool, len(schema))
	for _, v := range schema {
		opts = append(opts, celgo.Variable(v.name, v.typ))
		declared[v.name] = true
	}
	env, err := celgo.NewEnv(opts...)
	if err != nil {
		return nil, fmt.Errorf("cel: building environment: %w", err)
	}
	return &Engine{env: env, declared: declared}, nil
}

// Program is a type-checked, compiled CEL expression whose result type is bool.
type Program struct {
	expr string
	prg  celgo.Program
	refs []string
}

// Compile type-checks expr against the schema. It returns a descriptive error on
// a syntax error, an unknown variable, a type error, or a non-bool result type.
func (e *Engine) Compile(expr string) (*Program, error) {
	ast, err := e.check(expr)
	if err != nil {
		return nil, err
	}
	// Result type must be bool (no silent fallback — invariant 4).
	if !ast.OutputType().IsExactType(celgo.BoolType) {
		return nil, fmt.Errorf("cel: expression %q must evaluate to bool, got %s", expr, ast.OutputType())
	}
	prg, refs, err := e.program(expr, ast)
	if err != nil {
		return nil, err
	}
	return &Program{expr: expr, prg: prg, refs: refs}, nil
}

// ValueProgram is a type-checked, compiled CEL expression whose result may have any type.
type ValueProgram struct {
	expr      string
	prg       celgo.Program
	refs      []string
	selection bool
}

// CompileValue is Compile without the rule that the result is a bool. The caller decides
// which results it accepts.
func (e *Engine) CompileValue(expr string) (*ValueProgram, error) {
	ast, err := e.check(expr)
	if err != nil {
		return nil, err
	}
	prg, refs, err := e.program(expr, ast)
	if err != nil {
		return nil, err
	}
	return &ValueProgram{expr: expr, prg: prg, refs: refs, selection: e.isSelection(ast.NativeRep().Expr())}, nil
}

// References returns the schema variables the expression uses, sorted.
func (p *ValueProgram) References() []string { return slices.Clone(p.refs) }

// IsSelection reports whether the expression only picks a value out of one variable, such
// as body.items[0].id: it computes nothing, so the result is a value the caller bound.
func (p *ValueProgram) IsSelection() bool { return p.selection }

// Eval runs the program against a bound variable map and returns the result as a Go value,
// nil for null.
func (p *ValueProgram) Eval(vars map[string]any) (any, error) {
	out, _, err := p.prg.Eval(vars)
	if err != nil {
		return nil, fmt.Errorf("cel: evaluating %q: %w", p.expr, err)
	}
	if out == types.NullValue { // its Value is a protobuf enum
		return nil, nil
	}
	return out.Value(), nil
}

// isSelection accepts a schema variable, a field of a selection, and a selection indexed by
// a literal. has(body.a) is a select node too, but it answers a question about the field.
func (e *Engine) isSelection(x celast.Expr) bool {
	switch x.Kind() {
	case celast.IdentKind:
		return e.declared[x.AsIdent()]
	case celast.SelectKind:
		return !x.AsSelect().IsTestOnly() && e.isSelection(x.AsSelect().Operand())
	case celast.CallKind:
		call := x.AsCall()
		return call.FunctionName() == operators.Index &&
			call.Args()[1].Kind() == celast.LiteralKind && e.isSelection(call.Args()[0])
	}
	return false
}

// check parses expr and type-checks it against the schema.
func (e *Engine) check(expr string) (*celgo.Ast, error) {
	ast, iss := e.env.Compile(expr)
	if iss != nil && iss.Err() != nil {
		return nil, fmt.Errorf("cel: compiling %q: %w", expr, iss.Err())
	}
	return ast, nil
}

// program builds the runnable form of a checked expression, and lists the schema variables
// it uses.
func (e *Engine) program(expr string, ast *celgo.Ast) (celgo.Program, []string, error) {
	prg, err := e.env.Program(ast)
	if err != nil {
		return nil, nil, fmt.Errorf("cel: building program for %q: %w", expr, err)
	}
	return prg, references(ast, e.declared), nil
}

// references returns the declared schema variables the expression uses, sorted.
func references(ast *celgo.Ast, declared map[string]bool) []string {
	seen := map[string]bool{}
	collectReferences(ast.NativeRep().Expr(), declared, nil, seen)
	out := slices.AppendSeq(make([]string, 0, len(seen)), maps.Keys(seen))
	slices.Sort(out)
	return out
}

// collectReferences adds to seen the schema variables that x uses. bound holds the names
// that the macros around x declare: there, such a name means the macro's variable. The
// checker writes a name with a leading dot where it means the schema's variable anyway.
func collectReferences(x celast.Expr, declared map[string]bool, bound []string, seen map[string]bool) {
	walk := func(x celast.Expr, bound []string) { collectReferences(x, declared, bound, seen) }
	switch x.Kind() {
	case celast.IdentKind:
		name, outer := strings.CutPrefix(x.AsIdent(), ".")
		if declared[name] && (outer || !slices.Contains(bound, name)) {
			seen[name] = true
		}
	case celast.SelectKind:
		walk(x.AsSelect().Operand(), bound)
	case celast.CallKind:
		walk(x.AsCall().Target(), bound) // of no kind, so skipped, in a call without one
		for _, arg := range x.AsCall().Args() {
			walk(arg, bound)
		}
	case celast.ListKind:
		for _, el := range x.AsList().Elements() {
			walk(el, bound)
		}
	case celast.MapKind:
		for _, entry := range x.AsMap().Entries() {
			walk(entry.AsMapEntry().Key(), bound)
			walk(entry.AsMapEntry().Value(), bound)
		}
	case celast.StructKind:
		for _, field := range x.AsStruct().Fields() {
			walk(field.AsStructField().Value(), bound)
		}
	case celast.ComprehensionKind:
		collectMacroReferences(x.AsComprehension(), declared, bound, seen)
	}
}

// collectMacroReferences does the same for a macro such as exists, which declares variables
// for its loop. Its range and its start value are outside their scope.
func collectMacroReferences(c celast.ComprehensionExpr, declared map[string]bool, bound []string, seen map[string]bool) {
	result := append(slices.Clone(bound), c.AccuVar())
	loop := append(slices.Clone(result), c.IterVar(), c.IterVar2())
	collectReferences(c.IterRange(), declared, bound, seen)
	collectReferences(c.AccuInit(), declared, bound, seen)
	collectReferences(c.LoopCondition(), declared, loop, seen)
	collectReferences(c.LoopStep(), declared, loop, seen)
	collectReferences(c.Result(), declared, result, seen)
}

// References returns the schema variables the expression actually uses (sorted),
// so the caller binds and parses only what is needed (§6).
func (p *Program) References() []string {
	out := make([]string, len(p.refs))
	copy(out, p.refs)
	return out
}

// Eval runs the program against a bound variable map and returns the bool result.
func (p *Program) Eval(vars map[string]any) (bool, error) {
	out, _, err := p.prg.Eval(vars)
	if err != nil {
		return false, fmt.Errorf("cel: evaluating %q: %w", p.expr, err)
	}
	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("cel: expression %q did not return bool, got %T", p.expr, out.Value())
	}
	return b, nil
}
