package engine

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/config"
)

// checkHTTP completes an http target, which config.Resolve requires. Nothing is sent.
var checkHTTP = config.HTTP{URL: "http://localhost:8080", Method: "POST"}

// compose runs the three composition calls in the order mentat.Run makes them and
// returns the first refusal.
func compose(cfg config.Resolved) error {
	cor, err := BuildCorrelator(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	st, err := BuildStore(cfg)
	if err != nil {
		return err
	}
	_, err = Build(cfg, st, cor)
	return err
}

// TestCheckConfigAgreesWithComposition drives CheckConfig and real composition over one
// config per row. When composition refuses, its error must be the text of one of the
// defects, so the two cannot describe the same config differently.
func TestCheckConfigAgreesWithComposition(t *testing.T) {
	t.Parallel()
	shell := map[string]config.Target{"bot": {Adapter: "shell"}}
	tests := []struct {
		name string
		cfg  config.Config
		// wantOptions holds the Option of each expected defect, in order.
		wantOptions []string
	}{
		{name: "usable config", cfg: config.Config{Store: "tempo", Targets: shell}},
		{name: "explicit claude backend", cfg: config.Config{Store: "tempo", Judge: config.JudgeConfig{Backend: "claude"}, Targets: shell}},
		{name: "unknown store", cfg: config.Config{Store: "telepathy", Targets: shell}, wantOptions: []string{"WithStore"}},
		{name: "unknown judge", cfg: config.Config{Store: "tempo", Judge: config.JudgeConfig{Backend: "oracle"}}, wantOptions: []string{"WithJudge"}},
		{name: "malformed interval", cfg: config.Config{Store: "tempo", Poll: config.PollSpec{Interval: "soon"}}, wantOptions: []string{""}},
		{name: "malformed timeout", cfg: config.Config{Store: "tempo", Poll: config.PollSpec{Timeout: "later"}}, wantOptions: []string{""}},
		{name: "unregistered adapter", cfg: config.Config{Store: "tempo", Targets: map[string]config.Target{"bot": {Adapter: "kafka"}}}, wantOptions: []string{"WithDriver"}},
		{
			name: "all of them at once",
			cfg: config.Config{
				Store:   "telepathy",
				Poll:    config.PollSpec{Interval: "soon", Timeout: "later"},
				Judge:   config.JudgeConfig{Backend: "oracle"},
				Targets: map[string]config.Target{"b": {Adapter: "kafka"}, "a": {Adapter: "nats"}, "ok": {Adapter: "http", HTTP: checkHTTP}},
			},
			wantOptions: []string{"", "", "WithStore", "WithJudge", "WithDriver", "WithDriver"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := mustResolve(t, tt.cfg)
			defects := CheckConfig(cfg)
			if len(defects) != len(tt.wantOptions) {
				t.Fatalf("CheckConfig = %v, want %d defects", defects, len(tt.wantOptions))
			}
			for i, want := range tt.wantOptions {
				if defects[i].Option != want {
					t.Errorf("defect %d (%v) Option = %q, want %q", i, defects[i].Err, defects[i].Option, want)
				}
			}

			err := compose(cfg)
			if (err != nil) != (len(defects) > 0) {
				t.Fatalf("composition error = %v, but CheckConfig = %v", err, defects)
			}
			if err == nil {
				return
			}
			for _, d := range defects {
				if strings.HasPrefix(d.Err.Error(), err.Error()) {
					return
				}
			}
			t.Errorf("composition refused with %q, which no defect reports: %v", err, defects)
		})
	}
}

// TestCheckConfigAcceptsEveryBuiltin reads the names from an engine Build composed, so a
// built-in driver or judge registered outside the shared path fails here.
func TestCheckConfigAcceptsEveryBuiltin(t *testing.T) {
	t.Parallel()
	eng, err := Build(mustResolve(t, config.Config{}), nil, nil)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	drivers, judges := eng.reg.Drivers(), eng.reg.Judges()
	if len(drivers) == 0 || len(judges) == 0 {
		t.Fatalf("no built-ins to check: drivers %v, judges %v", drivers, judges)
	}
	for _, name := range drivers {
		cfg := config.Config{Store: "tempo", Targets: map[string]config.Target{"t": {Adapter: name, HTTP: checkHTTP}}}
		if got := CheckConfig(mustResolve(t, cfg)); len(got) != 0 {
			t.Errorf("built-in adapter %q: CheckConfig = %v, want none", name, got)
		}
	}
	for _, name := range judges {
		cfg := config.Config{Store: "tempo", Judge: config.JudgeConfig{Backend: name}}
		if got := CheckConfig(mustResolve(t, cfg)); len(got) != 0 {
			t.Errorf("built-in judge %q: CheckConfig = %v, want none", name, got)
		}
	}
}

// TestCheckConfigDoesNotOpenTheStore pins the no-I/O promise: BuildStore reads the file
// store's directory and fails on a missing one, CheckConfig does not look.
func TestCheckConfigDoesNotOpenTheStore(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Store: "file", StorePath: filepath.Join(t.TempDir(), "absent")}
	if err := compose(mustResolve(t, cfg)); err == nil {
		t.Fatal("composition accepted a missing store directory; this test no longer shows a difference")
	}
	if got := CheckConfig(mustResolve(t, cfg)); len(got) != 0 {
		t.Errorf("CheckConfig = %v, want none", got)
	}
}
