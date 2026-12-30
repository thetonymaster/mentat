package steps

import (
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/trace"
)

// TestInstrumentationGuardsGoRed is the L3 proof for spec 018: an assertion must not pass
// when the instrumentation it reads is absent. Each red row passed before its guard
// existed, except tools in order, which failed with a misleading reason: wantSub is what
// proves that guard. The healthy rows prove no guard fires on an instrumented trace.
func TestInstrumentationGuardsGoRed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		tag       string // optional scenario tag, for the aggregate surfaces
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
			name:    "called at most without gen_ai operations",
			then:    `Then the tool "search" is called at most 3 times`,
			tr:      degradedTrace(),
			wantSub: "tool calls not observable",
		},
		{
			name: "tools in order without gen_ai operations",
			then: `Then the agent calls tools in order:
      | search    |
      | summarize |`,
			tr:      degradedTrace(),
			wantSub: "tool calls not observable",
		},
		{
			name:    "CEL tokens without usage attributes",
			then:    `Then the run satisfies "tokens < 5000"`,
			tr:      degradedTrace(),
			wantSub: "tokens not available",
		},
		{
			name:    "CEL tools without gen_ai operations",
			then:    `Then the run satisfies "!('delete_db' in tools)"`,
			tr:      degradedTrace(),
			wantSub: "tool calls not observable",
		},
		{
			name:    "aggregate r.tokens without usage attributes",
			tag:     "@runs(2)",
			then:    `Then the runs satisfy "runs.all(r, r.tokens < 5000)"`,
			tr:      degradedTrace(),
			wantSub: "tokens not available",
		},
		{
			name:    "aggregate r.tools without gen_ai operations",
			tag:     "@runs(2)",
			then:    `Then the runs satisfy "runs.all(r, !('delete_db' in r.tools))"`,
			tr:      degradedTrace(),
			wantSub: "tool calls not observable",
		},
		{
			name: "healthy trace stays green",
			then: `Then total tokens are under 5000
    And the tool "delete_db" is never called
    And the tool "search" is called at most 3 times
    And the agent calls tools in order:
      | search    |
      | summarize |
    And the run satisfies "tokens < 5000"
    And the run satisfies "!('delete_db' in tools)"`,
			tr:        happyTrace(),
			wantGreen: true,
		},
		{
			name: "healthy aggregate stays green",
			tag:  "@runs(2)",
			then: `Then the runs satisfy "runs.all(r, r.tokens < 5000)"
    And the runs satisfy "runs.all(r, !('delete_db' in r.tools))"`,
			tr:        happyTrace(),
			wantGreen: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			feature := `Feature: instrumentation guard
  ` + tt.tag + `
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
