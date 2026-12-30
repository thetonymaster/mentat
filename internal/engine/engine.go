package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/thetonymaster/mentat/internal/comparator"
	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/expectations"
	"github.com/thetonymaster/mentat/internal/registry"
	"github.com/thetonymaster/mentat/internal/result"
	"github.com/thetonymaster/mentat/internal/trace"
)

// maxConcurrentResolves bounds concurrent trace resolutions per engine. The
// per-target slot bounds SUT execution only (FR-001), so this separate, generous
// bound is what keeps a large parallel batch from stampeding the trace store —
// without re-serializing the batch. Internal constant by design, not user-facing
// configuration (feature 004, research R2).
const maxConcurrentResolves = 8

// Engine wires configuration, a trace store, and a correlator into the
// Drive/Comparator lifecycle. Build is the only SUPPORTED way to construct it: a
// composite literal compiles and engine_test.go:186 builds one, but it bypasses both
// the sealed registry and the phrase snapshot Build installs (see phrases below), so
// every production path goes through Build. Say "supported", not "only": the lazy
// resolveSem below exists precisely because another construction path is reachable.
type Engine struct {
	cfg      config.Config
	cor      core.Correlator
	st       core.TraceStore
	sems     map[string]chan struct{} // per-target concurrency gate (SUT execution only)
	pinned   string                   // when set, Drive resolves this run id instead of driving
	pricing  core.Pricing
	patterns expectations.Patterns
	logger   *slog.Logger       // silent (discard) by default; emits drive.start lifecycle narration to stderr
	reg      *registry.Registry // this engine's own sealed seam registry (comparators/drivers/matchers)

	// phrases is this engine's contributed-Gherkin-phrase snapshot: every phrase its
	// comparators declare, captured ONCE by Build (capturePhrases, build.go) after the
	// registry is sealed, and never written again.
	//
	// It is a FIELD, per-engine like reg and resolveOnce, so two engines in one process
	// never observe each other's phrases. That is the isolation property a package-level
	// first-writer-wins cache broke in 012, and a snapshot must not re-break it (FR-007).
	//
	// No synchronisation is needed: the write happens inside Build, before the *Engine
	// pointer escapes, so every reader observes it through that publication.
	//
	// An Engine constructed directly rather than through Build reads nil here and
	// answers "no phrases". Build is the only supported constructor (see the type
	// comment above); the single direct construction in this tree passes an empty
	// registry, for which nil is also the computed answer, so the two agree. A future
	// direct construction with a POPULATED registry would silently observe no phrases
	// — construct through Build.
	phrases []PhraseBinding

	// resolveSem gates cor.Resolve calls at maxConcurrentResolves. Lazily built on
	// first use (sync.Once, race-free) rather than wired in Build: it is a fixed
	// internal bound, not a configurable seam, and lazy init keeps every existing
	// Engine construction path working unchanged.
	resolveOnce sync.Once
	resolveSem  chan struct{}
}

// withResolveSlot runs fn under the engine-wide resolve bound. Waiting for a
// resolve slot honours ctx so a cancelled run never blocks on the gate.
func (e *Engine) withResolveSlot(ctx context.Context, fn func(ctx context.Context) (*trace.Trace, error)) (*trace.Trace, error) {
	e.resolveOnce.Do(func() { e.resolveSem = make(chan struct{}, maxConcurrentResolves) })
	select {
	case e.resolveSem <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("engine: wait for trace-resolution slot: %w", ctx.Err())
	}
	defer func() { <-e.resolveSem }()
	return fn(ctx)
}

// resolve runs the LIVE stability-gated cor.Resolve under the resolve bound —
// the only resolution mode reachable from live drives (FR-004). It carries the
// per-run completeness contract the engine derived from the target (feature 008).
func (e *Engine) resolve(ctx context.Context, runID string, contract core.CompletenessContract) (*trace.Trace, error) {
	return e.withResolveSlot(ctx, func(ctx context.Context) (*trace.Trace, error) {
		return e.cor.Resolve(ctx, e.st, core.ResolveRequest{RunID: runID, Contract: contract})
	})
}

// completenessContract derives the per-run completeness contract the engine hands to
// the live resolver (feature 008, data-model). Kind is adapter-derived, never user-set:
// shell spawns a process whose trace settles on exit ("spawned"); http is a bounded
// request/response ("request"). mcp/grpc are a documented forward-mapping with no driver
// yet, so they are not mapped here (YAGNI) — a target with any other adapter carries an
// empty kind. Mode and Settle ride through from the target's config, kind-defaulted by
// config.Resolve, which every engine's config has been through because Build accepts only
// a config.Resolved. Comparators never see this contract (invariant #1) — it rides the
// resolve seam only.
func completenessContract(t config.Target) core.CompletenessContract {
	var kind string
	switch t.Adapter {
	case "shell":
		kind = "spawned"
	case "http":
		kind = "request"
	}
	return core.CompletenessContract{
		Kind:   kind,
		Mode:   t.Completeness.Mode,
		Settle: t.Completeness.Settle,
	}
}

// qualifierBounded is the canonical trace-completeness qualifier (contracts §3, the
// single source of truth). The %s is the target's effective settle value. It is
// attached to a completeness-sensitive verdict when the run's contract is bounded
// (request-scoped, non-strict), rendered by reporters verbatim on pass AND fail.
const qualifierBounded = "trace-completeness: bounded by ingestion window (settle %s); spans exported later are not observed"

// qualifierLedger is the ledger-mode completeness qualifier, attached under the same
// rules as qualifierBounded (completeness-sensitive, unpinned) to every ledger-mode
// target.
const qualifierLedger = "trace-completeness: message ledger closed (every routed message processed); spans outside the ledger are bounded by the stability gate only"

// boundedQualifier returns the completeness qualifier for a contract, if any. Ledger
// mode always carries the ledger qualifier. Otherwise a qualifier applies when — and
// only when — the contract is bounded: request-scoped (Kind=="request") AND non-strict
// (Mode != "strict"). Spawned contracts settle to a complete forest and strict
// contracts assert exact completeness, so neither carries the caveat (FR-009). The
// bool is false when no qualifier applies.
func boundedQualifier(c core.CompletenessContract) (string, bool) {
	// Ledger mode has no settle window to name: it proves every routed message was
	// processed, not that spans outside the ledger all arrived — on any adapter kind,
	// since the consumers are other processes than a spawned SUT.
	if c.Mode == "ledger" {
		return qualifierLedger, true
	}
	if c.Kind == "request" && c.Mode != "strict" {
		return fmt.Sprintf(qualifierBounded, c.Settle), true
	}
	return "", false
}

// Compare invokes the named comparator over ev/exp and, when the expectation is
// completeness-sensitive AND the target's contract is bounded, appends the canonical
// ingestion-window qualifier to the returned Verdict — on pass AND fail alike. The
// comparator itself never sees the contract (invariant #1): the engine attaches the
// qualifier AFTER the comparator returns, from Evidence-free run metadata. A
// comparator error propagates unqualified (no verdict to qualify).
func (e *Engine) Compare(ctx context.Context, target, name string, ev core.Evidence, exp core.Expectation, sensitive bool) (core.Verdict, error) {
	c, ok := e.Comparator(name)
	if !ok {
		return core.Verdict{}, fmt.Errorf("engine: no comparator %q", name)
	}
	v, err := c.Compare(ctx, ev, exp)
	if err != nil {
		return v, err
	}
	// A pinned engine resolves through ResolveComplete (known-complete replay/diff):
	// that evidence is exact by definition, not ingestion-window bounded, so it never
	// carries the qualifier — even for an http target whose live contract is bounded.
	if sensitive && e.pinned == "" {
		if q, ok := boundedQualifier(completenessContract(e.cfg.Targets[target])); ok {
			v.Qualifiers = append(v.Qualifiers, q)
		}
	}
	return v, nil
}

// Aggregate is the multi-run sibling of Compare: it invokes the named aggregate
// comparator over evs/exp and attaches the same bounded-contract qualifier when the
// aggregate assertion is completeness-sensitive. The CEL-aggregate step ("the runs
// satisfy") is completeness-sensitive, so this is where a bounded run's aggregate
// verdict gains its caveat. In ledger mode the qualifier is withheld when any sample
// is Failed: that sample's ledger was never shown closed.
func (e *Engine) Aggregate(ctx context.Context, target, name string, evs []core.Evidence, exp core.Expectation, sensitive bool) (core.Verdict, error) {
	c, ok := e.AggregateComparator(name)
	if !ok {
		return core.Verdict{}, fmt.Errorf("engine: no aggregate comparator %q", name)
	}
	v, err := c.Aggregate(ctx, evs, exp)
	if err != nil {
		return v, err
	}
	// Known-complete (pinned) evidence is exact, not bounded — no qualifier (see Compare).
	if sensitive && e.pinned == "" {
		contract := completenessContract(e.cfg.Targets[target])
		// The ledger qualifier claims every sample's ledger closed; a Failed sample's
		// resolution did not conclude, so the claim would be false for the set.
		ledgerUnproven := contract.Mode == "ledger" && slices.ContainsFunc(evs, func(ev core.Evidence) bool { return ev.Failed })
		if q, ok := boundedQualifier(contract); ok && !ledgerUnproven {
			v.Qualifiers = append(v.Qualifiers, q)
		}
	}
	return v, nil
}

// resolveComplete runs the KNOWN-COMPLETE cor.ResolveComplete under the same
// resolve bound. Reached only via the pinned branch: a pinned run is by
// definition saved/historical — PinRun's sole production caller is
// ctl.ReplayFeature (feature 004, plan U1) — so replay skips the stability
// sleep while live paths (Drive unpinned, DriveN) cannot reach this mode.
func (e *Engine) resolveComplete(ctx context.Context, runID string) (*trace.Trace, error) {
	return e.withResolveSlot(ctx, func(ctx context.Context) (*trace.Trace, error) {
		return e.cor.ResolveComplete(ctx, e.st, runID)
	})
}

// Pricing returns the per-model cost table wired at Build (may be nil).
func (e *Engine) Pricing() core.Pricing { return e.pricing }

// ShapePattern resolves a named sidecar shape pattern loaded at Build. The bool is false
// for an unknown name; the step layer pre-checks names in sc.Before so this is a safety net.
func (e *Engine) ShapePattern(name string) ([]comparator.ShapeExpectation, bool) {
	return e.patterns.Get(name)
}

// PinRun makes subsequent Drive calls resolve runID from the store instead of
// running the SUT — used by `mentatctl agent replay` to re-evaluate a stored run.
//
// Invariant: PinRun MUST be called before any concurrent Drive (i.e. at single-threaded
// composition/setup time, the same discipline the registry uses — populated before
// concurrent scenario execution begins). No mutex is needed because this is a setup-time
// operation, not a concurrent one.
func (e *Engine) PinRun(runID string) { e.pinned = runID }

// Adapter reports the adapter kind of a configured target ("shell", "http", …) and
// whether the target exists. Read-only; the step layer uses it to reject a
// request-body step against an adapter that does not consume a body (only http
// does), so the body is never silently discarded (Constitution IV).
func (e *Engine) Adapter(target string) (string, bool) {
	t, ok := e.cfg.Targets[target]
	return t.Adapter, ok
}

// Comparator resolves a named comparator from this engine's own registry.
func (e *Engine) Comparator(name string) (core.Comparator, bool) {
	return e.reg.Comparator(name)
}

// Comparators returns this engine's registered comparator names, sorted. It exists to
// serve the unknown-name error of the Gherkin comparator step (feature 011): naming
// what IS registered is the difference between a usable seam and a guessing game.
func (e *Engine) Comparators() []string {
	return e.reg.Comparators()
}

// PhraseBinding pairs one contributed Gherkin phrase with the name of the
// comparator that declared it.
//
// The pairing lives here rather than as a field on ContributedPhrase because the
// binding is STRUCTURAL — a phrase is resolved through the comparator that offered
// it, so there is nothing for an author to get wrong. A name field on the phrase
// would be a second, forgeable statement of the same fact. Collision errors need
// the contributor's name, which is why it is carried alongside rather than dropped.
//
// Every field here is a VALUE type, and that is load-bearing rather than incidental.
// The engine's phrase snapshot is copied shallowly in two places — element-wise when
// Build captures it, and by slices.Clone on every read — and both are COMPLETE copies
// only because nothing in this graph holds a reference.
//
// Adding a POINTER or INTERFACE field makes both copies aliases again while everything
// still compiles and every behavioural test still passes: measured, not assumed. (A
// slice or map field trips the compiler first, because tests compare these structs with
// `!=` — an accident of how those tests happen to be written, not a guarantee.)
// TestPhraseSnapshotStructsHoldOnlyValueTypes (internal/engine/engine_test.go) is what
// names such a change for what it is, rather than letting it land quietly.
type PhraseBinding struct {
	Comparator string
	Phrase     core.ContributedPhrase
}

// ContributedPhrases returns every Gherkin phrase this engine's comparators
// contribute, paired with its contributor, in sorted comparator-name order —
// preserving each comparator's own declaration order within its block.
//
// The answer is the snapshot Build captured (capturePhrases, build.go), not a fresh
// interrogation of the comparators: the seam is consulted ONCE PER ENGINE BUILD, which
// is what mentat.go, core.PhraseContributor and 012's phrase-seam contract all promise.
// Re-asking would let a comparator whose phrase list is not a pure function of itself
// hand a different vocabulary to each surface — documented on one, validated on a
// second, registered on a third — with nothing in the system noticing.
//
// It cannot fail, so it returns no error: reading a field that was filled while the
// registry was sealed has no failure mode. The one defensive case — a comparator the
// registry lists but cannot resolve — is reported by Build, where the walk now happens.
//
// Each answer is a COPY. The snapshot is the engine's own state, so handing out the
// slice itself would leave every caller holding a live reference to it: one write by
// any surface would rewrite what every later caller sees, which is the drift this
// freeze removes arriving through the other door. slices.Clone is the copy, and not
// make+copy: slices.Clone(nil) is nil, so the overwhelmingly common contributor-free
// engine still allocates nothing per call, while make would allocate on every one.
// A shallow copy is complete here — every field of PhraseBinding and
// core.ContributedPhrase is a string, which is why no deep-copy machinery appears.
//
// It adds NO registry: phrases are data already reachable through the comparator
// registry, and a seventh registry for them would be an abstraction with no second
// implementation.
//
// The sort is a CORRECTNESS requirement, not tidiness. The runner returns the first
// matching step definition, so registration order decides which pattern wins a
// collision; map iteration order would make an unchanged suite resolve differently
// between runs.
//
// Scoped to this engine. Two engines in one process never observe each other's
// phrases, which is the property the per-engine sealed registry established in 007
// and which this accessor must not quietly undo.
func (e *Engine) ContributedPhrases() []PhraseBinding {
	return slices.Clone(e.phrases)
}

// AggregateComparator resolves a named aggregate comparator from this engine's registry.
func (e *Engine) AggregateComparator(name string) (core.AggregateComparator, bool) {
	return e.reg.AggregateComparator(name)
}

// Reporter resolves a named reporter from this engine's own registry, and Reporters
// lists what is registered. Together they satisfy report.ReporterResolver, so the
// emission path takes the Engine rather than a *registry.Registry — the registry stays
// unexported and emission depends on the two methods it actually uses (feature 010).
func (e *Engine) Reporter(name string) (result.Reporter, bool) {
	return e.reg.Reporter(name)
}

// Reporters returns this engine's registered reporter names, sorted.
func (e *Engine) Reporters() []string {
	return e.reg.Reporters()
}

// Drive injects the run tag, runs the SUT, then resolves and merges its trace.
// When PinRun was called, it resolves the pinned run id without driving.
func (e *Engine) Drive(ctx context.Context, target string, args []string) (core.Evidence, error) {
	if e.pinned != "" {
		tr, err := e.resolveComplete(ctx, e.pinned)
		if err != nil {
			return core.Evidence{}, fmt.Errorf("engine: resolve pinned run %q: %w", e.pinned, err)
		}
		return core.Evidence{RunID: e.pinned, Trace: tr}, nil
	}
	ev, err := e.driveOnce(ctx, target, args, "")
	if err != nil {
		return core.Evidence{}, err
	}
	return ev, nil
}

// driveOnce performs one live drive. On a harness failure it returns an Evidence
// flagged Failed (with RunID + FailureKind) AND the wrapped error, so single-run
// Drive can surface the error while multi-run DriveN can record the sample.
// Structural errors (unknown target/adapter) carry an empty RunID.
func (e *Engine) driveOnce(ctx context.Context, target string, args []string, input string) (core.Evidence, error) {
	t, ok := e.cfg.Targets[target]
	if !ok {
		return core.Evidence{}, fmt.Errorf("engine: unknown target %q", target)
	}
	drv, ok := e.reg.Driver(t.Adapter)
	if !ok {
		return core.Evidence{}, fmt.Errorf("engine: no driver for adapter %q", t.Adapter)
	}
	// Such a target names no single request to send; only a Session can drive it.
	if t.HTTP.BaseURL != "" {
		return core.Evidence{}, fmt.Errorf(`engine: target %q uses http.base_url; use "I send METHOD \"/path\"" instead`, target)
	}
	// The target's resolved run budget bounds this run (feature 003). The run context
	// derives its deadline from the scenario context and the budget timeout, so
	// cancellation composes: whichever bound (scenario, budget, poll) fires first wins.
	// Unbounded is the only way to run without a bound: config.Resolve gives every other
	// budget a positive Timeout.
	budget := t.Budget
	spec := e.runSpec(target, t)
	spec.Command = append(append([]string{}, t.Command...), args...)
	spec.Input = input
	spec.HTTP = core.HTTPSpec{
		URL:     t.HTTP.URL,
		Method:  t.HTTP.Method,
		Headers: maps.Clone(t.HTTP.Headers), // a driver may write to its spec; later runs must not see it
	}
	runID := e.cor.Inject(ctx, &spec)
	e.logger.InfoContext(ctx, "drive.start", "target", target, "adapter", t.Adapter, "command", spec.Command, "run_id", runID)

	runCtx := ctx
	if !budget.Unbounded && budget.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, budget.Timeout)
		defer cancel()
	}

	release, err := e.acquireSlot(ctx, runCtx, target, "drive", budget)
	if err != nil {
		return core.Evidence{RunID: runID, Failed: true, FailureKind: core.FailureKindDriver, FailureMsg: err.Error()}, err
	}
	// The slot bounds SUT execution only (FR-001): it is released explicitly the
	// moment drv.Run returns — never held through trace resolution — so parallel
	// runs overlap their ingestion waits instead of summing them. Explicit release,
	// not defer-to-end-of-run (feature 004, research R2).
	res, err := drv.Run(runCtx, spec)
	release() // SUT finished (or failed): free the slot before any resolution work
	if err != nil {
		werr := budgetTimeout(ctx, runCtx, target, "drive", budget)
		if werr == nil {
			werr = fmt.Errorf("engine: drive %q: %w", target, err)
		}
		return core.Evidence{RunID: runID, Failed: true, FailureKind: core.FailureKindDriver, FailureMsg: werr.Error()}, werr
	}
	tr, err := e.resolve(runCtx, runID, completenessContract(t))
	if err != nil {
		werr := budgetTimeout(ctx, runCtx, target, "resolve", budget)
		if werr == nil {
			werr = fmt.Errorf("engine: resolve run %q: %w", runID, err)
		}
		// Retain the real driver Output: the driver succeeded, only resolution failed.
		return core.Evidence{RunID: runID, Output: res.Output, Failed: true, FailureKind: core.FailureKindResolve, FailureMsg: werr.Error()}, werr
	}
	return core.Evidence{RunID: runID, Trace: tr, Output: res.Output}, nil
}

// runSpec returns the parts of a RunSpec that depend only on the target, shared by single
// drives and by the calls of a Session.
func (e *Engine) runSpec(target string, t config.Target) core.RunSpec {
	// Only inject OTEL_EXPORTER_OTLP_ENDPOINT when one is configured (FR-006/SC-004).
	// The shell driver appends spec.Env AFTER os.Environ(), so injecting an empty
	// value would override the SUT's working ambient endpoint and export nowhere
	// (audit D4). Absent key ⇒ ambient survives; configured value ⇒ config wins.
	env := map[string]string{}
	if e.cfg.OTLPEndpoint != "" {
		env["OTEL_EXPORTER_OTLP_ENDPOINT"] = e.cfg.OTLPEndpoint
	}
	return core.RunSpec{
		Target:  target,
		Adapter: t.Adapter,
		Env:     env,
		// KillGrace rides the spec so the driver reaps the process tree without importing
		// config.
		KillGrace: t.Budget.KillGrace,
		// The target's answer-extraction policy (US8), converted from validated
		// config (pattern precompiled once at load). The shell driver applies it to
		// stdout; the zero value is whole, so targets without `extract` are unchanged.
		Extract: t.Extract.Policy(),
	}
}

// acquireSlot waits for one of the target's concurrency slots until run is done.
// On success the caller must call release exactly once, as soon as the SUT work
// returns. On error no slot is held and release is nil. parent is the context run
// derives from; it tells a run-budget timeout from a scenario/suite cancellation
// (see budgetTimeout). phase names the caller's step in the error.
func (e *Engine) acquireSlot(parent, run context.Context, target, phase string, budget config.RunBudget) (release func(), err error) {
	waitErr := func() error {
		if werr := budgetTimeout(parent, run, target, phase, budget); werr != nil {
			return werr
		}
		return fmt.Errorf("engine: %s %q: %w", phase, target, run.Err())
	}

	sem := e.sems[target]
	select {
	case sem <- struct{}{}:
	case <-run.Done():
		return nil, waitErr()
	}
	// If the batch/scenario was cancelled while we waited for the slot, do not start
	// the SUT — its result would be discarded (FR-008). Abort before driving.
	if run.Err() != nil {
		<-sem
		return nil, waitErr()
	}
	return func() { <-sem }, nil
}

// budgetTimeout returns the FR-007 per-run-budget-timeout error for a phase
// (drive/resolve), or nil when the failure was NOT a budget timeout (the caller
// then wraps the underlying cause with its usual message). A budget timeout is when
// the derived run context passed its deadline while the parent scenario context is
// still live — a scenario/suite cancellation would also cancel the parent, and is
// reported as cancellation, not a run-budget timeout. DeadlineExceeded is wrapped so
// callers can still errors.Is the returned error.
func budgetTimeout(parent, run context.Context, target, phase string, budget config.RunBudget) error {
	if !errors.Is(run.Err(), context.DeadlineExceeded) || parent.Err() != nil {
		return nil
	}
	return fmt.Errorf("engine: %s %q: run timeout after %s (phase: %s): %w", phase, target, budget.Timeout, phase, context.DeadlineExceeded)
}

// DriveN runs the scenario n times and returns one Evidence per run, driving with
// an empty request body/Input. It is the stable entry point for the prompt/scenario
// drive steps, which carry their argument via Command, not the body. Body-bearing
// steps (US4's HTTP request body) call DriveNInput.
func (e *Engine) DriveN(ctx context.Context, target string, args []string, n int, parallel bool) ([]core.Evidence, error) {
	return e.DriveNInput(ctx, target, args, "", n, parallel)
}

// DriveNInput is DriveN with an explicit request body/Input threaded into each
// run's RunSpec.Input (US4). A non-empty input is the HTTP request body the
// driver sends verbatim; the shell driver ignores Input, so prompt/scenario runs
// pass "" and are byte-identical to before. Semantics are otherwise DriveN's: a
// harness failure on an iteration becomes a typed failed sample (not an aborted
// batch); a structural error aborts. Serial by default; parallel iterations each
// acquire the existing per-target semaphore, with results collected by index.
//
//revive:disable:max-control-nesting baseline 2026-12-21: nesting deeper than 3; flatten, then delete this and the enable below
func (e *Engine) DriveNInput(ctx context.Context, target string, args []string, input string, n int, parallel bool) ([]core.Evidence, error) {
	if n < 1 {
		return nil, fmt.Errorf("engine: DriveN needs n>=1, got %d", n)
	}
	if e.pinned != "" {
		if n > 1 {
			return nil, fmt.Errorf("engine: cannot multi-run a pinned scenario (n=%d); replay is deterministic", n)
		}
		// A pinned engine replays a SAVED run: route through Drive's pinned
		// branch (known-complete resolve, no Inject, no SUT execution) instead of
		// driveOnce's live path. The godog steps always call DriveN, so without
		// this the pinned branch was unreachable from replay: DriveN(n=1)
		// re-drove the SUT and resolved a fresh injected run id (feature 004,
		// plan U1, FR-004).
		ev, err := e.Drive(ctx, target, args)
		if err != nil {
			return nil, err
		}
		return []core.Evidence{ev}, nil
	}
	evs := make([]core.Evidence, n)
	collect := func(ctx context.Context, i int) error {
		ev, err := e.driveOnce(ctx, target, args, input)
		if err != nil && ev.RunID == "" {
			return err // structural error: abort
		}
		evs[i] = ev // success, or a typed failed sample (ev.Failed)
		return nil
	}
	if !parallel {
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("engine: DriveN %q cancelled: %w", target, ctx.Err())
			}
			if err := collect(ctx, i); err != nil {
				return nil, err
			}
		}
		return evs, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("engine: DriveN %q cancelled: %w", target, ctx.Err())
	}
	// Wrap the batch so the first structural error cancels iterations that have not
	// yet started driving (FR-008): driveOnce honours batchCtx at the semaphore and
	// just before driving. Iterations already driving finish (bounded by their run
	// budget) — the guarantee is "not yet started ⇒ never starts", not mid-flight kill.
	batchCtx, cancelBatch := context.WithCancel(ctx)
	defer cancelBatch()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var structErr error
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if batchCtx.Err() != nil {
				return // batch already doomed: never start this iteration
			}
			if err := collect(batchCtx, i); err != nil {
				mu.Lock()
				if structErr == nil {
					structErr = err
				}
				mu.Unlock()
				cancelBatch()
			}
		}(i)
	}
	wg.Wait()
	if structErr != nil {
		return nil, structErr
	}
	// Mirror the serial path: if the parent context was cancelled mid-batch (after
	// the pre-check, while goroutines ran) with no structural error, un-started
	// iterations left zero-value Evidence. Surface the cancellation rather than
	// returning a silent partial success (CLAUDE.md invariant #4). Check the parent
	// ctx, not batchCtx — a structural cancel of batchCtx already returned via structErr.
	if ctx.Err() != nil {
		return nil, fmt.Errorf("engine: DriveN %q cancelled: %w", target, ctx.Err())
	}
	return evs, nil
}

//revive:enable:max-control-nesting
