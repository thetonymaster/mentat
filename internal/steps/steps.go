package steps

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	messages "github.com/cucumber/messages/go/v21"
	"github.com/thetonymaster/mentat/internal/comparator"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/engine"
	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/report"
)

var (
	reSatisfiesInline     = regexp.MustCompile(`^the run satisfies "([^"]*)"$`)
	reSatisfiesDoc        = regexp.MustCompile(`^the run satisfies:$`)
	reRunsSatisfiesInline = regexp.MustCompile(`^the runs satisfy "([^"]*)"$`)
	reRunsSatisfiesDoc    = regexp.MustCompile(`^the runs satisfy:$`)
	reRunsTag             = regexp.MustCompile(`^@runs\((\d+)(?:,(parallel))?\)$`)
	reMatchesShape        = regexp.MustCompile(`^the run matches shape "([^"]*)"$`)
	reSpanOrdinal         = regexp.MustCompile(`^(\d+)(?:st|nd|rd|th)$`)
)

type world struct {
	eng *engine.Engine
	col *report.Collector
	// ctx is the scenario's context, captured in sc.Before. Every scenario-scoped
	// operation (drive, resolve, compare, aggregate, judge) runs under it so one
	// budget/cancellation bounds them all (feature 003, FR-004). A fresh background
	// context is banned in this file (a ctx_guard test enforces it) to prevent the
	// audit-B2 regression of discarding the scenario context.
	ctx context.Context
	// uri is the feature file's path, captured in sc.Before from scenario.Uri. The
	// body-fixture step resolves a relative fixture path against filepath.Dir(uri)
	// so a body lives next to the .feature that references it; absolute paths are
	// used as-is.
	uri        string
	target     string
	ev         core.Evidence
	evs        []core.Evidence
	n          int
	parallel   bool
	lastDetail *core.AggregateDetail
	// lastJudge accumulates the judge-token usage of every semantic check in the
	// scenario (US6). The After hook is verdict-authoritative (it rebuilds the
	// Verdict from stepErr, not the comparator's return), so — mirroring lastDetail —
	// check() records each Verdict.Judge here so the usage still reaches report.Derive.
	// Nil until a semantic check actually issues a judge call (no fabricated zeros).
	lastJudge *core.JudgeUsage
	// lastQualifiers accumulates the completeness qualifiers the engine attached to
	// this scenario's completeness-sensitive verdicts (feature 008, US2). Like
	// lastDetail/lastJudge it is recorded here because the After hook rebuilds the
	// Verdict from stepErr — so the qualifiers still reach report.Derive on pass AND
	// fail. Deduplicated: repeated sensitive steps against the same bounded target
	// carry one identical caveat, not N copies. Nil when no bounded-sensitive verdict
	// occurred.
	lastQualifiers []string
	// budget is the optional post-scenario judge-spend ceiling (US6); nil disables the
	// check (today's behaviour). abort cancels the suite context when the budget trips,
	// so no new scenario starts a judge call. Both are wired at the composition root.
	budget *report.Budget
	abort  context.CancelFunc
	// sess is the scenario's HTTP chain, created by its first chain drive step and nil in
	// a scenario without one. calls counts the chain's calls; errors name a call by it.
	sess  *engine.Session
	calls int
	// pendingHeaders and pendingStatus shape the next call only, which clears them. A zero
	// pendingStatus declares nothing.
	pendingHeaders map[string]string
	pendingStatus  int
	// vars are the values that `I save` steps took from responses. Like the rest of the
	// world they end with the scenario.
	vars map[string]string
	// now and sleep are the clock of a poll; nil means the real one. sleep returns early,
	// with an error, when its context ends.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// Initializer binds the v1 grammar; results go to a discarded collector.
// Existing callers are unaffected; results are not surfaced.
func Initializer(eng *engine.Engine) (func(*godog.ScenarioContext), error) {
	return InitializerWithCollector(eng, report.NewCollector())
}

// InitializerWithCollector binds the v1 grammar and records one ScenarioResult per
// scenario into col. Use this at the composition root to capture run reports. It runs
// with no judge budget (unlimited) — today's behaviour.
func InitializerWithCollector(eng *engine.Engine, col *report.Collector) (func(*godog.ScenarioContext), error) {
	return InitializerWithBudget(eng, col, nil, nil)
}

// InitializerWithBudget is InitializerWithCollector plus a post-scenario judge-spend
// budget (US6). After each scenario's ledger is collected, the budget accounts its
// completed judge cost; when the running total crosses the ceiling (or a usage cannot
// be priced) abort cancels the suite context so no NEW scenario starts a judge call.
// A nil budget disables the check (unlimited); a nil abort makes the trip advisory.
// It returns an error when this engine's comparator-contributed phrases cannot be
// prepared — an uncompilable or malformed pattern, or a comparator that contributes a
// phrase it cannot parse. That is reported HERE, at composition, rather than when a
// scenario happens to use the phrase: a defect in the extension surface must stop the
// suite before any SUT is driven, not produce one mysterious red scenario.
func InitializerWithBudget(eng *engine.Engine, col *report.Collector, budget *report.Budget, abort context.CancelFunc) (func(*godog.ScenarioContext), error) {
	return initializer(eng, col, budget, abort)
}

// initOption changes the world of each scenario before its first step. Tests use it.
type initOption func(*world)

// withClock replaces the clock of polls.
func withClock(now func() time.Time, sleep func(ctx context.Context, d time.Duration) error) initOption {
	return func(w *world) { w.now, w.sleep = now, sleep }
}

func (w *world) with(opts []initOption) *world {
	for _, opt := range opts {
		opt(w)
	}
	return w
}

func initializer(eng *engine.Engine, col *report.Collector, budget *report.Budget, abort context.CancelFunc, opts ...initOption) (func(*godog.ScenarioContext), error) {
	// Phrases are resolved ONCE per initializer, not per scenario: the contributed
	// set is a property of the engine, and re-resolving it per scenario would invite
	// it to differ between them.
	resolved, err := resolvePhrases(eng)
	if err != nil {
		return nil, err
	}
	// Prepared once: the step-argument agreement check for every built-in row plus
	// this engine's contributed phrases.
	stepArgs := newStepArguments(resolved)
	pats, err := stepPatternsFor(resolved)
	if err != nil {
		return nil, err
	}
	targets := eng.TargetModes()

	return func(sc *godog.ScenarioContext) {
		w := (&world{eng: eng, col: col, budget: budget, abort: abort}).with(opts)

		// Registration is table-driven: registerSteps binds every pattern in the
		// stepDefs metadata table (metadata.go), which is the single source of truth
		// shared by `mentat steps` / docs/steps.md, then binds this engine's
		// comparator-contributed phrases. A drift test proves registration is exactly
		// the partition of those two sources (see metadata_test.go).
		//
		// The phrase set is passed in rather than read from w.eng: the drift test
		// drives this path with a zero world whose eng is nil, so reaching through it
		// would panic and nil-guarding it would be a silent fallback.
		//
		// Handlers bind to THIS scenario's world, exactly as the built-in handler
		// selectors do — each scenario has its own evidence, context and ledger.
		phrases := make([]phraseStep, 0, len(resolved))
		for _, cp := range resolved {
			phrases = append(phrases, cp.step(w))
		}
		registerSteps(sc, w, phrases)

		// §7: compile every CEL expression in the scenario before any step runs,
		// so a malformed expectation fails before an expensive SUT is driven.
		sc.Before(func(ctx context.Context, scenario *godog.Scenario) (context.Context, error) {
			// Capture the scenario context so every step's drive/compare/judge runs
			// under it (FR-004). godog cancels it on suite interruption, so a signal
			// or scenario timeout reaches all scenario-scoped work.
			w.ctx = ctx
			// Capture the feature file path so the body-fixture step can resolve a
			// relative fixture against the feature's own directory.
			w.uri = scenario.Uri
			n, parallel, err := parseRunsTag(scenario.Tags)
			if err != nil {
				return ctx, err
			}
			w.n, w.parallel = n, parallel
			if err := w.precompileScenario(scenario.Steps); err != nil {
				return ctx, err
			}
			if err := precheckChain(eng, pats, targets, scenario); err != nil {
				return ctx, err
			}
			if err := w.precheckShapePatterns(scenario.Steps); err != nil {
				return ctx, err
			}
			// A step carrying an argument its step definition cannot receive —
			// built-in row or contributed phrase alike — is rejected here, before
			// any SUT is driven. The surplus
			// direction is the important one: the runner discards the argument
			// silently and the scenario reports PASSED on an expectation nobody read.
			if err := stepArgs.check(scenario.Steps); err != nil {
				return ctx, fmt.Errorf("scenario-init: %w", err)
			}
			return ctx, nil
		})

		sc.After(func(ctx context.Context, scenario *godog.Scenario, stepErr error) (context.Context, error) {
			w.report(scenario, stepErr)
			return ctx, nil
		})
	}, nil
}

// report records the scenario's result and charges its judge spend to the budget.
func (w *world) report(scenario *godog.Scenario, stepErr error) {
	v := core.Verdict{Pass: stepErr == nil, Detail: w.lastDetail, Judge: w.lastJudge, Qualifiers: w.lastQualifiers}
	if stepErr != nil {
		v.Reasons = []string{redactHeaderValues(stepErr.Error(), scenario.Steps)}
	}
	// report.Derive is an observer and never fails a scenario (audit A8):
	// a derivation problem yields a DerivationNote on the entry, not an
	// error. The verdict comes only from stepErr, so the hook returns nil.
	sr := report.Derive(scenario.Name, scenario.Uri, tagNames(scenario.Tags), v, w.evs, w.eng.Pricing())
	w.col.Append(sr)
	// Post-scenario judge budget (US6): account this scenario's completed judge
	// cost. On a trip (or an unpriceable usage) abort the suite context so the
	// next scenario starts no new judge call — in-flight votes already finished.
	// The scenario verdict itself is untouched (the hook still returns nil): the
	// budget gates SUBSEQUENT scenarios, it does not retroactively fail this one.
	if w.budget != nil {
		if err := w.budget.Add(sr); err != nil && w.abort != nil {
			w.abort()
		}
	}
}

// tagNames extracts the Name field from godog PickleTag slice.
func tagNames(tags []*messages.PickleTag) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Name)
	}
	return out
}

// errNoTarget is what every drive step returns before a target step ran.
var errNoTarget = errors.New("no target set; use a Given ... target step first")

func (w *world) target_(name string) error {
	// A chain sends every request to the target it began on, so a later target step would
	// be ignored by the sends and believed by the assertions.
	if w.sess != nil {
		return fmt.Errorf(`target %q: this scenario already sends its requests to %q; use one target step, before the first request`, name, w.target)
	}
	w.target = name
	return nil
}

func (w *world) runScenario(name string) error { return w.drive([]string{"--scenario", name}, "") }
func (w *world) runPrompt(p string) error      { return w.drive([]string{"--prompt", p}, "") }

// sendRequestBodyDoc drives the target with the doc-string as the request body
// (RunSpec.Input), the HTTP analogue of runPrompt. A missing doc-string is a hard
// error rather than a silently-empty body (No Silent Fallbacks).
func (w *world) sendRequestBodyDoc(doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("send-request-body step: expected a docstring body, got none")
	}
	if err := w.requireBodyAdapter(); err != nil {
		return err
	}
	return w.drive(nil, doc.Content)
}

// sendRequestBodyFixture reads a fixture file and drives the target with its
// contents as the request body (RunSpec.Input). A relative path resolves against
// the feature directory (filepath.Dir(w.uri)); an absolute path is used as-is. An
// unreadable fixture is a hard error naming the RESOLVED path, raised before any
// drive so a bad fixture never sends an empty body (No Silent Fallbacks).
func (w *world) sendRequestBodyFixture(path string) error {
	resolved := path
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(w.uri), resolved)
	}
	body, err := os.ReadFile(resolved)
	if err != nil {
		return fmt.Errorf("read request body fixture %q: %w", resolved, err)
	}
	if err := w.requireBodyAdapter(); err != nil {
		return err
	}
	return w.drive(nil, string(body))
}

// requireBodyAdapter rejects a request-body step whose target uses an adapter that
// does not consume a request body — only the http adapter does. Without this the
// shell adapter would silently discard the body (Constitution IV: no silent
// fallbacks). When no target is set the accessor reports ok=false and this passes
// through, leaving drive's "no target set" error to fire (path preserved).
func (w *world) requireBodyAdapter() error {
	if a, ok := w.eng.Adapter(w.target); ok && a != "http" {
		return fmt.Errorf("request-body step: target %q uses the %q adapter, which does not consume a request body (only http does)", w.target, a)
	}
	return nil
}

func (w *world) drive(args []string, input string) error {
	if w.target == "" {
		return errNoTarget
	}
	if w.sess != nil {
		return errMixedDrive
	}
	n := w.n
	if n < 1 {
		n = 1
	}
	evs, err := w.eng.DriveNInput(w.ctx, w.target, args, input, n, w.parallel)
	if err != nil {
		return err
	}
	w.evs = evs
	w.ev = evs[0] // single-run comparators evaluate the first run
	// R4 rule 2 (A2): a single-run scenario fails the moment its one run failed —
	// even with no Then step, and even though a resolve failure retains the driver
	// Output. Multi-run (@runs(N>1)) keeps the typed-failed-sample model so the
	// aggregate policy decides.
	if n == 1 && evs[0].Failed {
		return fmt.Errorf("run %q failed: %s", evs[0].RunID, evs[0].FailureMsg)
	}
	return nil
}

// check runs a completeness-INsensitive single-run comparator (presence, ordering,
// value/semantic matches, lower-bound counts) — its verdict never gains the
// ingestion-window qualifier.
func (w *world) check(name string, exp core.Expectation) error {
	return w.checkExp(name, exp, false, true)
}

// checkOutput runs a comparator that reads only the driver's output, so in a chain it
// neither waits for the trace nor ends the sends. Its row is marked outputOnly. Late spans
// cannot falsify it, so it is never completeness-sensitive.
func (w *world) checkOutput(name string, exp core.Expectation) error {
	return w.checkExp(name, exp, false, false)
}

// checkSensitive runs a completeness-SENSITIVE single-run comparator (absence,
// exact-count, budget/error-count) — whose green verdict could be falsified by a
// span exported after the ingestion window. Against a bounded (request-scoped,
// non-strict) target the engine attaches the qualifier; the join is the engine's,
// not the comparator's (invariant #1).
func (w *world) checkSensitive(name string, exp core.Expectation) error {
	return w.checkExp(name, exp, true, true)
}

// checkExp resolves and runs a single-run comparator through the engine, which
// attaches the completeness qualifier when sensitive AND the target's contract is
// bounded. Judge usage and any attached qualifiers are recorded on the world BEFORE
// the pass/fail branch so a failing verdict still accounts for both.
//
// It refuses to run before anything was driven: w.ev would be a zero-valued Evidence,
// which assertions such as `the result equals ""` accept, so the scenario would pass
// having observed nothing. That guard precedes the @runs one, whose message says only
// the first run is evaluated, which is untrue when there is none.
//
// needTrace says whether the comparator reads the trace. In a chain that is what fetches
// it, so a check that does not leaves the chain open for another send.
func (w *world) checkExp(name string, exp core.Expectation, sensitive, needTrace bool) error {
	if len(w.evs) == 0 {
		return fmt.Errorf("%s: no run driven; use a When ... step first", name)
	}
	if w.n > 1 {
		return fmt.Errorf("single-run step in a @runs(%d) scenario evaluates only the first run; use \"the runs satisfy\" for assertions across all runs", w.n)
	}
	if needTrace {
		if err := w.ensureTrace(); err != nil {
			return err
		}
	}
	v, err := w.eng.Compare(w.ctx, w.target, name, w.ev, exp, sensitive)
	// Record any judge usage BEFORE the pass/fail branch: a failing semantic verdict
	// still consumed judge tokens, and the ledger must account for it (US6). A
	// non-semantic comparator leaves v.Judge nil, so this is a no-op for them.
	if v.Judge != nil {
		w.lastJudge = addJudge(w.lastJudge, v.Judge)
	}
	w.recordQualifiers(v.Qualifiers)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if !v.Pass {
		return fmt.Errorf("%s failed: %s", name, strings.Join(v.Reasons, "; "))
	}
	return nil
}

// recordQualifiers folds the engine-attached qualifiers into w.lastQualifiers,
// deduplicating so repeated sensitive steps against the same bounded target contribute
// one identical caveat rather than N copies.
func (w *world) recordQualifiers(qs []string) {
	for _, q := range qs {
		if !slices.Contains(w.lastQualifiers, q) {
			w.lastQualifiers = append(w.lastQualifiers, q)
		}
	}
}

// addJudge folds add into acc field-wise, allocating acc on first use. It sums the
// per-check judge usage across a scenario's semantic steps (US6). The judge model id
// is carried (last non-empty wins — every vote goes to the same configured judge).
func addJudge(acc, add *core.JudgeUsage) *core.JudgeUsage {
	if add == nil {
		return acc
	}
	if acc == nil {
		acc = &core.JudgeUsage{}
	}
	acc.Calls += add.Calls
	acc.InputTokens += add.InputTokens
	acc.OutputTokens += add.OutputTokens
	if add.Model != "" {
		acc.Model = add.Model
	}
	return acc
}

func (w *world) toolsInOrder(tbl *godog.Table) error {
	// Measured on godog v0.15.1: a step declaring a data table but carrying a DOCSTRING
	// reaches this handler with a typed-nil *godog.Table, and dereferencing tbl.Rows is
	// a panic in library code — forbidden by Constitution IV. StepArguments rejects that
	// step at scenario init, so this is the last line of defence rather than the first,
	// which is exactly how the nine docstring handlers already treat their own nil.
	if tbl == nil {
		return fmt.Errorf("tools-in-order: expected a data table, got none")
	}
	var order []string
	for i, row := range tbl.Rows {
		if len(row.Cells) == 0 {
			return fmt.Errorf("tools-in-order: table row %d has no cells", i)
		}
		tool := strings.TrimSpace(row.Cells[0].Value)
		if tool == "" {
			return fmt.Errorf("tools-in-order: table row %d has empty tool name", i)
		}
		order = append(order, tool)
	}
	if len(order) == 0 {
		return fmt.Errorf("tools-in-order: at least one tool is required")
	}
	return w.check("sequence", comparator.SequenceExpectation{Order: order})
}

func (w *world) toolNeverCalled(name string) error {
	return w.checkSensitive("sequence", comparator.SequenceExpectation{Forbidden: []string{name}})
}

func (w *world) toolCalledAtMost(name string, n int) error {
	// "at most N" is an upper-bound COUNT assertion: on a partial forest it
	// undercounts, so a green verdict can be falsified by a late span — the same
	// property that makes its sibling toolNeverCalled sensitive (data-model:
	// absence/count/aggregate → sensitive). Route through checkSensitive so a
	// bounded target attaches the ingestion-window qualifier.
	return w.checkSensitive("retries", comparator.RetriesExpectation{Tool: name, Max: n})
}

func (w *world) tokensUnder(n int) error {
	return w.checkSensitive("budgets", comparator.BudgetExpectation{MaxTokens: &n})
}

func (w *world) costUnder(c float64) error {
	return w.checkSensitive("budgets", comparator.BudgetExpectation{MaxCostUSD: &c})
}

func (w *world) latencyUnder(ms int) error {
	d := time.Duration(ms) * time.Millisecond
	return w.checkSensitive("budgets", comparator.BudgetExpectation{MaxLatency: &d})
}

func (w *world) noErrorSpans() error {
	zero := 0
	return w.checkSensitive("budgets", comparator.BudgetExpectation{MaxErrors: &zero})
}

// parseSpanSpec maps the captured span-spec slot to a Quant (+1-based index for
// Nth). "" => QuantOne (bare). A trailing "call"/"span" word is ignored; leading
// words: the/first/last/<n>th/every/any.
//
//revive:disable:max-control-nesting baseline 2026-12-21: nesting deeper than 3; flatten, then delete this and the enable below
func parseSpanSpec(slot string) (comparator.Quant, int, error) {
	f := strings.Fields(slot)
	if n := len(f); n > 0 && (f[n-1] == "call" || f[n-1] == "span") {
		f = f[:n-1]
	}
	switch {
	case len(f) == 0:
		return comparator.QuantOne, 0, nil
	case f[0] == "every":
		return comparator.QuantEvery, 0, nil
	case f[0] == "any":
		return comparator.QuantAny, 0, nil
	case len(f) == 2 && f[0] == "the" && f[1] == "first":
		return comparator.QuantFirst, 0, nil
	case len(f) == 2 && f[0] == "the" && f[1] == "last":
		return comparator.QuantLast, 0, nil
	case len(f) == 2 && f[0] == "the":
		if mm := reSpanOrdinal.FindStringSubmatch(f[1]); mm != nil {
			n, err := strconv.Atoi(mm[1])
			if err != nil {
				return 0, 0, fmt.Errorf("steps: span ordinal %q: %w", f[1], err)
			}
			if n < 1 {
				return 0, 0, fmt.Errorf("span ordinal must be >= 1, got %q", f[1])
			}
			return comparator.QuantNth, n, nil
		}
	}
	return 0, 0, fmt.Errorf("unrecognized span selector %q", slot)
}

//revive:enable:max-control-nesting

// verbToMatcher maps a Gherkin matcher verb to a registered matcher name.
func verbToMatcher(verb string) (string, error) {
	switch verb {
	case "contains":
		return "contains", nil
	case "equals":
		return "exact", nil
	case "matches regex":
		return "regex", nil
	case "json-contains":
		return "json-subset", nil
	case "matches schema":
		return "schema", nil
	default:
		return "", fmt.Errorf("unknown result matcher verb %q", verb)
	}
}

// toolSpanSource builds a tool-convenience SpanSource (gen_ai.tool.name selector,
// gen_ai.tool.call.result attribute) from a parsed span-spec slot.
func toolSpanSource(slot, tool string) (*comparator.SpanSource, error) {
	q, idx, err := parseSpanSpec(slot)
	if err != nil {
		return nil, fmt.Errorf("result of tool %q: %w", tool, err)
	}
	return &comparator.SpanSource{
		Selector: comparator.Selector{{Key: genai.ToolName, Value: tool}},
		Attr:     genai.ToolResult,
		Quant:    q,
		Index:    idx,
	}, nil
}

func (w *world) resultToolValue(slot, tool, verb, want string) error {
	src, err := toolSpanSource(slot, tool)
	if err != nil {
		return err
	}
	matcher, err := verbToMatcher(verb)
	if err != nil {
		return err
	}
	return w.check("result", comparator.ResultExpectation{Matcher: matcher, Want: want, Source: src})
}

func (w *world) resultToolDoc(slot, tool, verb string, doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("result of tool %q %s: expected a docstring, got none", tool, verb)
	}
	src, err := toolSpanSource(slot, tool)
	if err != nil {
		return err
	}
	matcher, err := verbToMatcher(verb)
	if err != nil {
		return err
	}
	return w.check("result", comparator.ResultExpectation{Matcher: matcher, Want: doc.Content, Source: src})
}

// attrSpanSource builds a general SpanSource from a named attribute, a span-spec
// slot, and a raw k=v selector.
func attrSpanSource(attr, slot, selStr string) (*comparator.SpanSource, error) {
	q, idx, err := parseSpanSpec(slot)
	if err != nil {
		return nil, fmt.Errorf("attribute %q of span matching %q: %w", attr, selStr, err)
	}
	selr, err := comparator.ParseSelector(selStr)
	if err != nil {
		return nil, fmt.Errorf("parse result span selector %q: %w", selStr, err)
	}
	return &comparator.SpanSource{Selector: selr, Attr: attr, Quant: q, Index: idx}, nil
}

func (w *world) resultAttrValue(attr, slot, selStr, verb, want string) error {
	src, err := attrSpanSource(attr, slot, selStr)
	if err != nil {
		return err
	}
	matcher, err := verbToMatcher(verb)
	if err != nil {
		return err
	}
	return w.check("result", comparator.ResultExpectation{Matcher: matcher, Want: want, Source: src})
}

func (w *world) resultAttrDoc(attr, slot, selStr, verb string, doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("attribute %q of span matching %q %s: expected a docstring, got none", attr, selStr, verb)
	}
	src, err := attrSpanSource(attr, slot, selStr)
	if err != nil {
		return err
	}
	matcher, err := verbToMatcher(verb)
	if err != nil {
		return err
	}
	return w.check("result", comparator.ResultExpectation{Matcher: matcher, Want: doc.Content, Source: src})
}

func (w *world) resultContains(s string) error {
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "contains", Want: s})
}

func (w *world) resultEquals(s string) error {
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "exact", Want: s})
}

func (w *world) resultMatchesRegex(re string) error {
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "regex", Want: re})
}

// resultMeans routes the inline `the result means "..."` step through the result
// comparator's "semantic" matcher — identical path to contains/equals/regex. The
// matcher's own empty-want guard surfaces a blank meaning as a hard error (FR-013).
func (w *world) resultMeans(s string) error {
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "semantic", Want: s})
}

// resultMeansDoc routes the docstring `the result means:` step through the result
// comparator's "semantic" matcher.
func (w *world) resultMeansDoc(doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("the result means: expected a docstring meaning, got none")
	}
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "semantic", Want: doc.Content})
}

func (w *world) responseStatus(code int) error {
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "status", Want: fmt.Sprintf("%d", code)})
}

func (w *world) servicesInOrder(tbl *godog.Table) error {
	// Measured on godog v0.15.1: a step declaring a data table but carrying a DOCSTRING
	// reaches this handler with a typed-nil *godog.Table, and dereferencing tbl.Rows is
	// a panic in library code — forbidden by Constitution IV. StepArguments rejects that
	// step at scenario init, so this is the last line of defence rather than the first,
	// which is exactly how the nine docstring handlers already treat their own nil.
	if tbl == nil {
		return fmt.Errorf("services-in-order: expected a data table, got none")
	}
	var order []string
	for i, row := range tbl.Rows {
		if len(row.Cells) == 0 {
			return fmt.Errorf("services-in-order: table row %d has no cells", i)
		}
		svc := strings.TrimSpace(row.Cells[0].Value)
		if svc == "" {
			return fmt.Errorf("services-in-order: table row %d has empty service name", i)
		}
		order = append(order, svc)
	}
	if len(order) == 0 {
		return fmt.Errorf("services-in-order: at least one service is required")
	}
	return w.check("sequence", comparator.SequenceExpectation{Kind: "service", Order: order})
}

func (w *world) serviceNeverCalled(name string) error {
	return w.checkSensitive("sequence", comparator.SequenceExpectation{Kind: "service", Forbidden: []string{name}})
}

func (w *world) responseBodyJSONContains(doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("the response body json-contains: expected a docstring JSON subset, got none")
	}
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "json-subset", Want: doc.Content})
}

func (w *world) responseBodyMatchesSchema(doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("the response body matches schema: expected a docstring schema, got none")
	}
	return w.checkOutput("result", comparator.ResultExpectation{Matcher: "schema", Want: doc.Content})
}

func (w *world) runSatisfies(expr string) error {
	return w.checkRunCEL(expr)
}

func (w *world) runSatisfiesDoc(doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("the run satisfies: expected a docstring expression, got none")
	}
	return w.checkRunCEL(doc.Content)
}

// checkRunCEL judges the run by expr, which itself decides whether the trace is needed.
// Outside a chain the drive step already fetched it, so nothing is asked of expr and every
// error is the one checkExp gives.
func (w *world) checkRunCEL(expr string) error {
	needTrace := false
	if w.sess != nil {
		cel, err := chainCEL(w.eng)
		if err != nil {
			return err
		}
		if needTrace, err = cel.NeedsTrace(expr); err != nil {
			return fmt.Errorf("cel: %w", err) // as checkExp words it
		}
	}
	return w.checkExp("cel", comparator.CELExpectation{Expr: expr}, false, needTrace)
}

func (w *world) runsSatisfies(expr string) error {
	return w.checkRuns(expr)
}

func (w *world) runsSatisfiesDoc(doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("the runs satisfy: expected a docstring expression, got none")
	}
	return w.checkRuns(doc.Content)
}

func (w *world) checkRuns(expr string) error {
	if len(w.evs) == 0 {
		return fmt.Errorf("the runs satisfy: no runs driven; use a When ... step first")
	}
	if err := w.ensureTrace(); err != nil {
		return err
	}
	// The CEL-aggregate assertion is completeness-sensitive (it counts/rates across the
	// forest), so the engine attaches the bounded-contract qualifier here too.
	v, err := w.eng.Aggregate(w.ctx, w.target, "aggregate-cel", w.evs, comparator.AggregateCELExpectation{Expr: expr}, true)
	w.lastDetail = v.Detail
	w.recordQualifiers(v.Qualifiers)
	if err != nil {
		return fmt.Errorf("aggregate-cel: %w", err)
	}
	if !v.Pass {
		return fmt.Errorf("aggregate-cel failed: %s", strings.Join(v.Reasons, "; "))
	}
	return nil
}

// comparatorSatisfiedByDoc drives a caller-registered comparator by NAME from a
// feature file — the one generic row in the Extend group (feature 011).
//
// Every other Then handler picks its comparator and its expectation type at compile
// time. This one takes both from the scenario: the quoted capture names the
// comparator, and the docstring is handed to that comparator's own
// core.ExpectationParser to become whatever type it wants.
//
// It introduces no new resolution mechanism. Engine.Comparator is the same per-engine
// registry lookup every built-in step already goes through, and routing through
// checkExp (not Engine.Compare directly) is what keeps qualifier recording, judge-usage
// accounting and the @runs(n>1) guard identical to a built-in's — calling Compare here
// would silently drop all three.
//
// sensitive is always true: the step cannot know an arbitrary comparator's
// sensitivity, and the two errors are not symmetric. Over-qualifying adds a visible
// caveat; under-qualifying produces an unsound green, which is the exact property
// feature 008 exists to protect (spec 011 D3).
func (w *world) comparatorSatisfiedByDoc(name string, doc *godog.DocString) error {
	if doc == nil {
		return fmt.Errorf("the %q comparator is satisfied by: expected a docstring expectation, got none", name)
	}
	c, ok := w.eng.Comparator(name)
	if !ok {
		// Name the alternatives. The captured name is echoed with %q so an otherwise
		// invisible difference — a trailing space, a homoglyph — is visible rather than
		// presenting as a mysterious unknown name.
		return fmt.Errorf("comparator %q is not registered; registered comparators: %s",
			name, strings.Join(w.eng.Comparators(), ", "))
	}
	p, ok := c.(core.ExpectationParser)
	if !ok {
		return fmt.Errorf("comparator %q cannot be driven from Gherkin: it does not implement ExpectationParser", name)
	}
	// doc.Content is passed verbatim — never trimmed or normalized. Whitespace may be
	// significant to the comparator's own format.
	exp, err := p.ParseExpectation(doc.Content)
	if err != nil {
		return fmt.Errorf("comparator %q: parsing expectation: %w", name, err)
	}
	// A parser that claims success while returning nil is refused rather than trusted.
	// Forwarding the nil would let a comparator that tolerates nil return a passing
	// verdict for a step that asserted nothing (Constitution IV). This checks for nil
	// only — it never inspects the value's shape, which would require knowing the
	// expectation type and is exactly the coupling this seam removes. A zero-valued
	// but non-nil expectation is legitimate and passes through.
	//
	// It catches an UNTYPED nil only. A typed nil pointer is a non-nil interface and
	// reaches Compare, where it is the comparator's own type assertion and its own bug.
	if exp == nil {
		return fmt.Errorf("comparator %q: ParseExpectation returned a nil expectation with no error", name)
	}
	return w.checkExp(name, exp, true, true)
}

// parseShapeSelector wraps ParseSelector failures with which selector failed
// (role: "subject" or "parent") and the raw value, per the %w error-wrapping
// convention — so a malformed shape step reports actionable, consistent diagnostics.
func parseShapeSelector(role, raw string) (comparator.Selector, error) {
	sel, err := comparator.ParseSelector(raw)
	if err != nil {
		return nil, fmt.Errorf("parse shape %s selector %q: %w", role, raw, err)
	}
	return sel, nil
}

func (w *world) shapeExists(s string) error {
	sel, err := parseShapeSelector("subject", s)
	if err != nil {
		return err
	}
	return w.check("shape", comparator.ShapeExpectation{Kind: "exists", Subject: sel})
}

func (w *world) shapeAbsent(s string) error {
	sel, err := parseShapeSelector("subject", s)
	if err != nil {
		return err
	}
	return w.checkSensitive("shape", comparator.ShapeExpectation{Kind: "absent", Subject: sel})
}

func (w *world) shapeAtLeast(n int, s string) error {
	sel, err := parseShapeSelector("subject", s)
	if err != nil {
		return err
	}
	return w.check("shape", comparator.ShapeExpectation{Kind: "exists", Subject: sel, Count: &comparator.Count{Op: ">=", N: n}})
}

func (w *world) shapeExactly(n int, s string) error {
	sel, err := parseShapeSelector("subject", s)
	if err != nil {
		return err
	}
	return w.checkSensitive("shape", comparator.ShapeExpectation{Kind: "exists", Subject: sel, Count: &comparator.Count{Op: "==", N: n}})
}

func (w *world) shapeChildOf(child, parent string) error {
	cs, err := parseShapeSelector("subject", child)
	if err != nil {
		return err
	}
	ps, err := parseShapeSelector("parent", parent)
	if err != nil {
		return err
	}
	return w.check("shape", comparator.ShapeExpectation{Kind: "containment", Subject: cs, Parent: ps, Relation: "child"})
}

func (w *world) shapeDescendantOf(child, parent string) error {
	cs, err := parseShapeSelector("subject", child)
	if err != nil {
		return err
	}
	ps, err := parseShapeSelector("parent", parent)
	if err != nil {
		return err
	}
	return w.check("shape", comparator.ShapeExpectation{Kind: "containment", Subject: cs, Parent: ps, Relation: "descendant"})
}

func (w *world) shapeFanoutAtLeast(parent string, n int, child string) error {
	ps, err := parseShapeSelector("parent", parent)
	if err != nil {
		return err
	}
	cs, err := parseShapeSelector("subject", child)
	if err != nil {
		return err
	}
	return w.check("shape", comparator.ShapeExpectation{Kind: "fanout", Subject: cs, Parent: ps, Relation: "child", Count: &comparator.Count{Op: ">=", N: n}})
}

func (w *world) shapeFanoutExactly(parent string, n int, child string) error {
	ps, err := parseShapeSelector("parent", parent)
	if err != nil {
		return err
	}
	cs, err := parseShapeSelector("subject", child)
	if err != nil {
		return err
	}
	return w.checkSensitive("shape", comparator.ShapeExpectation{Kind: "fanout", Subject: cs, Parent: ps, Relation: "child", Count: &comparator.Count{Op: "==", N: n}})
}

func (w *world) matchesShape(name string) error {
	clauses, ok := w.eng.ShapePattern(name)
	if !ok {
		return fmt.Errorf("unknown shape pattern %q (no such pattern under the expectations dir)", name)
	}
	return w.check("shape", comparator.ShapePatternExpectation{Name: name, Clauses: clauses})
}

// precheckShapePatterns fails a scenario at init if it references a shape pattern that was
// not loaded — before the SUT is driven, mirroring precompileScenario for CEL (§7). It
// delegates to the collect-all ShapePatternFindings (shared with `mentat validate`) and
// surfaces the FIRST finding as the scenario-init error, so behaviour is unchanged.
func (w *world) precheckShapePatterns(steps []*messages.PickleStep) error {
	if fs := ShapePatternFindings(w.eng, steps, Source{}); len(fs) > 0 {
		return fmt.Errorf("scenario-init: %s", fs[0].Message)
	}
	return nil
}

// precompileScenario compiles every "the run satisfies" and "the runs satisfy"
// expression in the scenario before any step executes (§7). A syntax/type/unknown-var
// error fails the scenario at init, before the SUT is driven. It delegates to the
// collect-all CELFindings (shared with `mentat validate`) and surfaces the FIRST
// finding as the scenario-init error, so behaviour is unchanged.
func (w *world) precompileScenario(steps []*messages.PickleStep) error {
	if fs := CELFindings(w.eng, steps, Source{}); len(fs) > 0 {
		return fmt.Errorf("scenario-init: %s", fs[0].Message)
	}
	return nil
}

// satisfiesExpr extracts a CEL expression from a "the run satisfies" step, in
// either the inline quoted form or the trailing docstring.
func satisfiesExpr(st *messages.PickleStep) (string, bool) {
	if m := reSatisfiesInline.FindStringSubmatch(st.Text); m != nil {
		return m[1], true
	}
	if reSatisfiesDoc.MatchString(st.Text) && st.Argument != nil && st.Argument.DocString != nil {
		return st.Argument.DocString.Content, true
	}
	return "", false
}

// runsSatisfiesExpr extracts a CEL expression from a "the runs satisfy" step.
func runsSatisfiesExpr(st *messages.PickleStep) (string, bool) {
	if m := reRunsSatisfiesInline.FindStringSubmatch(st.Text); m != nil {
		return m[1], true
	}
	if reRunsSatisfiesDoc.MatchString(st.Text) && st.Argument != nil && st.Argument.DocString != nil {
		return st.Argument.DocString.Content, true
	}
	return "", false
}

// parseRunsTag reads @runs(N) / @runs(N,parallel). Absent -> (1, false, nil). A tag
// that begins "@runs(" but does not match the strict form is a hard error. It wraps
// the shared parseRunsTagRaw (precheck.go) — the same parser RunsTagFindings uses for
// collect-all validation — prefixing "scenario-init:" so the fail-fast error text is
// unchanged.
func parseRunsTag(tags []*messages.PickleTag) (int, bool, error) {
	n, parallel, _, msg := parseRunsTagRaw(tags)
	if msg != "" {
		return 0, false, fmt.Errorf("scenario-init: %s", msg)
	}
	return n, parallel, nil
}
