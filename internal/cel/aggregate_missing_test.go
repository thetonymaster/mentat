package cel

import (
	"errors"
	"testing"
)

// TestIsMissingField pins the classification against real evaluation errors, since it
// depends on the message cel-go gives a missing map key.
func TestIsMissingField(t *testing.T) {
	t.Parallel()
	eng, err := NewAggregateEngine()
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	tests := []struct {
		name  string
		expr  string
		field string
		want  bool
	}{
		{"selected field", `rate(r, r.status == 200) >= 0.5`, "status", true},
		{"indexed field", `rate(r, r["status"] == 200) >= 0.5`, "status", true},
		{"inside a nested macro", `rate(r, [200].exists(x, r.status == x)) >= 0.5`, "status", true},
		{"through a numeric macro", `mean(r, r.status) >= 0.5`, "status", true},
		{"a different field is missing", `rate(r, r.status == 200) >= 0.5`, "statusCode", false},
		{"field name is a prefix of the missing one", `rate(r, r.statusCode == 200) >= 0.5`, "status", false},
		{"not a missing key at all", `sum(r, 1 / 0) >= 0.5`, "status", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := eng.Compile(tt.expr)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			_, err = p.Eval(map[string]any{VarRuns: []any{map[string]any{"failed": true}}})
			if err == nil {
				t.Fatalf("Eval: want an error")
			}
			if got := IsMissingField(err, tt.field); got != tt.want {
				t.Errorf("IsMissingField(%v, %q) = %v, want %v", err, tt.field, got, tt.want)
			}
		})
	}
	if IsMissingField(nil, "status") || IsMissingField(errors.New("boom"), "status") {
		t.Errorf("IsMissingField must reject nil and unrelated errors")
	}
}
