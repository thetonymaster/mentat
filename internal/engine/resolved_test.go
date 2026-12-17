package engine

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/result"
	"github.com/thetonymaster/mentat/internal/trace"
	"go.uber.org/mock/gomock"
)

// TestCompositionRefusesAZeroResolved covers the one unresolved value the type system still
// lets a caller pass.
func TestCompositionRefusesAZeroResolved(t *testing.T) {
	t.Parallel()
	ran := func(config.Config) (core.TraceStore, error) {
		t.Error("a store factory ran on a zero config.Resolved")
		return nil, nil
	}
	tests := []struct {
		name string
		call func(t *testing.T) (got any, err error)
	}{
		{name: "Build", call: func(t *testing.T) (any, error) {
			eng, err := Build(config.Resolved{}, nil, nil)
			if eng != nil {
				t.Error("Build returned an engine")
			}
			return nil, err
		}},
		{name: "BuildStore", call: func(*testing.T) (any, error) { return BuildStore(config.Resolved{}, WithExtraStore("", ran)) }},
		{name: "BuildCorrelator", call: func(*testing.T) (any, error) {
			return BuildCorrelator(config.Resolved{}, slog.New(slog.DiscardHandler))
		}},
		{name: "CheckConfig", call: func(t *testing.T) (any, error) {
			defects := CheckConfig(config.Resolved{})
			if len(defects) != 1 {
				t.Fatalf("CheckConfig = %v, want exactly one defect", defects)
			}
			if defects[0].Option != "" {
				t.Errorf("Option = %q, but no registration fixes this", defects[0].Option)
			}
			return nil, defects[0].Err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := tt.call(t)
			if err == nil || !strings.Contains(err.Error(), "config.Resolve") {
				t.Fatalf("err = %v, want one naming config.Resolve", err)
			}
			if got != nil {
				t.Errorf("returned %v alongside its error", got)
			}
		})
	}
}

// TestBuildSizesSlotsFromTheResolvedConfig uses each adapter's own default, so an engine
// that substitutes a limit of its own gives itself away on the http target.
func TestBuildSizesSlotsFromTheResolvedConfig(t *testing.T) {
	t.Parallel()
	eng, err := Build(mustResolve(t, config.Config{Targets: map[string]config.Target{
		"api":     {Adapter: "http", HTTP: checkHTTP},
		"cli":     {Adapter: "shell"},
		"limited": {Adapter: "http", HTTP: checkHTTP, MaxConcurrency: 3},
	}}), nil, nil)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for name, want := range map[string]int{"api": 8, "cli": 1, "limited": 3} {
		if got := cap(eng.sems[name]); got != want {
			t.Errorf("target %q has %d slots, want %d", name, got, want)
		}
	}
}

// TestFactoriesCannotChangeTheEnginesConfig lets every factory Build runs rewrite the
// targets it was given. Neither the engine nor a later Build from the same Resolved may
// see it.
func TestFactoriesCannotChangeTheEnginesConfig(t *testing.T) {
	t.Parallel()
	change := func(c config.Config) {
		c.Targets["cli"].Command[0] = "changed"
		c.Targets["added"] = config.Target{Adapter: "shell"}
	}
	resolved := mustResolve(t, config.Config{
		Judge:   config.JudgeConfig{Backend: "mine"},
		Targets: map[string]config.Target{"cli": {Adapter: "shell", Command: []string{"original"}}},
	})
	tests := []struct {
		name string
		opt  Option
	}{
		{name: "driver", opt: WithExtraDriver("d", func(c config.Config) (core.Driver, error) {
			change(c)
			return extraStubDriver{}, nil
		})},
		{name: "comparator", opt: WithExtraComparator("c", func(c config.Config) (core.Comparator, error) {
			change(c)
			return extraStubComparator{}, nil
		})},
		{name: "reporter", opt: WithExtraReporter("r", func(c config.Config) (result.Reporter, error) {
			change(c)
			return &extraStubReporter{}, nil
		})},
		{name: "judge", opt: nil}, // every row's judge changes its copy
	}
	judge := WithExtraJudge("mine", func(c config.Config) (core.Judge, error) {
		change(c)
		return extraStubJudge{}, nil
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opts := []Option{judge}
			if tt.opt != nil {
				opts = append(opts, tt.opt)
			}
			eng, err := Build(resolved, nil, nil, opts...)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if _, ok := eng.Adapter("added"); ok || eng.cfg.Targets["cli"].Command[0] != "original" {
				t.Errorf("the engine sees a factory's change: %+v", eng.cfg.Targets)
			}
		})
	}
}

// headerWriter is a custom driver that adds a header to the spec it is given.
type headerWriter struct{ seen []int }

func (d *headerWriter) Run(_ context.Context, spec core.RunSpec) (core.RunResult, error) {
	d.seen = append(d.seen, len(spec.HTTP.Headers))
	spec.HTTP.Headers[fmt.Sprintf("X-Run-%d", len(d.seen))] = "1"
	return core.RunResult{}, nil
}

// TestDriverCannotChangeLaterRuns gives a driver a header map it may write to: the change
// must not reach the next run, nor race with a parallel one.
func TestDriverCannotChangeLaterRuns(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-x").Times(2)
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(&trace.Trace{Spans: []*trace.Span{{Name: "root"}}}, nil).Times(2)
	drv := &headerWriter{}
	eng, err := Build(mustResolve(t, config.Config{Targets: map[string]config.Target{
		"svc": {Adapter: "writer", HTTP: config.HTTP{Headers: map[string]string{"A": "1"}}, MaxConcurrency: 1},
	}}), mocks.NewMockTraceStore(ctrl), cor,
		WithExtraDriver("writer", func(config.Config) (core.Driver, error) { return drv, nil }))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := eng.DriveN(context.Background(), "svc", nil, 2, false); err != nil {
		t.Fatalf("DriveN: %v", err)
	}
	if !slices.Equal(drv.seen, []int{1, 1}) {
		t.Errorf("headers seen per run = %v, want [1 1]: the first run's header leaked into the second", drv.seen)
	}
}
