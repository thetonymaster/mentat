package core

//go:generate mockgen -source=core.go -destination=mocks/mock_core.go -package=mocks

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/thetonymaster/mentat/internal/trace"
)

// Output is the driver-captured boundary result of a run.
type Output struct {
	Stdout   string
	Stderr   string
	ExitCode int    // shell adapters
	Status   int    // http adapters (HTTP status)
	Body     []byte // http adapters
	Answer   string // extracted result (see ExtractAnswer)
}

// FailureKind classifies a harness-level run failure by which engine call failed
// (§6). It is the value of Evidence.FailureKind for a failed run.
const (
	FailureKindDriver  = "driver"  // driver invocation failed
	FailureKindResolve = "resolve" // trace resolution failed
)

// Evidence is everything a comparator may inspect about a single run.
type Evidence struct {
	RunID  string
	Trace  *trace.Trace
	Output Output
	// Failed marks a harness-level failure for this run (driver invocation or trace
	// resolution). A failed run carries no Trace. On a RESOLVE failure it still
	// RETAINS the real driver Output (the driver succeeded); on a DRIVER failure the
	// Output is zero. FailureKind is "" when not failed, else "driver" or "resolve"
	// (classified by which engine call failed, §6).
	Failed      bool
	FailureKind string
	// FailureMsg is the wrapped error text from the failing engine call; non-empty
	// iff Failed.
	FailureMsg string
}

type Verdict struct {
	Pass    bool
	Reasons []string
	// Qualifiers are completeness qualifiers the engine attaches to a verdict (never a
	// comparator, invariant #1) — e.g. the ingestion-window caveat a bounded request-
	// scoped run carries on a completeness-sensitive assertion. Reporters render them
	// verbatim on pass AND fail; empty when none apply.
	Qualifiers []string
	// Detail is the structured computed-vs-expected result of a canonical aggregate
	// (@runs) comparison. Non-nil only for that case; every other comparator leaves it nil.
	Detail *AggregateDetail
	// Judge is the summed judge-token ledger for this verdict — non-nil only when the
	// comparator actually issued judge calls (the semantic matcher sums it across its
	// best-of-N votes). A comparator that makes no judge call leaves it nil: absence
	// of usage is not zero usage (no fabricated zeros — judge-ledger contract, FR-006).
	Judge *JudgeUsage
}

// JudgeUsage is a summable ledger row of judge-model token consumption (US6). It is a
// value type: zero value is the additive identity, and rows sum field-wise (Model is
// the judge model id, required so the later cost step prices per-model via the pricing
// table). Calls is the number of judge calls the row accounts for (1 for a single call;
// N after summing N votes). Never fabricate a row for a call that did not happen.
//
// CostUsd is the derived cost in USD. It is 0 until priced at the render/budget
// boundary (report.Price / report.Budget) — the matcher and judge never set it,
// because pricing is not their concern (Constitution I). The json tags render the
// judge-ledger contract shape (calls/inputTokens/outputTokens/costUsd/model); the
// suite total omits model (left empty so `omitempty` drops the key).
type JudgeUsage struct {
	Calls        int     `json:"calls"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CostUsd      float64 `json:"costUsd"`
	Model        string  `json:"model,omitempty"`
}

// AggregateDetail is the structured result of a canonical aggregate comparison
// ("‹macro›(r, proj) ‹op› ‹const›"). PerRun is positionally aligned with the runs order;
// predicate macros (rate/count) contribute 1.0/0.0.
type AggregateDetail struct {
	Expr     string
	Macro    string
	Op       string
	Computed float64
	Expected float64
	PerRun   []float64
}

// Expectation is comparator-specific config; each comparator type-asserts its own.
type Expectation = any

type Comparator interface {
	Name() string
	Compare(ctx context.Context, ev Evidence, e Expectation) (Verdict, error)
}

// AggregateComparator asserts a property across the N Evidence values of a
// multi-run (@runs) scenario. It is a sibling of Comparator, not a replacement:
// the single-Evidence Comparator and every existing comparator are unchanged.
type AggregateComparator interface {
	Name() string
	Aggregate(ctx context.Context, evs []Evidence, e Expectation) (Verdict, error)
}

// ExpectationParser turns raw feature-file text into the comparator's own
// Expectation type. It is OPTIONAL and deliberately not part of Comparator:
// implementing it is what makes a comparator reachable from a .feature file by
// name, and a comparator that does not implement it keeps working exactly as
// before.
//
// It is discovered by type assertion at step time, never by registration.
//
// Mentat passes the docstring body verbatim and never inspects, trims or
// normalizes it — whitespace may be significant to the comparator's format. The
// returned value is handed to Compare unchanged; an error is wrapped and
// surfaced, never converted into a failing verdict.
//
// The method receives text only: no context, no target, no Evidence. Evidence is
// the single channel through which a comparator sees run data, and a parser able
// to reach run context would be a second, weaker one.
type ExpectationParser interface {
	ParseExpectation(text string) (Expectation, error)
}

// ContributedPhrase is one Gherkin sentence a comparator offers, plus the
// documentation the step reference needs to render it.
//
// It mirrors the internal stepDefs row field-for-field minus the handler, because
// the reference renderers consume that shape and a contributed row must render
// through the same path as a built-in — one view, not two.
//
// There is deliberately NO comparator-name field. The phrase is resolved THROUGH
// the comparator that declared it, so the binding is structural. A name field
// would be a second, forgeable statement of the same fact, and the first thing an
// author could get wrong.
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
type ContributedPhrase struct {
	// Pattern is the regexp the runner matches against. It must be anchored
	// (begin "^", end with an unescaped "$"): an unanchored pattern is the
	// realistic way to swallow a neighbouring step, and every built-in pattern is
	// already anchored, so the rule matches existing practice rather than imposing
	// a new one.
	Pattern string
	// Group is the reference section heading this phrase belongs under. Non-empty.
	Group string
	// Summary is a one-line description of what the step asserts. Non-empty.
	Summary string
	// Example is one valid Gherkin usage of the phrase. Non-empty.
	Example string
}

// PhraseContributor is the optional seam a comparator implements to declare the
// Gherkin sentences that invoke it, so a feature file can read in the comparator's
// own domain language instead of naming a registry key and handing it a payload.
//
// Like ExpectationParser it is OPTIONAL and discovered by TYPE ASSERTION, never by
// registration: a comparator that does not implement it keeps working exactly as
// before.
//
// It is consulted ONCE PER ENGINE BUILD, never per scenario — and that is enforced,
// not merely requested. Build walks the sealed registry once and keeps the phrases it
// is given; every later question about the engine's vocabulary is answered from that
// snapshot, so this method is never called again for the life of the engine. The step
// reference, static validation and suite registration therefore describe the same run.
//
// A comparator that keeps the slice it returned and mutates it afterwards has no
// effect on the built engine. That is enforced by the same capture: the engine copies
// each phrase into its own storage rather than retaining the caller's slice, so there
// is nothing left to reach. Declaring phrases from immutable state remains the sane
// thing to do, but correctness no longer depends on it.
type PhraseContributor interface {
	ContributedPhrases() []ContributedPhrase
}

// CaptureParser turns a contributed phrase's regex captures into the comparator's
// own Expectation. It is the SIBLING of ExpectationParser, which keeps its exact
// signature and role: one receives a docstring body, the other the captures of the
// sentence that matched.
//
// Widening ExpectationParser instead was rejected. It would break a public seam for
// zero capability gain — Mentat synthesizes the runner binding either way, so
// nothing forces the comparator-facing signature — and joining captures into one
// string is lossy at the delimiter, making [] and [""] indistinguishable. That is
// precisely the silent-corruption shape No Silent Fallbacks exists to prevent.
//
// Which seam serves a phrase is decided at engine build from the pattern's shape,
// never guessed at runtime:
//
//	captures   docstring   seam
//	no         yes         ExpectationParser (unchanged)
//	yes        no          CaptureParser
//	yes        yes         CaptureParser, docstring appended as the final capture
//	no         no          CaptureParser with an empty capture list (constant expectation)
//
// caps holds the pattern's capture groups in order, always exactly as many as the
// pattern declares — never truncated. A parser returning a nil Expectation with no
// error is REFUSED rather than trusted, because forwarding it would let a
// comparator that tolerates nil return a passing verdict for a step that asserted
// nothing.
//
// Like ExpectationParser it receives text only: no context, no Evidence. Evidence
// is the single channel through which a comparator sees run data.
type CaptureParser interface {
	ParseCaptures(caps []string) (Expectation, error)
}

// RunSpec is the driver input. The adapter applies RunID/Tags via its transport.
type RunSpec struct {
	Target  string
	Adapter string
	Command []string // shell adapter argv; http adapter parses --scenario from it
	Env     map[string]string
	Input   string // prompt / request body
	HTTP    HTTPSpec
	RunID   string
	Tags    map[string]string // test.run.id, test.scenario, test.case
	// KillGrace is the grace period between the polite termination signal and the
	// forceful kill of the SUT process tree, and the pipe WaitDelay (feature 003).
	// The engine resolves it from the target's run budget and passes it here so a
	// driver honours the lifecycle policy without importing config. Zero means the
	// driver applies no extra grace/WaitDelay (the pre-feature-003 behaviour).
	KillGrace time.Duration
	// Extract is the answer-extraction policy the driver applies to stdout (US8).
	// The zero value is ExtractWhole (TrimSpace), so a spec built without it keeps
	// today's behaviour byte-for-byte. Only the shell adapter consults it — an
	// http adapter's answer is its response body, not a stdout concept.
	Extract ExtractPolicy
}

// HTTPSpec is the http adapter's per-target request config (mirrors config.HTTP,
// kept in core so the driver has no dependency on the config layer).
type HTTPSpec struct {
	URL     string
	Method  string
	Headers map[string]string
}

// ModelRate is a per-model price in USD per million tokens (spec §4.1). Mirrors
// config.ModelRate, kept in core so the comparator layer never imports config.
type ModelRate struct {
	InputPerMTok  float64
	OutputPerMTok float64
}

// Pricing maps a gen_ai.request.model value to its rate. Used to derive cost
// from token counts when a span carries no emitted gen_ai.usage.cost_usd (§4.3).
type Pricing map[string]ModelRate

type RunResult struct {
	RunID string
	// PrimaryTraceID is reserved for a future traceparent complement (spec §5):
	// a clean primary trace id for when a SUT adopts an injected traceparent. It
	// is intentionally left unset under the baggage-only correlation path that
	// ships today — baggage tag-first correlation is the invariant (it survives
	// the SUT rooting its own trace, which traceparent alone cannot), and nothing
	// in correlate.Resolve consumes this field. A second correlator (the
	// traceparent complement) will populate it and add a fast-path in Resolve;
	// until that consumer exists, injecting it would be a feature with no reader
	// (YAGNI).
	PrimaryTraceID string
	Output         Output
}

type Driver interface {
	Run(ctx context.Context, spec RunSpec) (RunResult, error)
}

type TraceQuery struct {
	Tag   string // e.g. "test.run.id"
	Value string
}

type TraceRef struct{ TraceID string }

type StoreCaps struct{ StructuralQuery bool }

type TraceStore interface {
	// FetchPayload returns the store's raw payload bytes for a trace id — the
	// per-round change-detection signal of the stability poll (feature 004,
	// FR-002). Tempo: the exact /api/traces/{id} response body. Stores with no
	// wire payload (InMemStore, mocks): a deterministic canonical serialization
	// of the stored forest (content-identical ⇒ byte-identical). A store that
	// cannot produce payload bytes returns an error, never (nil, nil).
	FetchPayload(ctx context.Context, id string) ([]byte, error)
	// DecodePayload decodes payload bytes previously returned by FetchPayload
	// for the same id into a Trace forest. It must not fetch: the hashed bytes
	// and the decoded bytes are the same fetch (no partial-evidence window).
	DecodePayload(id string, payload []byte) (*trace.Trace, error)
	Query(ctx context.Context, q TraceQuery) ([]TraceRef, error)
	Caps() StoreCaps
}

// CompletenessContract states, per run, what "the trace is complete" means for a
// live resolution. The engine builds it from the target's adapter kind and its
// completeness config at drive time (data-model.md); comparators never see it. The
// known-complete replay path (ResolveComplete) carries no contract — a saved run is
// complete by definition — which is why this is not a field on that seam.
type CompletenessContract struct {
	// Kind is the target's completeness family, adapter-derived (never user-set):
	// "spawned" (shell/mcp — the SUT process exits, so its trace settles) or
	// "request" (http/grpc — a bounded request/response, no process boundary).
	Kind string
	// Mode is the completeness discipline: "settle" (default — conclude once the
	// settle window has elapsed and the feature-002 stability gate is satisfied) or
	// "strict" (conclude on an in-trace test.span.count sentinel) or "ledger"
	// (conclude once the run's messaging obligation ledger is closed and the 002
	// stability gate holds; Settle is always 0).
	Mode string
	// Settle is the minimum observation period, measured from drive-return, before a
	// settle-mode resolution may conclude. Kind-defaulted at config load (2s spawned /
	// 5s request); 0 is permitted (no minimum window).
	Settle time.Duration
}

// ResolveRequest is the live-resolution argument: the correlation tag value plus the
// per-run completeness contract the engine derived for it. The known-complete path
// (ResolveComplete) takes only a run id — no contract — so accidental live use of the
// complete mode is a compile-time impossibility (research R4).
type ResolveRequest struct {
	// RunID is the test.run.id correlation tag value (unchanged semantics).
	RunID string
	// Contract is the completeness barrier applied to this run's live resolution.
	Contract CompletenessContract
}

type Correlator interface {
	Inject(ctx context.Context, spec *RunSpec) (runID string)
	Resolve(ctx context.Context, store TraceStore, req ResolveRequest) (*trace.Trace, error)
	// ResolveComplete is the known-complete resolution mode for saved/historical
	// runs (feature 004, FR-004, audit C4): one tag query + one concurrent fetch
	// pass, no stability loop, no sleep. An absent trace is the same descriptive
	// not-found error as live mode. Live scenario resolution MUST NOT call it —
	// it is a separate seam method (not a flag) precisely so accidental live use
	// is a compile-time impossibility (research R4).
	ResolveComplete(ctx context.Context, store TraceStore, runID string) (*trace.Trace, error)
}

// Matcher is one strategy inside the result comparator. It reads the run's
// Output (selected by target for value matchers; Body/Status for structural
// matchers) and returns a Verdict. Matchers are stateless and registered as
// shared instances at the composition root.
type Matcher interface {
	Name() string
	Match(ctx context.Context, ev Evidence, want, target string) (Verdict, error)
}

// Judge renders a single semantic verdict over two strings. It is a seam: the
// default backend calls Claude, but it is swappable and gomock-able. It receives
// NO Evidence / TraceStore / Driver — only the candidate and the expected meaning.
type Judge interface {
	Judge(ctx context.Context, req JudgeRequest) (JudgeVerdict, error)
}

// JudgeRequest is the matter to be judged. Plain strings keep the Judge transport-
// and Evidence-free (Constitution I): the matcher extracts Candidate from
// Evidence.Output and Expected from the expectation.
type JudgeRequest struct {
	Candidate string // the run's result content (Evidence.Output.Answer)
	Expected  string // the author's expected meaning (from `the result means "..."`)
}

// JudgeVerdict is the structured answer — exactly match + reason (no confidence in v1).
type JudgeVerdict struct {
	Match  bool
	Reason string // human-readable rationale; flows into Verdict.Reasons on a fail (FR-008)
	// Usage is this single call's token ledger (Calls=1) with the judge model id,
	// captured from the backend response. The semantic matcher sums it across votes
	// into Verdict.Judge (US6). Zero value on non-metered/error paths.
	Usage JudgeUsage
}

// Extraction modes (US8, data-model "Answer extraction"). The zero value ("")
// is treated as ExtractWhole so a hand-built RunSpec and a target with no
// `extract` config keep today's TrimSpace behaviour byte-for-byte.
const (
	ExtractWhole   = "whole"   // trimmed full stdout (default; never fails)
	ExtractMarker  = "marker"  // text after the LAST occurrence of Marker, trimmed
	ExtractPattern = "pattern" // first capture group of the first Pattern match
)

// ExtractPolicy parameterizes ExtractAnswer (US8). It is a value type: the zero
// value (Mode == "") behaves as ExtractWhole. Marker is required for ExtractMarker;
// Pattern is a precompiled regexp with at least one capture group, required for
// ExtractPattern. The config layer compiles Pattern once at load and rides the
// compiled regexp here so extraction never recompiles per run.
type ExtractPolicy struct {
	Mode    string
	Marker  string
	Pattern *regexp.Regexp
}

// ExtractAnswer derives the run's answer from stdout under policy. The default
// (whole) mode never fails. A marker or pattern that cannot be resolved is a hard,
// descriptive error naming the offending marker/pattern — never a silent empty
// answer (Constitution IV): an unresolvable extraction is a run failure, not an
// empty-string success.
func ExtractAnswer(stdout string, policy ExtractPolicy) (string, error) {
	switch policy.Mode {
	case "", ExtractWhole:
		return strings.TrimSpace(stdout), nil
	case ExtractMarker:
		if policy.Marker == "" {
			return "", fmt.Errorf("extract: marker mode requires a non-empty marker")
		}
		idx := strings.LastIndex(stdout, policy.Marker)
		if idx < 0 {
			return "", fmt.Errorf("extract: marker %q not found in output", policy.Marker)
		}
		return strings.TrimSpace(stdout[idx+len(policy.Marker):]), nil
	case ExtractPattern:
		if policy.Pattern == nil {
			return "", fmt.Errorf("extract: pattern mode requires a compiled pattern")
		}
		m := policy.Pattern.FindStringSubmatch(stdout)
		if m == nil {
			return "", fmt.Errorf("extract: pattern \"%s\" found no match in output", policy.Pattern.String())
		}
		if len(m) < 2 {
			return "", fmt.Errorf("extract: pattern \"%s\" has no capture group", policy.Pattern.String())
		}
		return m[1], nil
	default:
		return "", fmt.Errorf("extract: unknown mode %q (want %q, %q, or %q)", policy.Mode, ExtractWhole, ExtractMarker, ExtractPattern)
	}
}

// RunReport, ScenarioResult, RunRecord and Reporter moved to internal/result in feature
// 010 (D5). They are what a run PRODUCES, not part of the driver/comparator contract
// vocabulary this package holds — and, decisively, the Reporter seam's parameter type
// must be nameable from the facade, which means it has to live in a package the facade
// can alias without an import cycle. RunReport was renamed Results there: the facade's
// separate, lossy Results struct and this one are a single type now, so a custom reporter
// and a built-in one render from exactly the same input.
