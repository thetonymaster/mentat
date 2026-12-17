package mentat_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	mentat "github.com/thetonymaster/mentat"
)

// TestEveryEntryPointRefusesAConfigIdentically pins the exact error each composition
// failure produces, from every entry point that builds an engine. Rows that combine two
// defects pin the order of the checks.
func TestEveryEntryPointRefusesAConfigIdentically(t *testing.T) {
	t.Parallel()
	okTargets := map[string]mentat.Target{"bot": {Adapter: "shell"}}
	boom := errors.New("boom")
	tests := []struct {
		name string
		cfg  mentat.Config
		opts []mentat.Option
		want string
	}{
		{
			name: "unresolvable config",
			cfg:  mentat.Config{RunTimeout: "0s", Poll: mentat.PollSpec{Interval: "soon"}},
			want: `mentat: resolving config: run_timeout: must be > 0, got "0s" (use "unbounded" for no limit)`,
		},
		{
			name: "correlator before store",
			cfg:  mentat.Config{Store: "telepathy", Poll: mentat.PollSpec{Interval: "soon"}},
			want: `mentat: build correlator: poll.interval: invalid duration "soon": time: invalid duration "soon"`,
		},
		{
			name: "nil store factory before unknown store",
			cfg:  mentat.Config{Store: "telepathy"},
			opts: []mentat.Option{mentat.WithStore("mine", nil)},
			want: `mentat: WithStore "mine": nil factory; register a non-nil StoreFactory`,
		},
		{
			name: "unknown store before nil driver factory",
			cfg:  mentat.Config{Store: "telepathy"},
			opts: []mentat.Option{mentat.WithDriver("mine", nil)},
			want: `mentat: build store: unknown store "telepathy"`,
		},
		{
			name: "store factory failure",
			cfg:  mentat.Config{Store: "mine"},
			opts: []mentat.Option{mentat.WithStore("mine", func(mentat.Config) (mentat.TraceStore, error) { return nil, boom })},
			want: `mentat: build store: building store "mine": boom`,
		},
		{
			name: "nil driver factory before unknown judge",
			cfg:  mentat.Config{Judge: mentat.JudgeConfig{Backend: "oracle"}},
			opts: []mentat.Option{mentat.WithDriver("mine", nil)},
			want: `mentat: WithDriver "mine": nil factory; register a non-nil DriverFactory`,
		},
		{
			name: "unknown judge before unregistered adapter",
			cfg:  mentat.Config{Judge: mentat.JudgeConfig{Backend: "oracle"}, Targets: map[string]mentat.Target{"bot": {Adapter: "kafka"}}},
			want: `mentat: build engine: unknown judge backend "oracle"`,
		},
		{
			name: "unregistered adapter",
			cfg:  mentat.Config{Targets: map[string]mentat.Target{"bot": {Adapter: "kafka"}}},
			want: `mentat: build engine: engine: target "bot": adapter "kafka" has no registered driver (registered: http, shell)`,
		},
		{
			name: "adapter that clashes with a built-in",
			cfg:  mentat.Config{Targets: okTargets},
			opts: []mentat.Option{mentat.WithDriver("shell", func(mentat.Config) (mentat.Driver, error) { return nil, boom })},
			want: `mentat: build engine: engine: WithDriver: adapter "shell" is already registered (a built-in or an earlier registration); adapter names must be unique`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opts := append([]mentat.Option{mentat.WithFeatures("absent.feature")}, tt.opts...)
			res, runErr := mentat.Run(context.Background(), tt.cfg, opts...)
			if len(res.Scenarios) != 0 {
				t.Errorf("Run returned scenarios with a composition failure: %+v", res)
			}
			_, validateErr := mentat.Validate(context.Background(), tt.cfg, opts...)
			_, refErr := mentat.StepReference(context.Background(), tt.cfg, opts...)
			for entry, err := range map[string]error{"Run": runErr, "Validate": validateErr, "StepReference": refErr} {
				if got := fmt.Sprint(err); got != tt.want {
					t.Errorf("%s error:\n got  %s\n want %s", entry, got, tt.want)
				}
			}
		})
	}
}

// TestCancelledContextRefusesInspectionButNotRun pins a deliberate difference. Validate and
// StepReference refuse to start, while in Run a context that is already cancelled gives Results
// marked interrupted and no error, so the CLI can still write reports and exit 130.
func TestCancelledContextRefusesInspectionButNotRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	feature := writeFile(t, t.TempDir(), "cancelled.feature", `Feature: cancelled
  Scenario: never driven
    Given the agent target "bot"
    When I run scenario "echo"
    Then the result contains "never"
`)
	cfg := mentat.Config{Targets: map[string]mentat.Target{"bot": {Adapter: "shell", Command: []string{"echo"}}}}

	res, err := mentat.Run(ctx, cfg, mentat.WithFeatures(feature))
	if err != nil {
		t.Fatalf("Run error = %v, want nil", err)
	}
	if !res.Interrupted {
		t.Errorf("Interrupted = false, want true: %+v", res)
	}

	// The config is usable, so context.Canceled can only come from the check itself.
	if _, err := mentat.Validate(ctx, cfg, mentat.WithFeatures(feature)); !errors.Is(err, context.Canceled) {
		t.Errorf("Validate error = %v, want context.Canceled", err)
	}
	if _, err := mentat.StepReference(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Errorf("StepReference error = %v, want context.Canceled", err)
	}
}
