package steps

import (
	"errors"
	"fmt"
	"regexp"
	"slices"

	messages "github.com/cucumber/messages/go/v21"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/engine"
)

// ChainCEL is what the chain steps need from the cel comparator beyond Compare.
type ChainCEL interface {
	// NeedsTrace reports whether expr reads anything computed from the trace.
	NeedsTrace(expr string) (bool, error)
	// CompilePoll reports why expr cannot be the condition of a poll, or nil.
	CompilePoll(expr string) error
	// CompileCapture reports why expr cannot be used to save a value, or nil.
	CompileCapture(expr string) error
	// Capture evaluates expr over a response and returns the value as text.
	Capture(expr string, out core.Output) (string, error)
}

// celLookup is what chainCEL found. It is a concrete type because the lint gate (ireturn)
// does not allow a function to return a ChainCEL; use it as one.
type celLookup struct{ ChainCEL }

// chainCEL returns eng's cel comparator as a ChainCEL. The comparator is a built-in that
// cannot be replaced, so a failure here is a broken invariant, never a reason to skip.
func chainCEL(eng PrecheckEngine) (celLookup, error) {
	c, _ := eng.Comparator("cel")
	cel, ok := c.(ChainCEL)
	if !ok {
		return celLookup{}, errors.New("chain pre-check: cel comparator does not implement ChainCEL")
	}
	return celLookup{cel}, nil
}

// The chain steps whose text the rules read. Each is a copy of the pattern of its stepDefs
// row, and TestChainPatternsArePinnedToTheirStepDefsRows keeps the two the same.
var (
	reSend    = regexp.MustCompile(`^I send (GET|POST|PUT|PATCH|DELETE) "([^"]+)"$`)
	reSendDoc = regexp.MustCompile(`^I send (GET|POST|PUT|PATCH|DELETE) "([^"]+)" with body:$`)
	rePoll    = regexp.MustCompile(`^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$`)
	reHeader  = regexp.MustCompile(`^the next request has header "([^"]+)" set to "([^"]*)"$`)
	reStatus  = regexp.MustCompile(`^the next response has status (\d{3})$`)
	reSave    = regexp.MustCompile(`^I save "([A-Za-z_][A-Za-z0-9_]*)" from (.+)$`)
)

// chainGroup is the group of the chain rows in stepDefs. A scenario with a step of this
// group is a chain scenario.
const chainGroup = "Chain"

// boundStep is a step together with the definition it binds to.
type boundStep struct {
	*messages.PickleStep

	// def is a zero stepDef for a contributed phrase, which has no row in the table: an
	// assertion that reads the trace, like the zero values of its fields say.
	def stepDef
	// unknown marks a step that no definition matches, or several. StepBindingFindings
	// reports it, and the rules here never conclude anything from it.
	unknown bool
}

func bindSteps(pats StepPatterns, steps []*messages.PickleStep) []boundStep {
	defs := make(map[string]stepDef, len(stepDefs))
	for _, sd := range stepDefs {
		defs[sd.pattern] = sd
	}
	out := make([]boundStep, 0, len(steps))
	for _, st := range steps {
		b := boundStep{PickleStep: st}
		if matched := pats.matching(st.Text); len(matched) == 1 {
			b.def = defs[matched[0]]
		} else {
			b.unknown = true
		}
		out = append(out, b)
	}
	return out
}

func (b boundStep) isChain() bool { return b.def.group == chainGroup }

// drives reports whether the step sends something to the target.
func (b boundStep) drives() bool { return b.def.effect == effectDrive }

// pollCondition returns the condition of a poll step.
func (b boundStep) pollCondition() (string, bool) {
	m := rePoll.FindStringSubmatch(b.Text)
	if b.unknown || m == nil {
		return "", false
	}
	return m[5], true
}

// target returns the target that a target step selects.
func (b boundStep) target() (string, bool) {
	m := reTarget.FindStringSubmatch(b.Text)
	if b.unknown || m == nil {
		return "", false
	}
	return m[1], true
}

// readsTrace reports whether the step is an assertion that makes a chain fetch its trace.
// An expression that is missing or does not compile answers false: other checks report it,
// and what it was meant to read is not known.
func (b boundStep) readsTrace(cel ChainCEL) bool {
	switch {
	case b.unknown || b.def.effect != effectAssert || b.def.outputOnly:
		return false
	case b.def.pattern == reSatisfiesInline.String() || b.def.pattern == reSatisfiesDoc.String():
		expr, ok := satisfiesExpr(b.PickleStep)
		if !ok {
			return false
		}
		needs, err := cel.NeedsTrace(expr)
		return err == nil && needs
	}
	return true
}

// finding locates a finding of class at b. Its message starts with the class, because the
// message is all that a failed run shows, and never holds a header value.
func (b boundStep) finding(src Source, class, format string, args ...any) Finding {
	return stepFinding(src, b.PickleStep, class,
		fmt.Sprintf("%s: step %q: ", class, redactHeaderValue(b.Text))+fmt.Sprintf(format, args...))
}

// ChainFindings reports the mistakes that make a scenario impossible to run as one HTTP
// chain, before any request is sent. steps must be ONE scenario's pickle steps, in order,
// Background steps included. The existing steps that a base_url target refuses are reported
// for every scenario; the other rules apply only to one with a chain step.
//
// targets is nil when the config is not available, and then the rules that need it are
// skipped.
func ChainFindings(pats StepPatterns, tags []*messages.PickleTag, steps []*messages.PickleStep, src Source, targets map[string]engine.TargetMode, cel ChainCEL) []Finding {
	bound := bindSteps(pats, steps)
	if !slices.ContainsFunc(bound, boundStep.isChain) {
		return legacyStepFindings(bound, src, targets)
	}
	return slices.Concat(
		chainRunsFindings(tags, src),
		chainTargetFindings(bound, src, targets),
		chainOrderFindings(bound, src, cel),
		savedValueFindings(bound, src, cel),
		setupFindings(bound, src),
	)
}

// legacyStepFindings reports the existing drive steps of a scenario without chain steps
// whose target only takes chains. In a chain scenario such a step is chain-mixed-steps.
func legacyStepFindings(steps []boundStep, src Source, targets map[string]engine.TargetMode) []Finding {
	var out []Finding
	current := ""
	for _, st := range steps {
		if name, ok := st.target(); ok {
			current = name
		}
		if st.drives() && targets[current].HasBaseURL {
			out = append(out, st.finding(src, "legacy-step-on-base-url",
				`target %q uses http.base_url; use "I send METHOD \"/path\"" instead`, current))
		}
	}
	return out
}

// chainRunsFindings reports a chain that @runs repeats. A malformed tag has a finding of
// its own (RunsTagFindings).
func chainRunsFindings(tags []*messages.PickleTag, src Source) []Finding {
	n, _, tag, msg := parseRunsTagRaw(tags)
	if msg != "" || n <= 1 {
		return nil
	}
	return []Finding{{
		File: src.File, Line: src.tagLine(tag.AstNodeId), Class: "chain-runs",
		Message: fmt.Sprintf("chain-runs: @runs(%d): chain scenarios run once; remove the tag or set @runs(1)", n),
	}}
}

// reasonNotConfigured ends the chain-target message for a target that does not exist.
const reasonNotConfigured = "is not configured"

// chainTargetFindings checks that the scenario has one target step, ahead of its chain
// steps, and that the target can take a chain.
func chainTargetFindings(steps []boundStep, src Source, targets map[string]engine.TargetMode) []Finding {
	var out []Finding
	first := slices.IndexFunc(steps, boundStep.isChain)
	isTarget := func(st boundStep) bool { _, ok := st.target(); return ok }
	if !slices.ContainsFunc(steps[:first], func(st boundStep) bool { return st.unknown || isTarget(st) }) {
		out = append(out, steps[first].finding(src, "chain-target", "no target step before the first chain step"))
	}
	at := slices.IndexFunc(steps, isTarget)
	if at < 0 {
		return out
	}
	extra := false
	for _, st := range steps[at+1:] {
		if isTarget(st) {
			extra = true
			out = append(out, st.finding(src, "chain-target", "more than one target step"))
		}
	}
	// With several target steps, or a late one, which target the chain means is not known.
	if targets == nil || extra || at > first {
		return out
	}
	name, _ := steps[at].target()
	if reason := chainTargetProblem(name, targets); reason != "" {
		out = append(out, steps[at].finding(src, "chain-target", "target %q %s", name, reason))
	}
	return out
}

// chainTargetProblem returns why the target cannot take a chain, or "".
func chainTargetProblem(name string, targets map[string]engine.TargetMode) string {
	mode, ok := targets[name]
	switch {
	case !ok:
		return reasonNotConfigured
	case mode.Adapter != "http":
		return fmt.Sprintf("has adapter %q, not http", mode.Adapter)
	case !mode.HasBaseURL:
		return "has no http.base_url"
	case mode.Strict:
		return "is in strict completeness mode"
	}
	return ""
}

// chainOrderFindings walks the scenario as the runner would. The trace is fetched by the
// first assertion that reads it, so a request must come before that assertion and none may
// follow it. A poll is a request like the others, except that it leaves nothing in the trace.
func chainOrderFindings(steps []boundStep, src Source, cel ChainCEL) []Finding {
	var out []Finding
	var reader *boundStep // the first assertion that read a trace
	driven, traced, unsure := false, false, false
	for i, st := range steps {
		switch {
		case st.unknown:
			unsure = true // it may be the send that a later assertion needs
		case st.drives() && !st.isChain():
			driven, traced = true, true
			out = append(out, st.finding(src, "chain-mixed-steps", "%v", errMixedDrive))
		case st.drives():
			_, polls := st.pollCondition()
			driven, traced = true, traced || !polls
			if reader != nil {
				out = append(out, st.finding(src, "drive-after-trace",
					"sends a request after step %q read the trace", redactHeaderValue(reader.Text)))
			}
		case st.readsTrace(cel):
			if driven && reader == nil {
				reader = &steps[i]
			}
			if !traced && !unsure {
				out = append(out, st.finding(src, "trace-without-traced-call",
					`reads the trace, but no earlier "I send" step made a traced call`))
			}
		}
	}
	return out
}

// template is a part of a request that takes placeholders.
type template struct{ part, text string }

// templates returns the parts of a request that the step gives.
func (b boundStep) templates() []template {
	if b.unknown || !b.isChain() {
		return nil
	}
	if m := reHeader.FindStringSubmatch(b.Text); m != nil {
		return []template{{partHeader, m[2]}}
	}
	for _, re := range []*regexp.Regexp{reSend, reSendDoc, rePoll} {
		m := re.FindStringSubmatch(b.Text)
		if m == nil {
			continue
		}
		out := []template{{partPath, m[2]}}
		if b.Argument != nil && b.Argument.DocString != nil {
			out = append(out, template{partBody, b.Argument.DocString.Content})
		}
		return out
	}
	return nil
}

// save returns the name that an `I save` step defines and its expression.
func (b boundStep) save() (name, expr string, ok bool) {
	m := reSave.FindStringSubmatch(b.Text)
	if b.unknown || m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// savedValueFindings checks the steps that save values, the requests that use them, and the
// expressions of both. An expression is CEL, so it is not scanned for placeholders. One that
// is refused still defines its name: the uses of it are not further mistakes.
func savedValueFindings(steps []boundStep, src Source, cel ChainCEL) []Finding {
	var out []Finding
	saved := map[string]bool{}
	unsure := false
	for _, st := range steps {
		if st.unknown {
			unsure = true // it may be the step that saves a later name
			continue
		}
		if name, expr, ok := st.save(); ok {
			saved[name] = true
			if err := cel.CompileCapture(expr); err != nil {
				out = append(out, st.finding(src, "bad-cel", "%v", err))
			}
			continue
		}
		for _, tpl := range st.templates() {
			out = append(out, placeholderFindings(st, src, tpl, func(name string) bool { return saved[name] || unsure })...)
		}
		if cond, ok := st.pollCondition(); ok {
			if err := cel.CompilePoll(cond); err != nil {
				out = append(out, st.finding(src, "bad-cel", "%v", err))
			}
		}
	}
	return out
}

func placeholderFindings(st boundStep, src Source, tpl template, defined func(string) bool) []Finding {
	var out []Finding
	for _, p := range placeholders(tpl.text) {
		switch {
		case p.name == "":
			out = append(out, st.finding(src, "bad-placeholder", "%s", p.malformed(tpl.part, tpl.text)))
		case !defined(p.name):
			out = append(out, st.finding(src, "undefined-var", `uses {{%s}} before any "I save" step defines it`, p.name))
		}
	}
	return out
}

// setupFindings reports the setup steps that no request consumes, and a declared status that
// a poll would. Only other setup steps may stand between the two.
func setupFindings(steps []boundStep, src Source) []Finding {
	const unusedSetup = `no "I send" or "I poll" step follows it`
	var out []Finding
	for i, st := range steps {
		if !st.isChain() || st.def.effect != effectSetup {
			continue
		}
		next := slices.IndexFunc(steps[i:], func(s boundStep) bool { return s.unknown || s.def.effect != effectSetup })
		if next < 0 {
			out = append(out, st.finding(src, "unused-request-setup", unusedSetup))
			continue
		}
		consumer := steps[i+next]
		_, polls := consumer.pollCondition()
		switch {
		case consumer.unknown: // it may be the send
		case !consumer.isChain() || !consumer.drives():
			out = append(out, st.finding(src, "unused-request-setup", unusedSetup))
		case polls && reStatus.MatchString(st.Text):
			out = append(out, st.finding(src, "status-on-poll", "%v", errStatusOnPoll))
		}
	}
	return out
}

// precheckChain fails a scenario before its first step on the first of its ChainFindings.
func precheckChain(eng PrecheckEngine, pats StepPatterns, targets map[string]engine.TargetMode, scenario *messages.Pickle) error {
	cel, err := chainCEL(eng)
	if err != nil {
		return fmt.Errorf("scenario-init: %w", err)
	}
	if fs := ChainFindings(pats, scenario.Tags, scenario.Steps, Source{}, targets, cel); len(fs) > 0 {
		return fmt.Errorf("scenario-init: %s", fs[0].Message)
	}
	return nil
}
