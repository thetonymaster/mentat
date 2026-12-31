package cel

import (
	"reflect"
	"strings"
	"testing"
)

func TestEngineCompile(t *testing.T) {
	eng, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	tests := []struct {
		name    string
		expr    string
		wantErr bool
		errSub  string
	}{
		{name: "valid bool eq", expr: `status == 201`},
		{name: "valid list macro", expr: `"search" in tools`},
		{name: "valid conditional", expr: `status == 201 ? tokens < 5000 : tokens < 2000`},
		{name: "syntax error", expr: `status ==`, wantErr: true},
		{name: "unknown variable", expr: `nope == 1`, wantErr: true, errSub: "nope"},
		{name: "type error int vs string", expr: `status == "x"`, wantErr: true},
		{name: "non-bool result", expr: `tokens + 1`, wantErr: true, errSub: "bool"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := eng.Compile(tt.expr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Compile(%q) err=%v wantErr=%v", tt.expr, err, tt.wantErr)
			}
			if tt.errSub != "" && (err == nil || !strings.Contains(err.Error(), tt.errSub)) {
				t.Fatalf("Compile(%q): want error containing %q, got %v", tt.expr, tt.errSub, err)
			}
		})
	}
}

func TestEngineReferences(t *testing.T) {
	eng, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	prg, err := eng.Compile(`tokens < 5000 && status == 201`)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	got := prg.References()
	want := []string{"status", "tokens"} // sorted, deduped
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("References() = %v, want %v", got, want)
	}

	// A variable used multiple times must appear exactly once (dedup).
	prgDedup, err := eng.Compile(`status == 200 || status == 201 || status == 204`)
	if err != nil {
		t.Fatalf("Compile dedup: %v", err)
	}
	if got := prgDedup.References(); !reflect.DeepEqual(got, []string{"status"}) {
		t.Fatalf("References() dedup = %v, want [status]", got)
	}
}

// TestReferencesFollowScope: a macro may name its variable like a schema variable. Inside
// the macro the name then means the macro's variable, and a leading dot the schema's.
func TestReferencesFollowScope(t *testing.T) {
	t.Parallel()
	eng, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	vars := map[string]any{"cost": 0.25, "body": map[string]any{"xs": []any{1.0, 2.0}}}
	tests := []struct {
		name, expr string
		want       []string
	}{
		{name: "macro variable", expr: `body.xs.exists(cost, cost > 0.5)`, want: []string{"body"}},
		{name: "also used outside", expr: `cost < 0.5 && body.xs.exists(cost, cost > 0.5)`, want: []string{"body", "cost"}},
		{name: "used only after the macro", expr: `body.xs.exists(cost, cost > 0.5) && cost < 0.5`, want: []string{"body", "cost"}},
		{name: "in the macro's range", expr: `[cost].exists(cost, cost < 0.5)`, want: []string{"cost"}},
		{name: "leading dot inside the macro", expr: `body.xs.exists(cost, cost > .cost)`, want: []string{"body", "cost"}},
		{name: "leading dot outside a macro", expr: `.cost < 0.5`, want: []string{"cost"}},
		{name: "nested macros", expr: `body.xs.all(cost, body.xs.exists(x, x >= cost))`, want: []string{"body"}},
		{name: "macro with another variable", expr: `body.xs.exists(x, x > cost)`, want: []string{"body", "cost"}},
		{name: "map and filter", expr: `body.xs.map(cost, cost > 1.5, cost).filter(cost, cost > 1.5).size() == 1`, want: []string{"body"}},
		{name: "inside list, map and call", expr: `[{"a": cost}].size() == 1 && size([cost]) == 1`, want: []string{"cost"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			prg, err := eng.Compile(tt.expr)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if got := prg.References(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("References() = %v, want %v", got, tt.want)
			}
			// The caller binds only the references, so they must be enough to run it.
			bound := map[string]any{}
			for _, name := range prg.References() {
				bound[name] = vars[name]
			}
			if ok, err := prg.Eval(bound); err != nil || !ok {
				t.Errorf("Eval with %v bound = %v, %v; want true", tt.want, ok, err)
			}
		})
	}
}

func TestEngineEvalUnboundVariable(t *testing.T) {
	eng, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	prg, err := eng.Compile(`status == 201`)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	// status is declared (Compile succeeds) but not bound at Eval time.
	if _, err := prg.Eval(map[string]any{}); err == nil {
		t.Fatal("want error for unbound variable at Eval, got nil")
	}
}

func TestEngineEval(t *testing.T) {
	eng, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	tests := []struct {
		name string
		expr string
		vars map[string]any
		want bool
	}{
		{"int eq true", `status == 201`, map[string]any{"status": int64(201)}, true},
		{"int eq false", `status == 201`, map[string]any{"status": int64(200)}, false},
		{"list in true", `"search" in tools`, map[string]any{"tools": []string{"search", "summarize"}}, true},
		{"list in false", `"x" in tools`, map[string]any{"tools": []string{"search"}}, false},
		{"body dyn field", `body.ok == true`, map[string]any{"body": map[string]any{"ok": true}}, true},
		{"body null", `body == null`, map[string]any{"body": nil}, true},
		{"conditional true branch", `status == 201 ? tokens < 5000 : tokens < 2000`, map[string]any{"status": int64(201), "tokens": int64(3000)}, true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			prg, err := eng.Compile(tt.expr)
			if err != nil {
				t.Fatalf("Compile(%q): %v", tt.expr, err)
			}
			got, err := prg.Eval(tt.vars)
			if err != nil {
				t.Fatalf("Eval(%q): %v", tt.expr, err)
			}
			if got != tt.want {
				t.Fatalf("Eval(%q) = %v, want %v", tt.expr, got, tt.want)
			}
		})
	}
}

// TestCompileValue covers what an expression evaluates to, and which expressions count as
// a selection: one variable, then fields and literal indexes.
func TestCompileValue(t *testing.T) {
	t.Parallel()
	vars := map[string]any{
		VarStatus:   int64(201),
		VarBodyText: "raw",
		VarBody: map[string]any{
			"id": "a", "order-id": "b", "n": int64(7), "none": nil,
			"items": []any{map[string]any{"id": "c"}},
		},
	}
	tests := []struct {
		name          string
		expr          string
		want          any
		wantRefs      []string
		wantSelection bool
		wantErr       string // fragment of the compile error
		wantEvalErr   string
	}{
		{name: "variable", expr: `status`, want: int64(201), wantRefs: []string{VarStatus}, wantSelection: true},
		{name: "text variable", expr: `bodyText`, want: "raw", wantRefs: []string{VarBodyText}, wantSelection: true},
		{name: "field", expr: `body.id`, want: "a", wantRefs: []string{VarBody}, wantSelection: true},
		{name: "parentheses", expr: `(body).id`, want: "a", wantRefs: []string{VarBody}, wantSelection: true},
		{name: "index and field", expr: `body.items[0].id`, want: "c", wantRefs: []string{VarBody}, wantSelection: true},
		{name: "quoted key", expr: `body["order-id"]`, want: "b", wantRefs: []string{VarBody}, wantSelection: true},
		{name: "null", expr: `body.none`, want: nil, wantRefs: []string{VarBody}, wantSelection: true},
		{name: "missing key", expr: `body.nope`, wantRefs: []string{VarBody}, wantSelection: true, wantEvalErr: `cel: evaluating "body.nope": no such key: nope`},
		{name: "trace variable", expr: `tools[0]`, wantRefs: []string{VarTools}, wantSelection: true, wantEvalErr: `cel: evaluating "tools[0]"`},
		{name: "operator", expr: `body.n * 2`, want: int64(14), wantRefs: []string{VarBody}},
		{name: "comparison", expr: `status == 201`, want: true, wantRefs: []string{VarStatus}},
		{name: "conversion", expr: `int(double(body.n))`, want: int64(7), wantRefs: []string{VarBody}},
		{name: "presence test", expr: `has(body.id)`, want: true, wantRefs: []string{VarBody}},
		{name: "method", expr: `bodyText.size()`, want: int64(3), wantRefs: []string{VarBodyText}},
		{name: "computed index", expr: `body.items[status - 201].id`, want: "c", wantRefs: []string{VarBody, VarStatus}},
		{name: "selection from a computed value", expr: `[body][0].id`, want: "a", wantRefs: []string{VarBody}},
		{name: "string literal", expr: `"x"`, want: "x", wantRefs: []string{}},
		{name: "a type is not a variable", expr: `int`, wantRefs: []string{}},
		{name: "syntax error", expr: `body.`, wantErr: `cel: compiling "body."`},
		{name: "unknown variable", expr: `headers.id`, wantErr: "undeclared reference to 'headers'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng, err := NewEngine()
			if err != nil {
				t.Fatalf("NewEngine: %v", err)
			}
			prg, err := eng.CompileValue(tt.expr)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("CompileValue(%q): %v", tt.expr, err)
			}
			if got := prg.References(); !reflect.DeepEqual(got, tt.wantRefs) {
				t.Errorf("References() = %q, want %q", got, tt.wantRefs)
			}
			if got := prg.IsSelection(); got != tt.wantSelection {
				t.Errorf("IsSelection() = %v, want %v", got, tt.wantSelection)
			}
			got, err := prg.Eval(vars)
			if tt.wantEvalErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantEvalErr) {
					t.Errorf("Eval error = %v, want one containing %q", err, tt.wantEvalErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Eval: %v", err)
			}
			if tt.expr != "int" && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Eval() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
