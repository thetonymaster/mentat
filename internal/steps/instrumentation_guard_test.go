package steps

import (
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/trace"
)

// TestInstrumentationGuardsGoRed is the L3 proof for spec 018: a scenario whose
// assertion reads gen_ai attributes goes red on a trace that carries none, and the
// same assertion stays green on an instrumented trace.
func TestInstrumentationGuardsGoRed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		then      string
		tr        *trace.Trace
		wantGreen bool
		wantSub   string // substring of the output when the scenario goes red
	}{
		{
			name:    "never-called goes red on an uninstrumented trace",
			then:    `Then the tool "delete_db" is never called`,
			tr:      degradedTrace(),
			wantSub: "tool calls not observable",
		},
		{
			name:      "never-called stays green on an instrumented trace",
			then:      `Then the tool "delete_db" is never called`,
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
			if tt.wantGreen {
				if status != 0 {
					t.Fatalf("status = %d, want 0 on an instrumented trace\n%s", status, out)
				}
				return
			}
			if status == 0 {
				t.Fatalf("status = 0, want non-zero: the assertion passed with nothing to read\n%s", out)
			}
			if !strings.Contains(out, tt.wantSub) {
				t.Fatalf("output does not contain %q\n%s", tt.wantSub, out)
			}
		})
	}
}
