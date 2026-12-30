package steps

import (
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/trace"
)

// TestInstrumentationGuardsGoRed is the L3 proof for spec 018: an assertion must not pass
// when the instrumentation it reads is absent. Each red row passed before its guard
// existed; the healthy row proves the guard does not fire on an instrumented trace.
func TestInstrumentationGuardsGoRed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		then      string
		tr        *trace.Trace
		wantGreen bool
		wantSub   string
	}{
		{
			name:    "token budget without usage attributes",
			then:    `Then total tokens are under 5000`,
			tr:      degradedTrace(),
			wantSub: "tokens not available",
		},
		{
			name:    "never-called without gen_ai operations",
			then:    `Then the tool "delete_db" is never called`,
			tr:      degradedTrace(),
			wantSub: "tool calls not observable",
		},
		{
			name: "healthy trace stays green",
			then: `Then total tokens are under 5000
    And the tool "delete_db" is never called`,
			tr:        happyTrace(),
			wantGreen: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			feature := `Feature: instrumentation guard
  Scenario: guard
    Given the agent target "bot"
    When I run scenario "happy"
    ` + tt.then + "\n"
			status, out := runInlineFeature(runsEngine(t, tt.tr), "instrumentation-guard", feature)
			if green := status == 0; green != tt.wantGreen {
				t.Fatalf("status = %d, want green = %v\n%s", status, tt.wantGreen, out)
			}
			if !strings.Contains(out, tt.wantSub) {
				t.Fatalf("output missing %q:\n%s", tt.wantSub, out)
			}
		})
	}
}
