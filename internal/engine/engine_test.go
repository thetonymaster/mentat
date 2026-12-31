package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/correlate"
	"github.com/thetonymaster/mentat/internal/registry"
	"github.com/thetonymaster/mentat/internal/testio"
	"github.com/thetonymaster/mentat/internal/trace"
)

// stubStoredTrace stubs the feature-004 store seam pair (FetchPayload +
// DecodePayload) on st to serve tr for every trace id, with a byte-stable
// payload so the correlator's stability gate converges exactly as the old
// constant-trace GetByID stub did.
func stubStoredTrace(st *mocks.MockTraceStore, tr *trace.Trace) {
	st.EXPECT().FetchPayload(gomock.Any(), gomock.Any()).Return([]byte("payload"), nil).AnyTimes()
	st.EXPECT().DecodePayload(gomock.Any(), gomock.Any()).Return(tr, nil).AnyTimes()
}

func TestDriveProducesEvidenceFromStore(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1, Completeness: noSettle},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}

	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "run-1"}}, nil).AnyTimes()
	stubStoredTrace(st, tr)

	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	ev, err := eng.Drive(context.Background(), "echo", nil)
	if err != nil {
		t.Fatalf("Drive: %v", err)
	}
	if ev.RunID != "run-1" || ev.Output.Answer != "hi" || len(ev.Trace.Spans) != 1 {
		t.Fatalf("evidence wrong: %+v", ev)
	}
}

// TestDriveAppliesExtractPolicy proves the US8 plumbing end-to-end: a target's
// `extract` policy rides from config.Target through driveOnce's RunSpec into the
// shell driver, which applies it to stdout. Marker mode extracts the text after
// the LAST marker; an absent marker is a hard run failure naming the marker (no
// silent empty-answer fallback), surfaced as a Drive error.
func TestDriveAppliesExtractPolicy(t *testing.T) {
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	newEngine := func(t *testing.T, target config.Target) *Engine {
		ctrl := gomock.NewController(t)
		st := mocks.NewMockTraceStore(ctrl)
		st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "run-x"}}, nil).AnyTimes()
		stubStoredTrace(st, tr)
		cor := correlate.New(func() string { return "run-x" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
		cfg := config.Config{
			Poll:    config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
			Targets: map[string]config.Target{"agent": target},
		}
		eng, err := Build(mustResolve(t, cfg), st, cor)
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		return eng
	}

	t.Run("marker policy extracts text after the last marker", func(t *testing.T) {
		eng := newEngine(t, config.Target{
			Adapter:        "shell",
			Command:        []string{"sh", "-c", `printf 'ANSWER: one\nANSWER: two\n'`},
			MaxConcurrency: 1,
			Completeness:   noSettle,
			Extract:        config.ExtractConfig{Mode: "marker", Marker: "ANSWER:"},
		})
		ev, err := eng.Drive(context.Background(), "agent", nil)
		if err != nil {
			t.Fatalf("Drive: %v", err)
		}
		if ev.Output.Answer != "two" {
			t.Fatalf("Answer = %q, want %q (text after the last marker)", ev.Output.Answer, "two")
		}
	})

	t.Run("absent marker fails the drive naming the marker", func(t *testing.T) {
		eng := newEngine(t, config.Target{
			Adapter:        "shell",
			Command:        []string{"sh", "-c", `printf 'no marker here\n'`},
			MaxConcurrency: 1,
			Completeness:   noSettle,
			Extract:        config.ExtractConfig{Mode: "marker", Marker: "<<RESULT>>"},
		})
		_, err := eng.Drive(context.Background(), "agent", nil)
		if err == nil {
			t.Fatal("expected a run failure for an absent marker, got nil")
		}
		if !strings.Contains(err.Error(), "<<RESULT>>") {
			t.Fatalf("error %q does not name the marker %q", err.Error(), "<<RESULT>>")
		}
	})
}

func TestDriveUnknownTarget(t *testing.T) {
	tests := []struct {
		name    string
		target  string
		wantErr string
	}{
		{
			name:    "unknown target returns descriptive error",
			target:  "nonexistent",
			wantErr: `unknown target "nonexistent"`,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets:      map[string]config.Target{},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			_, err = eng.Drive(context.Background(), tt.target, nil)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// TestDriveUnknownAdapter exercises driveOnce's defensive driver guard. Since
// feature 005 (D3/FR-005) adapter existence is validated at engine.Build (see
// TestBuildRejectsUnregisteredAdapter), so a phantom adapter can no longer reach
// Drive through Build. This white-box test constructs the Engine directly to reach
// the same descriptive Drive-time error, kept as defense-in-depth for an engine
// built outside the composition root or a registry mutated after Build.
func TestDriveUnknownAdapter(t *testing.T) {
	tests := []struct {
		name    string
		adapter string
		wantErr string
	}{
		{
			name:    "missing driver returns descriptive error",
			adapter: "unknownadapter",
			wantErr: `no driver for adapter "unknownadapter"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := &Engine{
				cfg: config.Config{
					OTLPEndpoint: "http://localhost:4318",
					Targets: map[string]config.Target{
						"mytarget": {Adapter: tt.adapter, Command: []string{"echo"}, MaxConcurrency: 1},
					},
				},
				// An empty per-engine registry has no drivers, so driveOnce hits its
				// runtime "no driver for adapter" guard — the path under test — instead
				// of Build's startup adapter validation.
				reg: registry.New(),
			}
			_, err := eng.Drive(context.Background(), "mytarget", nil)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestComparatorLookup(t *testing.T) {
	tests := []struct {
		name       string
		comparator string
		wantFound  bool
	}{
		{"sequence comparator registered", "sequence", true},
		{"budgets comparator registered", "budgets", true},
		{"result comparator registered", "result", true},
		{"unknown comparator not found", "notexist", false},
	}
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, found := eng.Comparator(tt.comparator)
			if found != tt.wantFound {
				t.Fatalf("Comparator(%q) found=%v want=%v", tt.comparator, found, tt.wantFound)
			}
		})
	}
}

func TestDriveResolveError(t *testing.T) {
	tests := []struct {
		name        string
		wantErrSubs []string
	}{
		{
			name:        "resolve failure is wrapped with engine prefix and run id",
			wantErrSubs: []string{"engine: resolve run", "run-1", "store down"},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1},
				},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			cor := mocks.NewMockCorrelator(ctrl)
			cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
			cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.New("store down"))

			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			_, err = eng.Drive(context.Background(), "echo", nil)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			for _, sub := range tt.wantErrSubs {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q does not contain %q", err.Error(), sub)
				}
			}
		})
	}
}

func TestDriveSemaphoreRespectsContextCancellation(t *testing.T) {
	tests := []struct {
		name    string
		wantErr string
	}{
		{
			name:    "cancelled context returns error instead of blocking on full semaphore",
			wantErr: "engine: drive",
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"sut": {Adapter: "shell", Command: []string{"echo", "hi"}, MaxConcurrency: 1},
				},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			// Driver must NOT be called — context is cancelled before slot is free.
			cor := mocks.NewMockCorrelator(ctrl)
			cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-cancel").AnyTimes()

			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			// Fill the single slot so any Drive call must wait.
			eng.sems["sut"] <- struct{}{}

			ctx, cancel := context.WithCancel(context.Background())
			cancel() // pre-cancel

			done := make(chan error, 1)
			go func() {
				_, runErr := eng.Drive(ctx, "sut", nil)
				done <- runErr
			}()
			select {
			case err = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("Drive blocked waiting on semaphore after context cancellation")
			}
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled in error chain, got: %v", err)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErr)
			}

			// Release the slot we filled manually so the engine is clean.
			<-eng.sems["sut"]
		})
	}
}

func TestDrivePinned(t *testing.T) {
	pinnedTrace := &trace.Trace{Spans: []*trace.Span{{Name: "stored"}}, Roots: []*trace.Span{{Name: "stored"}}}

	tests := []struct {
		name        string
		runID       string
		resolveRet  *trace.Trace
		resolveErr  error
		wantErrSubs []string
		wantRunID   string
	}{
		{
			name:       "pinned happy path returns evidence without injecting or driving",
			runID:      "pinned-abc",
			resolveRet: pinnedTrace,
			wantRunID:  "pinned-abc",
		},
		{
			name:        "pinned resolve-error path returns wrapped error with run id",
			runID:       "pinned-xyz",
			resolveErr:  errors.New("trace not found"),
			wantErrSubs: []string{"pinned-xyz", "trace not found"},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets:      map[string]config.Target{},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			cor := mocks.NewMockCorrelator(ctrl)
			// Inject must NOT be called — the absent EXPECT proves drive/inject is bypassed.
			// A pinned run is by definition saved/historical (plan U1): the pinned
			// branch must use the known-complete mode. Resolve(...).Times(0) forbids
			// the live stability-gated path (FR-004: live-only, never historical).
			cor.EXPECT().ResolveComplete(gomock.Any(), gomock.Any(), tt.runID).Return(tt.resolveRet, tt.resolveErr)
			cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)

			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			eng.PinRun(tt.runID)

			ev, err := eng.Drive(context.Background(), "unused", nil)
			if len(tt.wantErrSubs) > 0 {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				for _, sub := range tt.wantErrSubs {
					if !strings.Contains(err.Error(), sub) {
						t.Fatalf("error %q does not contain %q", err.Error(), sub)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Drive pinned: %v", err)
			}
			if ev.RunID != tt.wantRunID {
				t.Fatalf("RunID got %q, want %q", ev.RunID, tt.wantRunID)
			}
			if ev.Trace != tt.resolveRet {
				t.Fatalf("Trace got %v, want %v", ev.Trace, tt.resolveRet)
			}
		})
	}
}

func TestDriveRunError(t *testing.T) {
	tests := []struct {
		name        string
		command     []string
		wantErrSubs []string
	}{
		{
			name:        "nonexistent binary causes driver error wrapped with engine: drive",
			command:     []string{"/nonexistent/mentat-no-such-binary"},
			wantErrSubs: []string{"engine: drive"},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"sut": {Adapter: "shell", Command: tt.command, MaxConcurrency: 1, Completeness: noSettle},
				},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			cor := correlate.New(func() string { return "run-x" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			_, err = eng.Drive(context.Background(), "sut", nil)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			for _, sub := range tt.wantErrSubs {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q does not contain %q", err.Error(), sub)
				}
			}
		})
	}
}

// TestDriveOnceFailureEvidence pins the A2/A6 contract on the Evidence a failed
// driveOnce returns: FailureMsg carries the wrapped engine error on every failure
// path, and a resolve failure RETAINS the real driver Output (the driver did
// succeed) — it is no longer dropped.
func TestDriveOnceFailureEvidence(t *testing.T) {
	tests := []struct {
		name            string
		mode            string // "resolve" | "driver"
		command         []string
		wantFailureKind string
		wantAnswer      string // real driver Output retained iff resolve failure
		wantMsgSub      string
	}{
		{
			name:            "resolve failure retains real driver output and carries msg",
			mode:            "resolve",
			command:         []string{"sh", "-c", "echo hi"},
			wantFailureKind: core.FailureKindResolve,
			wantAnswer:      "hi",
			wantMsgSub:      "resolve",
		},
		{
			name:            "driver failure carries wrapped driver error msg",
			mode:            "driver",
			command:         []string{"/nonexistent/mentat-no-such-binary"},
			wantFailureKind: core.FailureKindDriver,
			wantAnswer:      "",
			wantMsgSub:      "engine: drive",
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"sut": {Adapter: "shell", Command: tt.command, MaxConcurrency: 1, Completeness: noSettle},
				},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			var cor core.Correlator
			if tt.mode == "resolve" {
				mc := mocks.NewMockCorrelator(ctrl)
				mc.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
				mc.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errors.New("store down"))
				cor = mc
			} else {
				cor = correlate.New(func() string { return "run-x" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
			}
			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			ev, err := eng.driveOnce(context.Background(), "sut", nil, "")
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !ev.Failed {
				t.Fatalf("ev.Failed = false, want true: %+v", ev)
			}
			if ev.FailureKind != tt.wantFailureKind {
				t.Fatalf("FailureKind = %q, want %q", ev.FailureKind, tt.wantFailureKind)
			}
			if ev.Output.Answer != tt.wantAnswer {
				t.Fatalf("Output.Answer = %q, want %q (real driver output must be retained on resolve failure)", ev.Output.Answer, tt.wantAnswer)
			}
			if ev.FailureMsg == "" {
				t.Fatal("FailureMsg is empty; want the wrapped engine error text")
			}
			if ev.FailureMsg != err.Error() {
				t.Fatalf("FailureMsg = %q, want equal to returned error %q", ev.FailureMsg, err.Error())
			}
			if !strings.Contains(ev.FailureMsg, tt.wantMsgSub) {
				t.Fatalf("FailureMsg %q does not contain %q", ev.FailureMsg, tt.wantMsgSub)
			}
		})
	}
}

func TestAggregateComparatorLookup(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, ok := eng.AggregateComparator("aggregate-cel"); !ok {
		t.Fatalf("aggregate-cel must be registered")
	}
	if _, ok := eng.AggregateComparator("nope"); ok {
		t.Fatalf("unknown aggregate comparator must not be found")
	}
}

func TestDriveNCollectsSamples(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1, Completeness: noSettle},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "t"}}, nil).AnyTimes()
	stubStoredTrace(st, tr)

	var mu sync.Mutex
	var n int
	cor := correlate.New(func() string {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Sprintf("run-%d", n)
	}, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	evs, err := eng.DriveN(context.Background(), "echo", nil, 3, false)
	if err != nil {
		t.Fatalf("DriveN: %v", err)
	}
	if len(evs) != 3 {
		t.Fatalf("got %d samples, want 3", len(evs))
	}
	seen := map[string]bool{}
	for _, ev := range evs {
		if ev.Failed {
			t.Fatalf("unexpected failed sample: %+v", ev)
		}
		seen[ev.RunID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("run ids not distinct: %v", seen)
	}
}

func TestDriveNResolveFailureBecomesSample(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1},
		},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-x").Times(2)
	// first resolve OK, second fails -> failed sample, not an aborted batch.
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}}
	// The exact match pins that the engine passes the contract it derives from the target,
	// not a bare RunID (feature 008 T008). Mode and Settle are config.Resolve's defaults
	// for a shell target.
	wantReq := core.ResolveRequest{RunID: "run-x", Contract: core.CompletenessContract{Kind: "spawned", Mode: "settle", Settle: 2 * time.Second}}
	gomock.InOrder(
		cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), wantReq).Return(tr, nil),
		cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), wantReq).Return(nil, errors.New("store down")),
	)
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	evs, err := eng.DriveN(context.Background(), "echo", nil, 2, false)
	if err != nil {
		t.Fatalf("DriveN must not error on a per-run resolve failure: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("got %d samples, want 2", len(evs))
	}
	if evs[0].Failed {
		t.Fatalf("first run should have succeeded")
	}
	if !evs[1].Failed || evs[1].FailureKind != core.FailureKindResolve {
		t.Fatalf("second run want failed/resolve, got %+v", evs[1])
	}
}

func TestDriveNPinnedRejectsMulti(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	eng.PinRun("pinned-1")
	if _, err := eng.DriveN(context.Background(), "x", nil, 2, false); err == nil {
		t.Fatalf("pinned + n>1 must error")
	}
}

// TestDriveNPinnedSingleRunResolvesStoredRunWithoutDriving pins the replay
// routing (feature 004, plan U1 + FR-004): the godog steps always call DriveN
// (never Drive), so a PINNED engine's n=1 DriveN must take the same
// known-complete pinned branch as Drive — resolve the stored run id via
// ResolveComplete, with no Inject, no SUT execution, and no live stability
// poll. Before this pin, DriveN(n=1) bypassed the pinned branch into
// driveOnce's live path: it re-DROVE the SUT and resolved a FRESH injected run
// id, so replay evaluated a new run instead of the stored one.
func TestDriveNPinnedSingleRunResolvesStoredRunWithoutDriving(t *testing.T) {
	pinnedTrace := &trace.Trace{Spans: []*trace.Span{{Name: "stored"}}, Roots: []*trace.Span{{Name: "stored"}}}
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		// No targets: any attempt to live-drive fails with "unknown target", so a
		// successful DriveN proves the pinned resolve-only branch was taken.
		Targets: map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	// Inject must NOT be called (no EXPECT): replay never mints a fresh run id.
	cor.EXPECT().ResolveComplete(gomock.Any(), gomock.Any(), "pinned-n1").Return(pinnedTrace, nil)
	// The live stability-gated mode is forbidden for a pinned run (FR-004).
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)

	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	eng.PinRun("pinned-n1")

	evs, err := eng.DriveN(context.Background(), "unused", nil, 1, false)
	if err != nil {
		t.Fatalf("DriveN pinned n=1: %v", err)
	}
	if len(evs) != 1 {
		t.Fatalf("want 1 evidence, got %d", len(evs))
	}
	if evs[0].RunID != "pinned-n1" {
		t.Fatalf("RunID: want %q, got %q", "pinned-n1", evs[0].RunID)
	}
	if evs[0].Trace != pinnedTrace {
		t.Fatalf("Trace: want the stored pinned forest, got %v", evs[0].Trace)
	}
}

func TestDriveNInvalidN(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := eng.DriveN(context.Background(), "x", nil, 0, false); err == nil {
		t.Fatalf("n=0 must error")
	}
}

func TestDriveNParallel(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 4, Completeness: noSettle},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "t"}}, nil).AnyTimes()
	stubStoredTrace(st, tr)

	var mu sync.Mutex
	var counter int
	cor := correlate.New(func() string {
		mu.Lock()
		defer mu.Unlock()
		counter++
		return fmt.Sprintf("run-%d", counter)
	}, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	evs, err := eng.DriveN(context.Background(), "echo", nil, 3, true)
	if err != nil {
		t.Fatalf("DriveN parallel: %v", err)
	}
	if len(evs) != 3 {
		t.Fatalf("got %d samples, want 3", len(evs))
	}
}

func TestDriveNSerialCancelledContext(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1},
		},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // pre-cancel
	_, err = eng.DriveN(ctx, "echo", nil, 3, false)
	if err == nil {
		t.Fatalf("cancelled context must error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled in chain, got: %v", err)
	}
}

func TestDriveNParallelStructuralError(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	// "unknown target" is structural — parallel DriveN must return it as error
	_, err = eng.DriveN(context.Background(), "nosuch", nil, 2, true)
	if err == nil {
		t.Fatalf("structural error in parallel mode must abort")
	}
}

func TestDriveNSerialStructuralError(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := eng.DriveN(context.Background(), "nosuch", nil, 3, false); err == nil || !strings.Contains(err.Error(), `unknown target "nosuch"`) {
		t.Fatalf("expected serial structural error to abort with unknown-target message, got: %v", err)
	}
}

func TestEngine_Pricing(t *testing.T) {
	cfg := config.Config{Pricing: config.Pricing{"m": {InputPerMTok: 1, OutputPerMTok: 2}}}
	eng, err := Build(mustResolve(t, cfg), nil, nil)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if eng.Pricing()["m"].InputPerMTok != 1 {
		t.Errorf("pricing not exposed: %+v", eng.Pricing())
	}
	if eng.Pricing()["m"].OutputPerMTok != 2 {
		t.Errorf("OutputPerMTok not exposed: %+v", eng.Pricing())
	}
}

func TestDriveHTTPTarget(t *testing.T) {
	var gotScenario, gotBaggage string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotScenario = r.Header.Get("X-Scenario")
		gotBaggage = r.Header.Get("baggage")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"confirmed"}`))
	}))
	defer srv.Close()

	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"checkout": {
				Adapter:        "http",
				MaxConcurrency: 8,
				Completeness:   noSettle,
				HTTP:           config.HTTP{URL: srv.URL, Method: http.MethodPost},
			},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "POST", Attrs: map[string]string{"service.name": "gateway"}}}}

	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "run-http"}}, nil).AnyTimes()
	stubStoredTrace(st, tr)

	cor := correlate.New(func() string { return "run-http" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	ev, err := eng.Drive(context.Background(), "checkout", []string{"--scenario", "happy"})
	if err != nil {
		t.Fatalf("Drive: %v", err)
	}
	if ev.Output.Status != http.StatusCreated {
		t.Errorf("Status = %d, want 201", ev.Output.Status)
	}
	if ev.Output.Answer != `{"status":"confirmed"}` {
		t.Errorf("Answer = %q", ev.Output.Answer)
	}
	if gotScenario != "happy" {
		t.Errorf("SUT saw X-Scenario = %q, want happy", gotScenario)
	}
	if !strings.Contains(gotBaggage, "test.run.id=run-http") {
		t.Errorf("SUT saw baggage %q, missing test.run.id=run-http", gotBaggage)
	}
}

// TestDriveOnceRunBudget pins feature 003 (US1): the engine derives a per-run
// context.WithTimeout from the scenario context and the target's resolved budget,
// attributes a timeout to the phase in flight (drive/resolve), and skips the
// timeout entirely for an unbounded budget.
func TestDriveOnceRunBudget(t *testing.T) {
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	tests := []struct {
		name         string
		command      []string
		budget       config.RunBudget
		setupCor     func(ctrl *gomock.Controller) core.Correlator
		wantErr      bool
		wantSubs     []string
		wantFailKind string
	}{
		{
			name:    "drive-phase budget timeout names target and phase",
			command: []string{"sleep", "1"},
			budget:  config.RunBudget{Timeout: 50 * time.Millisecond, KillGrace: 100 * time.Millisecond},
			setupCor: func(ctrl *gomock.Controller) core.Correlator {
				mc := mocks.NewMockCorrelator(ctrl)
				mc.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
				// Resolve must NOT be called — the drive phase times out first.
				return mc
			},
			wantErr:      true,
			wantSubs:     []string{"run timeout", "phase: drive", "sut", "50ms"},
			wantFailKind: core.FailureKindDriver,
		},
		{
			name:    "resolve-phase budget timeout attributes the resolve phase",
			command: []string{"sh", "-c", "echo hi"},
			budget:  config.RunBudget{Timeout: 80 * time.Millisecond, KillGrace: 100 * time.Millisecond},
			setupCor: func(ctrl *gomock.Controller) core.Correlator {
				mc := mocks.NewMockCorrelator(ctrl)
				mc.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
				mc.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
					func(ctx context.Context, _ core.TraceStore, _ core.ResolveRequest) (*trace.Trace, error) {
						select {
						case <-ctx.Done():
							return nil, ctx.Err()
						case <-time.After(2 * time.Second):
							return tr, nil
						}
					})
				return mc
			},
			wantErr:      true,
			wantSubs:     []string{"run timeout", "phase: resolve", "80ms"},
			wantFailKind: core.FailureKindResolve,
		},
		{
			name:    "unbounded budget does not apply a timeout",
			command: []string{"sh", "-c", "echo hi"},
			budget:  config.RunBudget{Unbounded: true, KillGrace: 100 * time.Millisecond},
			setupCor: func(ctrl *gomock.Controller) core.Correlator {
				mc := mocks.NewMockCorrelator(ctrl)
				mc.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
				mc.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, nil)
				return mc
			},
			wantErr: false,
		},
		{
			name:    "within a generous budget the run succeeds",
			command: []string{"sh", "-c", "echo hi"},
			budget:  config.RunBudget{Timeout: 5 * time.Second, KillGrace: 100 * time.Millisecond},
			setupCor: func(ctrl *gomock.Controller) core.Correlator {
				mc := mocks.NewMockCorrelator(ctrl)
				mc.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
				mc.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, nil)
				return mc
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"sut": {Adapter: "shell", Command: tt.command, MaxConcurrency: 1, Budget: tt.budget},
				},
			}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			cor := tt.setupCor(ctrl)
			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			ev, err := eng.driveOnce(context.Background(), "sut", nil, "")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (ev=%+v)", ev)
				}
				for _, sub := range tt.wantSubs {
					if !strings.Contains(err.Error(), sub) {
						t.Fatalf("error %q does not contain %q", err.Error(), sub)
					}
				}
				if tt.wantFailKind != "" && ev.FailureKind != tt.wantFailKind {
					t.Fatalf("FailureKind = %q, want %q", ev.FailureKind, tt.wantFailKind)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ev.Failed {
				t.Fatalf("unexpected failed evidence: %+v", ev)
			}
		})
	}
}

// countingDriver counts Run invocations and always errors. Paired with a correlator
// that injects an empty run id, its error is a structural (empty-RunID) failure that
// aborts a DriveN batch — letting the test assert how many iterations actually drove.
type countingDriver struct{ n atomic.Int64 }

func (d *countingDriver) Run(_ context.Context, _ core.RunSpec) (core.RunResult, error) {
	d.n.Add(1)
	return core.RunResult{}, errors.New("structural boom")
}

// TestDriveNParallelStructuralErrorCancelsSiblings pins feature 003 (US4/FR-008):
// a structural failure in a parallel @runs(N) batch cancels iterations that have not
// started driving, so strictly fewer than N iterations drive the SUT.
func TestDriveNParallelStructuralErrorCancelsSiblings(t *testing.T) {
	const n = 8
	drv := &countingDriver{}

	cfg := config.Config{
		OTLPEndpoint: "x",
		Targets: map[string]config.Target{
			// max_concurrency 1 serializes drives, so once the first structural error
			// cancels the batch the queued iterations must skip driving.
			"svc": {Adapter: "counterr", Command: []string{"x"}, MaxConcurrency: 1},
		},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("").AnyTimes() // empty runID → structural
	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("counterr", stubDriverFactory(drv)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, err := eng.DriveN(context.Background(), "svc", nil, n, true); err == nil {
		t.Fatal("expected the structural error to abort the batch")
	}
	if got := drv.n.Load(); got >= n {
		t.Fatalf("drove %d of %d iterations; a structural error must cancel not-yet-started iterations", got, n)
	}
}

// cancelOnFirstDriveDriver cancels the parent context on its FIRST Run and returns
// success. The sync.Once guard means only the first drive in a parallel batch
// cancels; paired with a correlator that injects a NON-empty run id, its success is
// not a structural error. A mid-batch cancellation with no structural error can then
// surface only via DriveN's post-Wait parent-context check.
type cancelOnFirstDriveDriver struct {
	once   sync.Once
	cancel context.CancelFunc
}

func (d *cancelOnFirstDriveDriver) Run(_ context.Context, _ core.RunSpec) (core.RunResult, error) {
	d.once.Do(d.cancel)
	return core.RunResult{Output: core.Output{Stdout: "ok"}}, nil
}

// TestDriveNParallelCancelledMidBatch pins CLAUDE.md invariant #4 (no silent
// fallbacks) for the parallel path: when the parent context is cancelled mid-batch
// (after the pre-check passes, while goroutines run) with NO structural error,
// un-started iterations leave zero-value Evidence. DriveN must NOT return
// (evs, nil) — it must surface the cancellation the same way the serial path does.
//
// Deterministic by MaxConcurrency:1 — exactly one goroutine acquires the semaphore
// and drives first; it cancels the parent (propagating to batchCtx) before any
// sibling can acquire the slot, so siblings either early-return at the batchCtx guard
// (zero-value sample) or bail at the semaphore select (failed sample). In every
// interleaving structErr stays nil, so only the post-Wait ctx.Err() check can catch it.
func TestDriveNParallelCancelledMidBatch(t *testing.T) {
	const n = 8
	drv := &cancelOnFirstDriveDriver{}

	cfg := config.Config{
		OTLPEndpoint: "x",
		Targets: map[string]config.Target{
			// max_concurrency 1 serializes drives, so the first drive cancels the
			// parent before any sibling can acquire the slot.
			"svc": {Adapter: "cancelfirst", Command: []string{"x"}, MaxConcurrency: 1},
		},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	cor := mocks.NewMockCorrelator(ctrl)
	// Non-empty run id → a drive failure is a typed sample, never structural. Resolve
	// returns a valid trace regardless of ctx state (the first drive resolves under the
	// now-cancelled ctx, and the mock must not care).
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1").AnyTimes()
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, nil).AnyTimes()

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("cancelfirst", stubDriverFactory(drv)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	drv.cancel = cancel

	_, err = eng.DriveN(ctx, "svc", nil, n, true)
	if err == nil {
		t.Fatal("mid-batch cancellation with no structural error must surface as an error, got nil (silent partial success)")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled in chain, got: %v", err)
	}
	if !strings.Contains(err.Error(), `DriveN "svc" cancelled`) {
		t.Fatalf("error %q does not contain %q", err.Error(), `DriveN "svc" cancelled`)
	}
}

// instantDriver succeeds immediately — drive time ≈ 0, isolating resolve time so
// batch wall-clock measures only how resolution waits compose.
type instantDriver struct{}

func (instantDriver) Run(context.Context, core.RunSpec) (core.RunResult, error) {
	return core.RunResult{Output: core.Output{Answer: "ok"}}, nil
}

// TestDriveNParallelResolveOverlapsOutsideSlot pins feature 004 US1/FR-001: the
// per-target concurrency slot bounds SUT execution ONLY. With limit 1 and 10
// parallel runs whose resolution lags ~300ms each, the ingestion waits must
// overlap: batch wall time stays under 4× lag (generous, CI-safe bound). Holding
// the slot through cor.Resolve serializes the waits (~10× lag) and fails this.
//
// No t.Parallel: the assertion is wall-clock-bound and Build mutates the global
// registry; background load would turn a real regression signal into flake noise.
func TestDriveNParallelResolveOverlapsOutsideSlot(t *testing.T) {
	const (
		n   = 10
		lag = 300 * time.Millisecond
	)
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"sut": {Adapter: "instant-overlap", Command: []string{"x"}, MaxConcurrency: 1},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-ov").AnyTimes()
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ core.TraceStore, _ core.ResolveRequest) (*trace.Trace, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(lag):
				return tr, nil
			}
		}).Times(n)

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("instant-overlap", stubDriverFactory(instantDriver{})))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	start := time.Now()
	evs, err := eng.DriveN(context.Background(), "sut", nil, n, true)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("DriveN: %v", err)
	}
	if len(evs) != n {
		t.Fatalf("got %d samples, want %d", len(evs), n)
	}
	for i, ev := range evs {
		if ev.Failed {
			t.Fatalf("sample %d unexpectedly failed: %+v", i, ev)
		}
	}
	if limit := 4 * lag; elapsed >= limit {
		t.Fatalf("parallel batch took %v, want < %v: resolution waits are serialized behind the SUT-execution slot (FR-001)", elapsed, limit)
	}
}

// recordingDriver records each Run's [start, end] interval (thread-safe) and holds
// the SUT slot briefly so overlapping drives are detectable.
type recordingDriver struct {
	mu        sync.Mutex
	hold      time.Duration
	intervals [][2]time.Time
}

func (d *recordingDriver) Run(context.Context, core.RunSpec) (core.RunResult, error) {
	start := time.Now()
	time.Sleep(d.hold)
	end := time.Now()
	d.mu.Lock()
	d.intervals = append(d.intervals, [2]time.Time{start, end})
	d.mu.Unlock()
	return core.RunResult{Output: core.Output{Answer: "ok"}}, nil
}

// TestDriveNParallelLimitOneKeepsDrivesSerialized guards the other half of
// FR-001: narrowing the slot's scope must NOT weaken it — with limit 1 the
// semaphore still gates SUT execution, so no two drives may overlap even while
// their resolutions do. This is a preservation guard: it must pass before AND
// after the slot-scope change.
func TestDriveNParallelLimitOneKeepsDrivesSerialized(t *testing.T) {
	const n = 6
	drv := &recordingDriver{hold: 30 * time.Millisecond}

	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"sut": {Adapter: "recording-serial", Command: []string{"x"}, MaxConcurrency: 1},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-ser").AnyTimes()
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, nil).Times(n)

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("recording-serial", stubDriverFactory(drv)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	evs, err := eng.DriveN(context.Background(), "sut", nil, n, true)
	if err != nil {
		t.Fatalf("DriveN: %v", err)
	}
	if len(evs) != n {
		t.Fatalf("got %d samples, want %d", len(evs), n)
	}

	drv.mu.Lock()
	intervals := append([][2]time.Time{}, drv.intervals...)
	drv.mu.Unlock()
	if len(intervals) != n {
		t.Fatalf("driver ran %d times, want %d", len(intervals), n)
	}
	sort.Slice(intervals, func(i, j int) bool { return intervals[i][0].Before(intervals[j][0]) })
	for i := 1; i < len(intervals); i++ {
		if intervals[i][0].Before(intervals[i-1][1]) {
			t.Fatalf("drives %d and %d overlap (%v starts before %v ends): limit=1 must serialize SUT execution",
				i-1, i, intervals[i][0], intervals[i-1][1])
		}
	}
}

// TestDriveNParallelResolveConcurrencyCappedAtEight pins feature 004's internal
// resolve bound (research R2): releasing the SUT slot before resolution must not
// allow unbounded concurrent resolutions — at most 8 run at once per engine
// (store protection), yet resolution still overlaps (>1 in flight), never
// re-serializing the batch. With 16 slots and 16 parallel runs the current
// slot-held-through-resolve code drives all 16 resolves concurrently (>8): red.
func TestDriveNParallelResolveConcurrencyCappedAtEight(t *testing.T) {
	const n = 16

	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"sut": {Adapter: "instant-bound", Command: []string{"x"}, MaxConcurrency: n},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-bound").AnyTimes()

	// In-flight high-water mark over concurrent Resolve calls. The 250ms hold keeps
	// every resolve in flight long enough that unbounded concurrency reliably
	// exceeds the cap (generous, CI-safe).
	var mu sync.Mutex
	inFlight, highWater := 0, 0
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ core.TraceStore, _ core.ResolveRequest) (*trace.Trace, error) {
			mu.Lock()
			inFlight++
			if inFlight > highWater {
				highWater = inFlight
			}
			mu.Unlock()
			defer func() { mu.Lock(); inFlight--; mu.Unlock() }()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(250 * time.Millisecond):
				return tr, nil
			}
		}).Times(n)

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("instant-bound", stubDriverFactory(instantDriver{})))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	evs, err := eng.DriveN(context.Background(), "sut", nil, n, true)
	if err != nil {
		t.Fatalf("DriveN: %v", err)
	}
	if len(evs) != n {
		t.Fatalf("got %d samples, want %d", len(evs), n)
	}

	mu.Lock()
	got := highWater
	mu.Unlock()
	if got > 8 {
		t.Fatalf("max concurrent resolves = %d, want <= 8 (engine resolve bound, store protection)", got)
	}
	if got < 2 {
		t.Fatalf("max concurrent resolves = %d, want >= 2: the bound must not re-serialize resolution", got)
	}
}

// TestDriveResolveSlotWaitCancelledReturnsWrappedError pins the error contract of
// withResolveSlot's ctx.Done() branch: waiting for a resolve slot under a cancelled
// context must return a wrapped error naming the failing operation, not a bare
// ctx.Err() (repo convention: errors wrapped with %w naming the concrete thing).
// The semaphore is saturated first — all maxConcurrentResolves slots held by
// blocking resolves — so the select's send case can never fire and the ctx.Done()
// branch is hit deterministically.
func TestDriveResolveSlotWaitCancelledReturnsWrappedError(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}

	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)

	// Each in-flight resolve signals started, then blocks until release closes —
	// holding its resolve slot so the semaphore stays full for the 9th call.
	started := make(chan struct{}, maxConcurrentResolves)
	release := make(chan struct{})
	cor.EXPECT().ResolveComplete(gomock.Any(), gomock.Any(), "pinned-full").DoAndReturn(
		func(ctx context.Context, _ core.TraceStore, _ string) (*trace.Trace, error) {
			started <- struct{}{}
			<-release
			return tr, nil
		}).Times(maxConcurrentResolves)

	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	eng.PinRun("pinned-full") // Drive resolves the pinned run: no Inject, no SUT

	var wg sync.WaitGroup
	for i := 0; i < maxConcurrentResolves; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := eng.Drive(context.Background(), "unused", nil); err != nil {
				t.Errorf("saturating Drive: %v", err)
			}
		}()
	}
	// Wait until all slots are provably held (each resolve signalled started).
	for i := 0; i < maxConcurrentResolves; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for resolves to saturate the semaphore")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled: with the semaphore full, only ctx.Done() can fire
	_, err = eng.Drive(ctx, "unused", nil)

	close(release) // unblock and drain the saturating resolves before asserting
	wg.Wait()

	if err == nil {
		t.Fatal("expected error from Drive with cancelled context and full semaphore, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false; err = %v", err)
	}
	if want := "wait for trace-resolution slot"; !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err.Error(), want)
	}
}

// --- Feature 005 (US1): structured slog narration ---

// debugBufLogger returns a *slog.Logger writing text records at Debug level into
// buf, so a narration test can assert on the emitted attribute tokens.
func debugBufLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// findLogLine returns the first line in out whose slog msg token equals msg, or
// "" if no record carries that message.
func findLogLine(out, msg string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "msg="+msg) {
			return line
		}
	}
	return ""
}

// TestDriveOnceNarratesDriveStartAtInfo pins the engine half of US1: a live
// drive emits an Info `drive.start` record carrying target, adapter and the
// injected run_id — emitted only after Inject so run_id is known.
func TestDriveOnceNarratesDriveStartAtInfo(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1, Completeness: noSettle},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}

	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "run-1"}}, nil).AnyTimes()
	stubStoredTrace(st, tr)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	var buf bytes.Buffer
	eng, err := Build(mustResolve(t, cfg), st, cor, WithLogger(debugBufLogger(&buf)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := eng.Drive(context.Background(), "echo", nil); err != nil {
		t.Fatalf("Drive: %v", err)
	}

	line := findLogLine(buf.String(), "drive.start")
	if line == "" {
		t.Fatalf("no drive.start record emitted; full narration:\n%s", buf.String())
	}
	for _, want := range []string{"target=echo", "adapter=shell", "run_id=run-1"} {
		if !strings.Contains(line, want) {
			t.Fatalf("drive.start record %q missing %q", line, want)
		}
	}
}

// TestDriveStartNarratesCommand pins FR-002 / US1 acceptance scenario 2: the
// run lifecycle must narrate the target AND the command driven. The drive.start
// Info record therefore carries a `command` attribute holding the full argv
// (target base command with any drive args appended), so an operator reading
// the narration sees exactly what was executed — not just which target ran.
func TestDriveStartNarratesCommand(t *testing.T) {
	tests := []struct {
		name    string
		command []string
		args    []string
		wantSub string // the rendered argv the drive.start record must carry
	}{
		{
			name:    "narrates the base command argv",
			command: []string{"sh", "-c", "echo hi"},
			args:    nil,
			wantSub: "command=\"[sh -c echo hi]\"",
		},
		{
			name:    "narrates argv including appended drive args",
			command: []string{"echo"},
			args:    []string{"hello"},
			wantSub: "command=\"[echo hello]\"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{
				OTLPEndpoint: "http://localhost:4318",
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"echo": {Adapter: "shell", Command: tt.command, MaxConcurrency: 1, Completeness: noSettle},
				},
			}
			tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}

			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "run-1"}}, nil).AnyTimes()
			stubStoredTrace(st, tr)
			cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

			var buf bytes.Buffer
			eng, err := Build(mustResolve(t, cfg), st, cor, WithLogger(debugBufLogger(&buf)))
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if _, err := eng.Drive(context.Background(), "echo", tt.args); err != nil {
				t.Fatalf("Drive: %v", err)
			}

			line := findLogLine(buf.String(), "drive.start")
			if line == "" {
				t.Fatalf("no drive.start record emitted; full narration:\n%s", buf.String())
			}
			if !strings.Contains(line, "command=") {
				t.Fatalf("drive.start record %q missing a command attribute", line)
			}
			if !strings.Contains(line, tt.wantSub) {
				t.Fatalf("drive.start record %q missing %q", line, tt.wantSub)
			}
		})
	}
}

// TestDriveSilentByDefaultEmitsZeroBytes pins SC-005 for the engine: with the
// default (discard) logger a full happy-path drive must write nothing to the
// process's real stdout/stderr.
func TestDriveSilentByDefaultEmitsZeroBytes(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"echo": {Adapter: "shell", Command: []string{"sh", "-c", "echo hi"}, MaxConcurrency: 1, Completeness: noSettle},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}

	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	st.EXPECT().Query(gomock.Any(), gomock.Any()).Return([]core.TraceRef{{TraceID: "run-1"}}, nil).AnyTimes()
	stubStoredTrace(st, tr)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor) // no WithLogger: silent discard default
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	out := testio.CaptureStdio(t, func() {
		if _, err := eng.Drive(context.Background(), "echo", nil); err != nil {
			t.Errorf("Drive: %v", err)
		}
	})
	if out != "" {
		t.Fatalf("silent default must emit zero bytes, got:\n%q", out)
	}
}

// --- Feature 005 (US3, D4): OTLP endpoint injection must not sabotage ambient telemetry ---

// --- Feature 008 (T007/T008): per-run completeness contract derivation ---

// TestDriveDrivesBeforeResolve is a regression pin (T007a, guards FR-001): a live
// drive must invoke the Driver BEFORE the Correlator resolves the trace — the settle
// window is anchored at drive-return, so a future refactor that reordered resolve
// ahead of drive would silently break the completeness barrier. gomock.InOrder locks
// the sequence. Expected green immediately; kept as a guard.
func TestDriveDrivesBeforeResolve(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets: map[string]config.Target{
			"sut": {Adapter: "orderpin", Command: []string{"x"}, MaxConcurrency: 1},
		},
	}
	tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	drv := mocks.NewMockDriver(ctrl)
	cor := mocks.NewMockCorrelator(ctrl)

	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
	// The pin: Driver.Run strictly precedes Correlator.Resolve.
	gomock.InOrder(
		drv.EXPECT().Run(gomock.Any(), gomock.Any()).Return(core.RunResult{Output: core.Output{Answer: "ok"}}, nil),
		cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, nil),
	)

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("orderpin", stubDriverFactory(drv)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := eng.Drive(context.Background(), "sut", nil); err != nil {
		t.Fatalf("Drive: %v", err)
	}
}

// TestDriveDerivesCompletenessContract pins T007b/T008: the engine derives a per-run
// CompletenessContract from the target's adapter kind + completeness config and passes
// it inside the ResolveRequest to cor.Resolve. Kind is adapter-derived (shell→spawned,
// http→request — mcp/grpc are a forward-mapping, not tested here); Mode and Settle pass
// through the loaded config (kind-defaulted at config load). The DoAndReturn capture
// asserts on the actual ResolveRequest the engine built.
func TestDriveDerivesCompletenessContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	tests := []struct {
		name         string
		yaml         string
		target       string
		args         []string
		wantContract core.CompletenessContract
	}{
		{
			name: "shell adapter, no completeness block → spawned/settle/2s default",
			yaml: `targets:
  bot:
    adapter: shell
    command: ["sh", "-c", "echo hi"]`,
			target:       "bot",
			wantContract: core.CompletenessContract{Kind: "spawned", Mode: "settle", Settle: 2 * time.Second},
		},
		{
			name: "http adapter, no completeness block → request/settle/5s default",
			yaml: fmt.Sprintf(`targets:
  api:
    adapter: http
    http:
      url: %q
      method: POST`, srv.URL),
			target:       "api",
			args:         []string{"--scenario", "happy"},
			wantContract: core.CompletenessContract{Kind: "request", Mode: "settle", Settle: 5 * time.Second},
		},
		{
			name: "shell adapter, explicit settle passes through",
			yaml: `targets:
  bot:
    adapter: shell
    command: ["sh", "-c", "echo hi"]
    completeness:
      settle: 10s`,
			target:       "bot",
			wantContract: core.CompletenessContract{Kind: "spawned", Mode: "settle", Settle: 10 * time.Second},
		},
		{
			name: "shell adapter, strict mode passes through",
			yaml: `targets:
  bot:
    adapter: shell
    command: ["sh", "-c", "echo hi"]
    completeness:
      mode: strict`,
			target:       "bot",
			wantContract: core.CompletenessContract{Kind: "spawned", Mode: "strict", Settle: 2 * time.Second},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := config.Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("config.Load: %v", err)
			}
			tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
			ctrl := gomock.NewController(t)
			st := mocks.NewMockTraceStore(ctrl)
			cor := mocks.NewMockCorrelator(ctrl)
			cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
			var gotReq core.ResolveRequest
			cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, _ core.TraceStore, req core.ResolveRequest) (*trace.Trace, error) {
					gotReq = req
					return tr, nil
				})

			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if _, err := eng.Drive(context.Background(), tt.target, tt.args); err != nil {
				t.Fatalf("Drive: %v", err)
			}
			if gotReq.RunID != "run-1" {
				t.Fatalf("ResolveRequest.RunID = %q, want %q", gotReq.RunID, "run-1")
			}
			if gotReq.Contract != tt.wantContract {
				t.Fatalf("ResolveRequest.Contract = %+v, want %+v", gotReq.Contract, tt.wantContract)
			}
		})
	}
}

// TestDriveOnceInjectsOTLPEndpointConditionally pins FR-006/SC-004: driveOnce may
// inject OTEL_EXPORTER_OTLP_ENDPOINT into the run spec ONLY when the configured
// value is non-empty. With no endpoint configured the key must be ABSENT from
// spec.Env so the shell driver never appends an empty override after os.Environ()
// — the SUT keeps its ambient endpoint. With one configured, the value is injected
// and (appended last) wins over ambient. A registered gomock Driver captures the
// spec the engine passes so we assert on spec.Env directly.
func TestDriveOnceInjectsOTLPEndpointConditionally(t *testing.T) {
	const otlpKey = "OTEL_EXPORTER_OTLP_ENDPOINT"
	tests := []struct {
		name         string
		otlpEndpoint string
		wantPresent  bool
		wantValue    string
	}{
		{
			name:         "empty config endpoint leaves ambient OTLP endpoint untouched",
			otlpEndpoint: "",
			wantPresent:  false,
		},
		{
			name:         "configured endpoint is injected and wins over ambient",
			otlpEndpoint: "http://collector:4318",
			wantPresent:  true,
			wantValue:    "http://collector:4318",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			drv := mocks.NewMockDriver(ctrl)
			var gotEnv map[string]string
			drv.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, spec core.RunSpec) (core.RunResult, error) {
					gotEnv = spec.Env
					return core.RunResult{Output: core.Output{Answer: "ok"}}, nil
				})

			cfg := config.Config{
				OTLPEndpoint: tt.otlpEndpoint,
				Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
				Targets: map[string]config.Target{
					"sut": {Adapter: "otlp-capture", Command: []string{"x"}, MaxConcurrency: 1},
				},
			}
			tr := &trace.Trace{Spans: []*trace.Span{{Name: "root"}}, Roots: []*trace.Span{{Name: "root"}}}
			st := mocks.NewMockTraceStore(ctrl)
			cor := mocks.NewMockCorrelator(ctrl)
			// A no-op Inject leaves spec.Env exactly as the engine built it, isolating
			// the conditional-injection logic under test.
			cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("run-1")
			cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, nil)

			eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraDriver("otlp-capture", stubDriverFactory(drv)))
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if _, err := eng.driveOnce(context.Background(), "sut", nil, ""); err != nil {
				t.Fatalf("driveOnce: %v", err)
			}

			val, present := gotEnv[otlpKey]
			if present != tt.wantPresent {
				t.Fatalf("spec.Env[%q] present=%v, want %v (env=%v)", otlpKey, present, tt.wantPresent, gotEnv)
			}
			if tt.wantPresent && val != tt.wantValue {
				t.Fatalf("spec.Env[%q]=%q, want %q", otlpKey, val, tt.wantValue)
			}
		})
	}
}

// TestEngineComparatorsListsRegisteredNames pins the accessor FR-007 needs: an
// unknown-name error can only name the alternatives if something can enumerate them.
// Mirrors Reporters(), including its sort — an unsorted list would make the error text
// reorder between runs for no reason.
//
// Both a built-in and a WithExtraComparator registration must appear: listing only the
// built-ins would hide exactly the comparator the author is most likely to have
// mistyped.
func TestEngineComparatorsListsRegisteredNames(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraComparator("xcmp", stubComparatorFactory(extraStubComparator{})))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	got := eng.Comparators()
	if !sort.StringsAreSorted(got) {
		t.Errorf("Comparators() = %v, want sorted order", got)
	}
	for _, want := range []string{"xcmp", "result", "sequence"} {
		if !slices.Contains(got, want) {
			t.Errorf("Comparators() = %v, missing %q", got, want)
		}
	}
}

// --- 012: comparator-contributed Gherkin phrases ---

// phraseStubComparator contributes Gherkin phrases; phraseless does not. Both are
// registered so the accessor is proven to SELECT contributors rather than assume
// every comparator is one.
type phraseStubComparator struct {
	name    string
	phrases []core.ContributedPhrase
}

func (p phraseStubComparator) Name() string { return p.name }
func (p phraseStubComparator) Compare(context.Context, core.Evidence, core.Expectation) (core.Verdict, error) {
	return core.Verdict{Pass: true}, nil
}
func (p phraseStubComparator) ContributedPhrases() []core.ContributedPhrase { return p.phrases }

// --- 014: doubles for the composition-time phrase freeze ---
//
// Both are POINTER types, unlike phraseStubComparator above. They hold mutable state —
// a call count, a flipped flag — and a value receiver would mutate a copy the test can
// never observe, so every assertion about "how often" or "what changed" would read
// zero and pass vacuously. The receivers are pointers for the same reason.

// countingPhraseContributor records how many times the phrase seam is consulted. It is
// the instrument for FR-001: the contract says a comparator's phrase declaration runs
// ONCE per engine build, and a count is the only direct evidence of that — a test that
// merely compares two returned slices cannot tell "asked once" from "asked twice and
// got the same answer".
//
// Hand-rolled rather than gomock, which CLAUDE.md otherwise reserves for call-count
// verification: the object under test must satisfy core.Comparator AND be discovered as
// a core.PhraseContributor by type assertion, and MockComparator and
// MockPhraseContributor are separate generated types whose embedded ctrl/recorder
// members collide when combined. Satisfying both from one value needs explicit
// forwarding anyway, at which point the double IS the forwarding. gomock is still used
// for the generated core seams elsewhere in this file.
type countingPhraseContributor struct {
	name    string
	phrases []core.ContributedPhrase
	calls   int
}

func (c *countingPhraseContributor) Name() string { return c.name }
func (c *countingPhraseContributor) Compare(context.Context, core.Evidence, core.Expectation) (core.Verdict, error) {
	return core.Verdict{Pass: true}, nil
}

func (c *countingPhraseContributor) ContributedPhrases() []core.ContributedPhrase {
	c.calls++
	return c.phrases
}

// driftingPhraseContributor answers with one phrase on its first call and a DIFFERENT
// one on every call after it — the comparator that is not a pure function of itself
// (a counter, a clock, a flag flipped between calls). It is the instrument for FR-003:
// a set captured once is stable no matter how often it is read, while a set resolved
// per call changes underneath its readers.
//
// The drift is visible in the PATTERN, not only in the count, so a test can assert
// which vocabulary a surface actually observed rather than just how many times it
// asked.
type driftingPhraseContributor struct {
	name  string
	first core.ContributedPhrase
	later core.ContributedPhrase
	calls int
}

func (c *driftingPhraseContributor) Name() string { return c.name }
func (c *driftingPhraseContributor) Compare(context.Context, core.Evidence, core.Expectation) (core.Verdict, error) {
	return core.Verdict{Pass: true}, nil
}

func (c *driftingPhraseContributor) ContributedPhrases() []core.ContributedPhrase {
	c.calls++
	if c.calls == 1 {
		return []core.ContributedPhrase{c.first}
	}
	return []core.ContributedPhrase{c.later}
}

// Compile-time witnesses: both doubles must satisfy the seam by TYPE ASSERTION at the
// composition root. A signature drift would otherwise make them silently stop
// contributing, and every test below would fail claiming the freeze is broken when the
// real defect is in this file.
var (
	_ core.Comparator        = (*countingPhraseContributor)(nil)
	_ core.PhraseContributor = (*countingPhraseContributor)(nil)
	_ core.Comparator        = (*driftingPhraseContributor)(nil)
	_ core.PhraseContributor = (*driftingPhraseContributor)(nil)
)

// TestEngineContributedPhrasesResolvesInSortedComparatorOrder pins the accessor 012
// needs, and the ORDER it must return.
//
// The order is a correctness requirement, not tidiness. The runner returns the FIRST
// matching step definition, so registration order decides which pattern wins a
// collision; map iteration order would make that vary between runs of an unchanged
// suite. Registry.Comparators() already sorts — 011 added that for a deterministic
// error message, and here it becomes load-bearing.
//
// Mutation rehearsals (2026-09-11), naming what was mutated:
//
//	A. Reversed the enumeration order inside ContributedPhrases (standing in for
//	   losing the sorted accessor and iterating the registry map). RED: all three
//	   bindings reported at the wrong index. Note the comparators are registered
//	   zeta-first, so a correct implementation must REORDER — a test registering
//	   them already-sorted would pass against an unsorted implementation.
//	B. Disabled the PhraseContributor type-assertion guard (`if false && !ok`).
//	   RED with a nil-pointer panic, proving the guard is what keeps a
//	   non-contributing comparator from being treated as one.
//
// Both reverted; test re-observed green.
func TestEngineContributedPhrasesResolvesInSortedComparatorOrder(t *testing.T) {
	zeta := core.ContributedPhrase{
		Pattern: `^the zeta holds$`, Group: "Zeta",
		Summary: "zeta", Example: "Then the zeta holds",
	}
	alphaOne := core.ContributedPhrase{
		Pattern: `^the alpha is (\d+)$`, Group: "Alpha",
		Summary: "alpha one", Example: "Then the alpha is 1",
	}
	alphaTwo := core.ContributedPhrase{
		Pattern: `^the alpha is at least (\d+)$`, Group: "Alpha",
		Summary: "alpha two", Example: "Then the alpha is at least 1",
	}

	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	// Registered zeta-first so a correct implementation must REORDER, not merely
	// preserve insertion order.
	eng, err := Build(mustResolve(t, cfg), st, cor,
		WithExtraComparator("zeta-cmp", stubComparatorFactory(phraseStubComparator{name: "zeta-cmp", phrases: []core.ContributedPhrase{zeta}})),
		WithExtraComparator("alpha-cmp", stubComparatorFactory(phraseStubComparator{name: "alpha-cmp", phrases: []core.ContributedPhrase{alphaOne, alphaTwo}})),
		WithExtraComparator("no-phrases", stubComparatorFactory(extraStubComparator{})),
	)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	got := eng.ContributedPhrases()

	want := []PhraseBinding{
		{Comparator: "alpha-cmp", Phrase: alphaOne},
		{Comparator: "alpha-cmp", Phrase: alphaTwo},
		{Comparator: "zeta-cmp", Phrase: zeta},
	}
	if len(got) != len(want) {
		t.Fatalf("ContributedPhrases() returned %d bindings, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("binding[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// A comparator that does not implement the seam must contribute nothing — the
	// seam is opt-in, and the built-in comparators must not acquire phrases.
	for _, b := range got {
		if b.Comparator == "no-phrases" || b.Comparator == "result" || b.Comparator == "sequence" {
			t.Errorf("comparator %q contributed a phrase without implementing the seam", b.Comparator)
		}
	}

	// Within one comparator, declaration order is preserved: the comparator chose it,
	// and reordering would make collision resolution depend on Mentat's whim.
	if got[0].Phrase != alphaOne || got[1].Phrase != alphaTwo {
		t.Errorf("phrases of one comparator were reordered: got %+v, %+v", got[0].Phrase, got[1].Phrase)
	}
}

// TestEngineContributedPhrasesIsEmptyWithoutContributors pins SC-009's precondition:
// the overwhelmingly common engine has no contributed phrases and must say so, so
// every downstream path can stay byte-identical to the pre-feature behaviour.
func TestEngineContributedPhrasesIsEmptyWithoutContributors(t *testing.T) {
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	got := eng.ContributedPhrases()
	if len(got) != 0 {
		t.Fatalf("ContributedPhrases() = %+v on an engine with no contributors, want empty", got)
	}
}

// --- 014: the phrase set is captured at composition, not re-asked per call ---

// phrasesOf reads one engine's contributed phrases.
//
// It exists so the tests below are BYTE-IDENTICAL either side of this feature's
// signature change (research R3 drops the error from ContributedPhrases, which cannot
// fail once the answer is a field read). Without it, every test here would have to be
// edited between its red and its green, and an edited test is no longer evidence that
// the implementation is what changed.
func phrasesOf(t *testing.T, eng *Engine) []PhraseBinding {
	t.Helper()
	return eng.ContributedPhrases()
}

// buildPhraseEngine builds one engine whose only extra comparator is cmp.
func buildPhraseEngine(t *testing.T, name string, cmp core.Comparator) *Engine {
	t.Helper()
	cfg := config.Config{
		OTLPEndpoint: "http://localhost:4318",
		Poll:         config.PollSpec{Interval: "1ms", StableFor: 1, Timeout: "1s"},
		Targets:      map[string]config.Target{},
	}
	ctrl := gomock.NewController(t)
	st := mocks.NewMockTraceStore(ctrl)
	cor := correlate.New(func() string { return "run-1" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})

	eng, err := Build(mustResolve(t, cfg), st, cor, WithExtraComparator(name, stubComparatorFactory(cmp)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return eng
}

// phraseNamed is a well-formed contributed phrase carrying the given pattern. Only the
// pattern varies across these tests; the documentation fields exist because V5 rejects
// a phrase without them, not because anything here reads them.
func phraseNamed(pattern string) core.ContributedPhrase {
	return core.ContributedPhrase{
		Pattern: pattern,
		Group:   "Freeze",
		Summary: "A phrase contributed by a 014 test double.",
		Example: "Then " + pattern,
	}
}

// TestContributedPhrasesConsultsEachContributorOncePerEngine is SC-002/FR-001.
//
// The contract published in three places — mentat.go:66, core.go:168 and 012's
// phrase-seam contract — says the seam is consulted ONCE PER ENGINE BUILD. A count is
// the only direct evidence for that: comparing two returned slices cannot distinguish
// "asked once" from "asked twice and told the same thing", which is exactly the
// distinction a stateful contributor turns into a defect.
//
// The zero-read row is the half that pins "during construction" rather than merely
// "once": an engine nobody has questioned must already hold its answer, because that is
// what makes every later surface read the same one.
//
// Mutation rehearsal (2026-09-11), covering the whole freeze rather than this test alone.
// ContributedPhrases was reverted to re-walk the registry on every call
// (`out, _ := capturePhrases(e.reg); return slices.Clone(out)` — the clone retained so the
// mutation isolates the FREEZE and not the copy). Four guards went RED together:
// this test, TestContributedPhrasesAreStableAcrossCalls,
// TestAComparatorCannotMutateTheEnginesAnswer, and
// TestOneEngineYieldsOneVocabularyToEverySurface (internal/steps). Restored; re-observed
// green under -race.
//
// The first attempt at that mutation is the part worth recording: dropping
// slices.Clone outright left "slices" imported and unused, so the package failed to
// COMPILE and every one of the four reported FAIL without a single assertion running.
// A build failure and a real red are indistinguishable in `go test` output at the
// package line. This is 012's "the mutation didn't fire" lesson arriving by a different
// door — asserting the edit landed on disk is not sufficient, the mutated tree must also
// build, or the rehearsal proves nothing.
func TestContributedPhrasesConsultsEachContributorOncePerEngine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		reads int
	}{
		{name: "never read: the snapshot is taken at construction", reads: 0},
		{name: "read once", reads: 1},
		{name: "read repeatedly, as three surfaces would", reads: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := &countingPhraseContributor{
				name:    "counting-cmp",
				phrases: []core.ContributedPhrase{phraseNamed(`^the counted reading is (\w+)$`)},
			}
			eng := buildPhraseEngine(t, "counting-cmp", c)

			for i := 0; i < tt.reads; i++ {
				phrasesOf(t, eng)
			}

			if c.calls != 1 {
				t.Errorf("the phrase seam was consulted %d times for ONE engine read %d times, want exactly 1: a comparator that is not a pure function of itself answers a different vocabulary to each surface that asks",
					c.calls, tt.reads)
			}
		})
	}
}

// TestContributedPhrasesAreStableAcrossCalls is FR-003: every request is answered from
// the snapshot, so a contributor that changes its mind between calls cannot change the
// engine's answer.
//
// This is the count test's complement, and neither subsumes the other. A count of one
// with a broken read path would still hand out the wrong set; a stable set resolved
// twice would still run comparator code at every surface.
func TestContributedPhrasesAreStableAcrossCalls(t *testing.T) {
	t.Parallel()

	first := phraseNamed(`^the first reading is (\w+)$`)
	later := phraseNamed(`^the later reading is (\w+)$`)
	c := &driftingPhraseContributor{name: "drifting-cmp", first: first, later: later}
	eng := buildPhraseEngine(t, "drifting-cmp", c)

	want := []PhraseBinding{{Comparator: "drifting-cmp", Phrase: first}}

	// Three reads stand in for the three surfaces — validation, the step reference and
	// suite registration — each of which resolves phrases independently today.
	for call := 1; call <= 3; call++ {
		got := phrasesOf(t, eng)
		if len(got) != len(want) {
			t.Fatalf("call %d returned %d bindings, want %d: %+v", call, len(got), len(want), got)
		}
		if got[0] != want[0] {
			t.Fatalf("call %d observed the pattern %q, want %q: the vocabulary a surface sees must not depend on how many surfaces asked before it",
				call, got[0].Phrase.Pattern, want[0].Phrase.Pattern)
		}
	}
}

// retainingPhraseContributor keeps the very slice it handed to the engine and mutates
// it in place afterwards — the comparator that builds its phrase list from state it
// also writes to. It is the FR-002 instrument.
//
// mutateInPlace overwrites an element rather than appending, deliberately: an append
// may reallocate, so a snapshot that merely kept the slice HEADER could survive one by
// accident and the test would pass for the wrong reason.
type retainingPhraseContributor struct {
	name string
	own  []core.ContributedPhrase
}

func (c *retainingPhraseContributor) Name() string { return c.name }
func (c *retainingPhraseContributor) Compare(context.Context, core.Evidence, core.Expectation) (core.Verdict, error) {
	return core.Verdict{Pass: true}, nil
}
func (c *retainingPhraseContributor) ContributedPhrases() []core.ContributedPhrase { return c.own }
func (c *retainingPhraseContributor) mutateInPlace(p core.ContributedPhrase)       { c.own[0] = p }

var (
	_ core.Comparator        = (*retainingPhraseContributor)(nil)
	_ core.PhraseContributor = (*retainingPhraseContributor)(nil)
)

// TestAComparatorCannotMutateTheEnginesAnswer is FR-002, and it is the promise
// core.go:168 already makes: "The returned slice is treated as immutable; a comparator
// that mutates it afterwards has no effect on the built engine."
//
// It is red TODAY for a reason worth stating, because it decides where the fix belongs
// (research R8): the engine never retains the comparator's slice — it builds
// []PhraseBinding element-wise, which IS a copy — so the mutation is observed only
// because the engine RE-ASKS the comparator. The freeze is the whole fix; a second copy
// at capture time would be a no-op.
func TestAComparatorCannotMutateTheEnginesAnswer(t *testing.T) {
	t.Parallel()

	declared := phraseNamed(`^the declared reading is (\w+)$`)
	swapped := phraseNamed(`^the swapped reading is (\w+)$`)

	c := &retainingPhraseContributor{name: "retaining-cmp", own: []core.ContributedPhrase{declared}}
	eng := buildPhraseEngine(t, "retaining-cmp", c)

	// Read once so the engine has certainly been asked, then mutate behind its back.
	if got := phrasesOf(t, eng); len(got) != 1 || got[0].Phrase != declared {
		t.Fatalf("before mutation the engine answered %+v, want the declared phrase %q", got, declared.Pattern)
	}
	c.mutateInPlace(swapped)

	got := phrasesOf(t, eng)
	if len(got) != 1 {
		t.Fatalf("after mutation the engine answered %d bindings, want 1: %+v", len(got), got)
	}
	if got[0].Phrase != declared {
		t.Errorf("a comparator changed the engine's answer to %q after construction; the seam documentation promises the returned slice is treated as immutable and that a later mutation has no effect on the built engine",
			got[0].Phrase.Pattern)
	}
}

// TestACallerCannotMutateTheEnginesSnapshot is FR-004, and it is the OTHER direction
// from TestAComparatorCannotMutateTheEnginesAnswer above.
//
// The freeze stops the engine re-asking the comparator, but the snapshot is still the
// engine's own state: handing out the slice itself leaves a caller holding a live
// reference to it. One `got[0] = …` by any of the three surfaces, or by a consumer
// reading the engine's vocabulary, would then rewrite what every later caller sees —
// the same drift this feature exists to remove, arriving through the other door.
//
// The mutation overwrites an element rather than appending: append may reallocate and
// would then leave the snapshot intact by accident, which is a pass for the wrong
// reason.
//
// Mutation rehearsal (2026-09-11), under an assertion that the source edit applied —
// "the mutation didn't fire" and "the guard is real" are indistinguishable from test
// output alone: `return slices.Clone(e.phrases)` -> `return e.phrases` in
// Engine.ContributedPhrases. RED, with the engine answering the caller's own write
// ("^the hijacked reading is (\w+)$" from comparator "hijacked-cmp" — a value that
// exists nowhere but the assignment above). Restored; re-observed green under -race.
func TestACallerCannotMutateTheEnginesSnapshot(t *testing.T) {
	t.Parallel()

	declared := phraseNamed(`^the declared reading is (\w+)$`)
	hijacked := phraseNamed(`^the hijacked reading is (\w+)$`)

	eng := buildPhraseEngine(t, "caller-cmp",
		phraseStubComparator{name: "caller-cmp", phrases: []core.ContributedPhrase{declared}})

	first := phrasesOf(t, eng)
	if len(first) != 1 || first[0].Phrase != declared {
		t.Fatalf("the engine answered %+v, want the declared phrase %q", first, declared.Pattern)
	}

	// A caller keeps what it was given and writes to it.
	first[0] = PhraseBinding{Comparator: "hijacked-cmp", Phrase: hijacked}

	second := phrasesOf(t, eng)
	if len(second) != 1 {
		t.Fatalf("the engine answered %d bindings after a caller's mutation, want 1: %+v", len(second), second)
	}
	if second[0].Phrase != declared || second[0].Comparator != "caller-cmp" {
		t.Errorf("a caller's write reached the engine's snapshot: the next call answered %q from comparator %q, want %q from %q. Each answer must be a copy, or every caller shares one backing array with the engine and with each other",
			second[0].Phrase.Pattern, second[0].Comparator, declared.Pattern, "caller-cmp")
	}
}

// TestPhraseSnapshotStructsHoldOnlyValueTypes enforces the premise both phrase copies
// rest on, instead of documenting it and hoping.
//
// The engine's phrase snapshot is copied twice and both are SHALLOW: element-wise when
// Build captures it (build.go, capturePhrases) and by slices.Clone on every read
// (ContributedPhrases). A shallow copy is a complete copy only while every field in the
// graph is a value. Add one slice, map, pointer or interface field to either struct and
// both copies quietly become aliases — a comparator or a caller could then reach the
// engine's answer again, and not one existing test would go red, because every test
// asserts about STRING fields that were copied correctly.
//
// That is the specific failure this guard exists for: a regression whose only symptom
// is the absence of a symptom. It walks the whole graph rather than the top level, so
// PhraseBinding.Phrase is inspected too.
//
// # Mutation rehearsal (2026-09-11), and what it corrected
//
// Each edit was asserted present on disk before the run, because "the mutation didn't
// fire" and "the guard is real" look identical from a passing test. The first attempt
// falsified its own prediction, which is why the result is recorded in this much detail.
//
//	added `Aliases []string` to core.ContributedPhrase
//	  -> NOT the predicted red. The package failed to COMPILE: several tests here
//	     compare these structs with `!=`, and a slice field makes them incomparable.
//	     "invalid operation: got[0].Phrase != declared (struct containing []string
//	     cannot be compared)". The guard never ran.
//
//	added `Origin *string` to core.ContributedPhrase
//	  -> RED, and this is the case that matters. A pointer keeps the structs
//	     comparable, so everything still builds and every behavioural test still
//	     PASSES. Both rows fired — "core.ContributedPhrase.Origin is a ptr" and
//	     "engine.PhraseBinding.Phrase.Origin is a ptr", the second proving the walk
//	     recurses through the embedded phrase.
//
//	added `Origin *string` to engine.PhraseBinding
//	  -> RED on the PhraseBinding row only.
//
// Swept across internal/engine, internal/steps, the root package, internal/core and
// internal/comparator with the pointer field in place, exactly two tests failed: this
// one, and TestPublicSurfaceGolden. The golden fires only because ContributedPhrase is
// a PUBLISHED type and it tracks published fields — it reports "the surface changed",
// not "the copies stopped being copies", and it is structurally blind to
// engine.PhraseBinding, which is unpublished. So for the binding this guard is the only
// detector, and for the phrase it is the only one that says what actually broke.
//
// The practical division, measured rather than assumed: slice, map and func fields are
// caught by the compiler through the `!=` sites above — an accident of how these tests
// are written, not a guarantee — while pointer and interface fields are caught by
// nothing else at all. All mutations reverted; re-observed green.
func TestPhraseSnapshotStructsHoldOnlyValueTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		typ  reflect.Type
	}{
		{name: "core.ContributedPhrase", typ: reflect.TypeOf(core.ContributedPhrase{})},
		{name: "engine.PhraseBinding", typ: reflect.TypeOf(PhraseBinding{})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertValueOnly(t, tt.name, tt.typ)
		})
	}
}

// assertValueOnly fails for any field whose type can hold a reference to memory the
// struct does not own, recursing through nested structs and arrays.
//
// Strings are values here and deliberately so: a string header points at immutable
// bytes, so copying it cannot give two owners a way to change one another's data —
// which is the only property the phrase snapshot needs.
func assertValueOnly(t *testing.T, path string, typ reflect.Type) {
	t.Helper()
	switch typ.Kind() {
	case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface,
		reflect.Chan, reflect.Func, reflect.UnsafePointer:
		t.Errorf("%s is a %s: the phrase snapshot is copied shallowly at capture and on every read, so a reference-typed field makes both copies aliases and re-opens the mutation routes this feature closed — no other test would notice",
			path, typ.Kind())
	case reflect.Struct:
		for i := range typ.NumField() {
			f := typ.Field(i)
			assertValueOnly(t, path+"."+f.Name, f.Type)
		}
	case reflect.Array:
		assertValueOnly(t, path+"[i]", typ.Elem())
	}
}

// TestDriveTimesOutWaitingForASlot pins the run budget while a run waits for its target's
// concurrency slot: the wait ends in a run-budget timeout, and no slot stays held. The
// second case has a free slot and a budget that is already spent, where the select in
// acquireSlot may win the slot and must give it back.
func TestDriveTimesOutWaitingForASlot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		timeout string
		full    bool
	}{
		{name: "slot is full", timeout: "30ms", full: true},
		{name: "slot is free but the budget is spent", timeout: "1ns"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			cor := mocks.NewMockCorrelator(ctrl)
			cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("r").AnyTimes()
			eng, err := Build(mustResolve(t, config.Config{Targets: map[string]config.Target{
				"sut": {Adapter: "shell", Command: []string{"echo"}, MaxConcurrency: 1, RunTimeout: tt.timeout},
			}}), mocks.NewMockTraceStore(ctrl), cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			held := 0
			if tt.full {
				eng.sems["sut"] <- struct{}{}
				held = 1
			}
			want := fmt.Sprintf(`engine: drive "sut": run timeout after %s (phase: drive): context deadline exceeded`, tt.timeout)
			// Repeated because select picks at random between a free slot and a done context.
			for range 20 {
				_, err := eng.Drive(context.Background(), "sut", nil)
				if err == nil || err.Error() != want {
					t.Fatalf("Drive error = %v, want %q", err, want)
				}
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("Drive error %v does not wrap context.DeadlineExceeded", err)
				}
				if got := len(eng.sems["sut"]); got != held {
					t.Fatalf("%d slots held after a timed-out drive, want %d", got, held)
				}
			}
		})
	}
}

// TestSingleDriveRefusesABaseURLTarget: a target with only http.base_url has no request
// for a single drive to send, so the drive stops before a run id is issued instead of
// reaching the driver with an empty URL.
func TestSingleDriveRefusesABaseURLTarget(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	eng, err := Build(mustResolve(t, config.Config{Targets: map[string]config.Target{
		"api": {Adapter: "http", HTTP: config.HTTP{BaseURL: "http://h"}},
	}}), mocks.NewMockTraceStore(ctrl), mocks.NewMockCorrelator(ctrl)) // no Inject expected
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	const want = `engine: target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`
	if _, err := eng.Drive(context.Background(), "api", nil); err == nil || err.Error() != want {
		t.Errorf("Drive error = %v, want %q", err, want)
	}
	for _, parallel := range []bool{false, true} {
		if _, err := eng.DriveNInput(context.Background(), "api", nil, "{}", 2, parallel); err == nil || err.Error() != want {
			t.Errorf("DriveNInput(parallel=%v) error = %v, want %q", parallel, err, want)
		}
	}
}
