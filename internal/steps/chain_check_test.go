package steps

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	gherkin "github.com/cucumber/gherkin/go/v26"
	messages "github.com/cucumber/messages/go/v21"
	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/engine"
)

// oneComparatorEngine registers c, whatever its type, as "cel".
type oneComparatorEngine struct {
	emptyPrecheckEngine
	c core.Comparator
}

func (e oneComparatorEngine) Comparator(name string) (core.Comparator, bool) {
	return e.c, name == "cel"
}

func TestChainCEL(t *testing.T) {
	t.Parallel()
	const wantErr = "chain pre-check: cel comparator does not implement ChainCEL"
	tests := []struct {
		name    string
		eng     PrecheckEngine
		wantErr string
	}{
		{name: "the built-in comparator", eng: stubPrecheckEngine{}},
		{name: "no cel comparator", eng: emptyPrecheckEngine{}, wantErr: wantErr},
		{
			name: "a comparator without NeedsTrace", wantErr: wantErr,
			eng: oneComparatorEngine{c: mocks.NewMockComparator(gomock.NewController(t))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cel, err := chainCEL(tt.eng)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr || cel.ChainCEL != nil {
					t.Fatalf("chainCEL = %v, %v; want the error %q", cel, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("chainCEL: %v", err)
			}
			if needs, err := cel.NeedsTrace("tokens < 10"); err != nil || !needs {
				t.Errorf("NeedsTrace = %v, %v; want true", needs, err)
			}
		})
	}
}

// chainModes are the targets of the pre-check tests: "api" takes chains, the others do not.
func chainModes() map[string]engine.TargetMode {
	return map[string]engine.TargetMode{
		"api":    {Adapter: "http", HasBaseURL: true},
		"web":    {Adapter: "http"},
		"bot":    {Adapter: "shell"},
		"strict": {Adapter: "http", HasBaseURL: true, Strict: true},
	}
}

// onePickle parses a feature with a single scenario. The Source knows the lines.
func onePickle(t *testing.T, feature string) (*messages.Pickle, Source) {
	t.Helper()
	gen := newIDGen()
	doc, err := gherkin.ParseGherkinDocument(strings.NewReader(feature), gen)
	if err != nil {
		t.Fatalf("parse feature: %v", err)
	}
	lines := lineMap(doc)
	pks := gherkin.Pickles(*doc, "f.feature", gen)
	if len(pks) != 1 {
		t.Fatalf("got %d scenarios, want 1", len(pks))
	}
	return pks[0], Source{File: "f.feature", Line: func(id string) int { return lines[id] }}
}

func TestChainFindings(t *testing.T) {
	t.Parallel()
	const (
		given    = `Given the service target "api"`
		send     = `When I send GET "/a"`
		sendDoc  = "When I send POST \"/b\" with body:\n\"\"\"\n{}\n\"\"\""
		legacy   = `When I run scenario "x"`
		body     = "When I send the request with body:\n\"\"\"\n{}\n\"\"\""
		fixture  = `When I send the request with body fixture "b.json"`
		header   = `Given the next request has header "Authorization" set to "s3cret"`
		status   = `Given the next response has status 201`
		noErrors = `Then no span has status "ERROR"`
		is200    = `Then the response status is 200`
		phrase   = `Then the revenue floor is 4 USD`
		unbound  = `When I do something unknown`
		saveID   = `And I save "id" from body.id`
		poll     = `When I poll GET "/p" every 1s within 9s until status == 200`

		redacted = `"the next request has header \"Authorization\" set to \"<redacted>\""`
		sendQ    = `"I send GET \"/a\""`
		pollQ    = `"I poll GET \"/p\" every 1s within 9s until status == 200"`
		noErrQ   = `"no span has status \"ERROR\""`
	)
	satisfies := func(expr string) string { return `Then the run satisfies "` + expr + `"` }
	satisfiesDoc := func(expr string) string { return "Then the run satisfies:\n\"\"\"\n" + expr + "\n\"\"\"" }
	tests := []struct {
		name  string
		tag   string   // line 2
		steps []string // the first one is on line 4
		// noConfig runs the check without target modes, as after a config that failed to load.
		noConfig bool
		want     []string // "<line> <message>"
	}{
		{name: "valid chain", steps: []string{given, status, header, send, is200, satisfies("status == 200"), sendDoc, noErrors, phrase, is200}},
		{name: "valid chain without config", steps: []string{given, header, send, noErrors}, noConfig: true},
		{name: "valid scenario without chain steps", tag: "@runs(3)", steps: []string{`Given the service target "web"`, body, noErrors}},

		{name: "valid chain with polls", steps: []string{given, header, poll, saveID, is200, `When I send GET "/a/{{id}}"`, `When I poll GET "/a/{{id}}" every 1s within 9s until body.m == "{{ready}}"`, noErrors}},

		// chain-target
		{name: "no target before a poll", steps: []string{poll}, want: []string{`4 chain-target: step ` + pollQ + `: no target step before the first chain step`}},
		{name: "no target", steps: []string{send, sendDoc}, want: []string{`4 chain-target: step ` + sendQ + `: no target step before the first chain step`}},
		{name: "no target, setup step first", steps: []string{header, send}, want: []string{`4 chain-target: step ` + redacted + `: no target step before the first chain step`}},
		{name: "target after the first chain step", steps: []string{send, given}, want: []string{`4 chain-target: step ` + sendQ + `: no target step before the first chain step`}},
		{name: "no target without config", steps: []string{send}, noConfig: true, want: []string{`4 chain-target: step ` + sendQ + `: no target step before the first chain step`}},
		{
			name: "more than one target", steps: []string{given, `Given the agent target "web"`, send, given},
			want: []string{
				`5 chain-target: step "the agent target \"web\"": more than one target step`,
				`7 chain-target: step "the service target \"api\"": more than one target step`,
			},
		},
		{name: "unknown target", steps: []string{`Given the service target "nope"`, send}, want: []string{`4 chain-target: step "the service target \"nope\"": target "nope" is not configured`}},
		{name: "shell target", steps: []string{`Given the service target "bot"`, send}, want: []string{`4 chain-target: step "the service target \"bot\"": target "bot" has adapter "shell", not http`}},
		{name: "target without base_url", steps: []string{`Given the service target "web"`, send}, want: []string{`4 chain-target: step "the service target \"web\"": target "web" has no http.base_url`}},
		{name: "strict target", steps: []string{`Given the service target "strict"`, send}, want: []string{`4 chain-target: step "the service target \"strict\"": target "strict" is in strict completeness mode`}},
		{name: "unusable target without config", steps: []string{`Given the service target "bot"`, send}, noConfig: true},
		{name: "an unbound step may be the target step", steps: []string{`Given the servce target "api"`, send}},

		// legacy-step-on-base-url
		{
			name: "existing steps on a base_url target", steps: []string{given, body, fixture, legacy},
			want: []string{
				`5 legacy-step-on-base-url: step "I send the request with body:": target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`,
				`9 legacy-step-on-base-url: step "I send the request with body fixture \"b.json\"": target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`,
				`10 legacy-step-on-base-url: step "I run scenario \"x\"": target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`,
			},
		},
		{
			name: "the latest target decides", steps: []string{`Given the service target "web"`, body, given, fixture},
			want: []string{`10 legacy-step-on-base-url: step "I send the request with body fixture \"b.json\"": target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`},
		},
		{name: "existing step on a base_url target without config", steps: []string{given, body}, noConfig: true},

		// chain-mixed-steps
		{
			name: "existing steps in a chain", steps: []string{given, legacy, send, body},
			want: []string{
				`5 chain-mixed-steps: step "I run scenario \"x\"": an existing drive step cannot share a scenario with chain steps`,
				`7 chain-mixed-steps: step "I send the request with body:": an existing drive step cannot share a scenario with chain steps`,
			},
		},

		// chain-runs
		{name: "several runs", tag: "@runs(3)", steps: []string{given, send}, want: []string{`2 chain-runs: @runs(3): chain scenarios run once; remove the tag or set @runs(1)`}},
		{name: "one run", tag: "@runs(1)", steps: []string{given, send}},
		{name: "malformed @runs is another check's finding", tag: "@runs(x)", steps: []string{given, send}},

		// drive-after-trace
		{
			name: "sends after a trace assertion", steps: []string{given, send, noErrors, send, phrase, sendDoc},
			want: []string{
				`7 drive-after-trace: step ` + sendQ + `: sends a request after step ` + noErrQ + ` read the trace`,
				`9 drive-after-trace: step "I send POST \"/b\" with body:": sends a request after step ` + noErrQ + ` read the trace`,
			},
		},
		{
			name: "send after a contributed phrase", steps: []string{given, send, phrase, send},
			want: []string{`7 drive-after-trace: step ` + sendQ + `: sends a request after step "the revenue floor is 4 USD" read the trace`},
		},
		{
			name: "send after an expression that reads the trace", steps: []string{given, send, satisfies("errors == 0"), send},
			want: []string{`7 drive-after-trace: step ` + sendQ + `: sends a request after step "the run satisfies \"errors == 0\"" read the trace`},
		},
		{
			name: "send after a docstring expression that reads the trace", steps: []string{given, send, satisfiesDoc("errors == 0"), send},
			want: []string{`10 drive-after-trace: step ` + sendQ + `: sends a request after step "the run satisfies:" read the trace`},
		},
		{
			name: "send after the runs satisfy", steps: []string{given, send, `Then the runs satisfy "true"`, send},
			want: []string{`7 drive-after-trace: step ` + sendQ + `: sends a request after step "the runs satisfy \"true\"" read the trace`},
		},
		{
			name: "poll after a trace assertion", steps: []string{given, send, noErrors, poll},
			want: []string{`7 drive-after-trace: step ` + pollQ + `: sends a request after step ` + noErrQ + ` read the trace`},
		},
		{name: "send after expressions that read the response", steps: []string{given, send, satisfies("status == 200"), satisfiesDoc("status == 200"), send}},
		{name: "send after an expression that does not compile", steps: []string{given, send, satisfies("errors =="), send}},
		{name: "send after an expression without its docstring", steps: []string{given, send, "Then the run satisfies:", send}},

		// trace-without-traced-call
		{
			name: "trace assertion before the first send", steps: []string{given, noErrors, send},
			want: []string{`5 trace-without-traced-call: step ` + noErrQ + `: reads the trace, but no earlier "I send" step made a traced call`},
		},
		{
			name: "trace assertion after polls only", steps: []string{given, poll, poll, noErrors, send, satisfies("errors == 0")},
			want: []string{
				`7 trace-without-traced-call: step ` + noErrQ + `: reads the trace, but no earlier "I send" step made a traced call`,
				`8 drive-after-trace: step ` + sendQ + `: sends a request after step ` + noErrQ + ` read the trace`,
			},
		},
		{name: "an unbound step after a poll may be the send", steps: []string{given, poll, unbound, noErrors}},
		{name: "response checks after polls only", steps: []string{given, poll, is200, satisfies("status == 200")}},
		{name: "response check before the first send is another check's finding", steps: []string{given, is200, send}},
		{name: "an unbound step may be the send", steps: []string{given, header, unbound, noErrors, send}},

		// unused-request-setup
		{
			name: "setup steps without a send", steps: []string{given, send, header, status},
			want: []string{
				`6 unused-request-setup: step ` + redacted + `: no "I send" or "I poll" step follows it`,
				`7 unused-request-setup: step "the next response has status 201": no "I send" or "I poll" step follows it`,
			},
		},
		{
			name: "setup step before an assertion", steps: []string{given, send, header, is200, send},
			want: []string{`6 unused-request-setup: step ` + redacted + `: no "I send" or "I poll" step follows it`},
		},
		{
			name: "setup step before an existing drive step", steps: []string{given, header, body},
			want: []string{
				`6 chain-mixed-steps: step "I send the request with body:": an existing drive step cannot share a scenario with chain steps`,
				`5 unused-request-setup: step ` + redacted + `: no "I send" or "I poll" step follows it`,
			},
		},

		// status-on-poll
		{
			name: "status step before a poll", steps: []string{given, status, header, poll, header, status, poll, status, send},
			want: []string{
				`5 status-on-poll: step "the next response has status 201": a poll does not take a declared status; put the expected status in its condition`,
				`9 status-on-poll: step "the next response has status 201": a poll does not take a declared status; put the expected status in its condition`,
			},
		},
		{name: "status step before a step that may not be a poll", steps: []string{given, status, unbound, poll}},

		// undefined-var
		{
			name: "names used after they are saved",
			steps: []string{
				given, send, saveID, `When I send GET "/a/{{id}}?b={{id}}"`,
				`Given the next request has header "X-Key" set to "k {{id}}"`, "When I send POST \"/b\" with body:\n\"\"\"\n{\"id\":{{id}}}\n\"\"\"",
			},
		},
		{
			name: "names that no step saves",
			steps: []string{
				given, `When I send GET "/a/{{id}}?b={{q}}"`, `Given the next request has header "Authorization" set to "s3cret {{key}}"`,
				"When I send POST \"/b\" with body:\n\"\"\"\n{\"n\":\n{{n}}}\n\"\"\"",
			},
			want: []string{
				`5 undefined-var: step "I send GET \"/a/{{id}}?b={{q}}\"": uses {{id}} before any "I save" step defines it`,
				`5 undefined-var: step "I send GET \"/a/{{id}}?b={{q}}\"": uses {{q}} before any "I save" step defines it`,
				`6 undefined-var: step ` + redacted + `: uses {{key}} before any "I save" step defines it`,
				`7 undefined-var: step "I send POST \"/b\" with body:": uses {{n}} before any "I save" step defines it`,
			},
		},
		{
			name: "a name saved too late", steps: []string{given, send, `When I send GET "/a/{{id}}"`, saveID, `When I send GET "/a/{{id}}"`},
			want: []string{`6 undefined-var: step "I send GET \"/a/{{id}}\"": uses {{id}} before any "I save" step defines it`},
		},
		{
			name: "names are case-sensitive", steps: []string{given, send, `And I save "orderId" from body.id`, `When I send GET "/a/{{orderid}}"`},
			want: []string{`7 undefined-var: step "I send GET \"/a/{{orderid}}\"": uses {{orderid}} before any "I save" step defines it`},
		},
		{
			name: "names and placeholders of a poll path", steps: []string{given, `When I poll GET "/a/{{id}}/{{x" every 1s within 9s until body.m == "{{ready}}" && "{{" != "}}"`},
			want: []string{
				`5 undefined-var: step "I poll GET \"/a/{{id}}/{{x\" every 1s within 9s until body.m == \"{{ready}}\" && \"{{\" != \"}}\"": uses {{id}} before any "I save" step defines it`,
				`5 bad-placeholder: step "I poll GET \"/a/{{id}}/{{x\" every 1s within 9s until body.m == \"{{ready}}\" && \"{{\" != \"}}\"": "{{x" does not start a {{name}} placeholder`,
			},
		},
		{name: "an unbound step may be the save", steps: []string{given, send, `And I save "id" form body.id`, `When I send GET "/a/{{id}}"`}},
		{name: "assertions and expressions are not scanned", steps: []string{given, send, `Then the result contains "{{nope}}"`, `And I save "a" from body["{{nope}}"]`, satisfies("answer == '{{'")}},
		{name: "scenario without chain steps is not scanned", steps: []string{`Given the service target "web"`, "When I send the request with body:\n\"\"\"\n{{nope}} {{\n\"\"\"", noErrors}},

		// bad-placeholder
		{
			name: "malformed placeholders",
			steps: []string{
				given, `When I send GET "/a/{{id"`, `Given the next request has header "Authorization" set to "{{s3cret"`,
				"When I send POST \"/b\" with body:\n\"\"\"\n{\"a\":\"{{ id }}\",\"b\":{{1}}}\n\"\"\"",
			},
			want: []string{
				`5 bad-placeholder: step "I send GET \"/a/{{id\"": "{{id" does not start a {{name}} placeholder`,
				`6 bad-placeholder: step ` + redacted + `: "{{" does not start a {{name}} placeholder`,
				`7 bad-placeholder: step "I send POST \"/b\" with body:": "{{ id }}" does not start a {{name}} placeholder`,
				`7 bad-placeholder: step "I send POST \"/b\" with body:": "{{1}}" does not start a {{name}} placeholder`,
			},
		},

		// bad-cel
		{
			name: "expressions that cannot save a value", steps: []string{given, send, `And I save "id" from body.id + "x"`, `And I save "n" from tokens`, `When I send GET "/a/{{id}}/{{n}}"`},
			want: []string{
				`6 bad-cel: step "I save \"id\" from body.id + \"x\"": capture must be a selection such as body.items[0].id`,
				`7 bad-cel: step "I save \"n\" from tokens": references trace variable "tokens"`,
			},
		},
		{
			name: "expressions that cannot end a poll",
			steps: []string{
				given, `When I poll GET "/p" every 1s within 9s until body.id`, `When I poll GET "/p" every 1s within 9s until errors == 0`,
				`When I poll GET "/p" every 1s within 9s until status == 200 until true`,
			},
			want: []string{
				`5 bad-cel: step "I poll GET \"/p\" every 1s within 9s until body.id": cel: expression "body.id" must evaluate to bool, got dyn`,
				`6 bad-cel: step "I poll GET \"/p\" every 1s within 9s until errors == 0": references trace variable "errors"`,
				"7 bad-cel: step \"I poll GET \\\"/p\\\" every 1s within 9s until status == 200 until true\": cel: compiling \"status == 200 until true\": ERROR: <input>:1:15: Syntax error: mismatched input 'until' expecting <EOF>\n | status == 200 until true\n | ..............^",
			},
		},
		{name: "a save after the trace was read", steps: []string{given, send, noErrors, saveID}},

		{
			name: "every mistake is reported", tag: "@runs(2)", steps: []string{`Given the service target "bot"`, noErrors, legacy, send, status},
			want: []string{
				`2 chain-runs: @runs(2): chain scenarios run once; remove the tag or set @runs(1)`,
				`4 chain-target: step "the service target \"bot\"": target "bot" has adapter "shell", not http`,
				`5 trace-without-traced-call: step ` + noErrQ + `: reads the trace, but no earlier "I send" step made a traced call`,
				`6 chain-mixed-steps: step "I run scenario \"x\"": an existing drive step cannot share a scenario with chain steps`,
				`8 unused-request-setup: step "the next response has status 201": no "I send" or "I poll" step follows it`,
			},
		},
	}
	phrases, err := CompileStepPatterns([]string{`^the revenue floor is (\d+) USD$`})
	if err != nil {
		t.Fatalf("CompileStepPatterns: %v", err)
	}
	pats := append(BuiltinStepPatterns(), phrases...)
	cel, err := chainCEL(stubPrecheckEngine{})
	if err != nil {
		t.Fatalf("chainCEL: %v", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pk, src := onePickle(t, "Feature: f\n"+tt.tag+"\nScenario: s\n"+strings.Join(tt.steps, "\n")+"\n")
			modes := chainModes()
			if tt.noConfig {
				modes = nil
			}
			var got, gotUnlocated, wantUnlocated []string
			for _, f := range ChainFindings(pats, pk.Tags, pk.Steps, src, modes, cel) {
				got = append(got, fmt.Sprintf("%d %s", f.Line, f.Message))
				if f.File != "f.feature" || !strings.HasPrefix(f.Message, f.Class+": ") {
					t.Errorf("finding %+v: want file f.feature and a message that starts with the class", f)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			// At run time there are no lines; the rest must be the same.
			for _, f := range ChainFindings(pats, pk.Tags, pk.Steps, Source{}, modes, cel) {
				gotUnlocated = append(gotUnlocated, fmt.Sprintf("%d %s", f.Line, f.Message))
			}
			for _, w := range tt.want {
				_, msg, _ := strings.Cut(w, " ")
				wantUnlocated = append(wantUnlocated, "0 "+msg)
			}
			if !slices.Equal(gotUnlocated, wantUnlocated) {
				t.Errorf("findings without lines:\n%s\nwant:\n%s", strings.Join(gotUnlocated, "\n"), strings.Join(wantUnlocated, "\n"))
			}
		})
	}
}

// TestSuiteCheckReportsChainMistakesOnce runs every static check: one mistake gives one
// finding, whichever checks notice it.
func TestSuiteCheckReportsChainMistakesOnce(t *testing.T) {
	t.Parallel()
	const (
		given    = "Given the service target \"api\"\n"
		ghost    = "Given the service target \"ghost\"\n"
		send     = "When I send GET \"/a\"\n"
		run      = "When I run scenario \"x\"\n"
		noErrors = "Then no span has status \"ERROR\"\n"
		is200    = "Then the response status is 200\n"
		save     = "And I save \"id\" from body.id\n"
		use      = "When I send GET \"/a/{{id}}\"\n"
	)
	tests := []struct {
		name     string
		tag      string // line 2
		scenario string // starts on line 3
		eng      PrecheckEngine
		noConfig bool
		want     []string // "<line> <class>"
	}{
		{name: "valid", scenario: "Scenario: s\n" + given + send + noErrors},
		{name: "unknown target", scenario: "Scenario: s\n" + ghost + send, want: []string{"4 chain-target"}},
		{name: "unknown target without a chain", scenario: "Scenario: s\n" + ghost + run, want: []string{"4 unknown-target"}},
		{
			name:     "unknown target of a chain and of another scenario",
			scenario: "Background:\n" + ghost + "Scenario: a\n" + send + "Scenario: b\n" + run,
			want:     []string{"4 chain-target"},
		},
		{name: "extra target that is unknown", scenario: "Scenario: s\n" + given + ghost + send, want: []string{"5 chain-target", "5 unknown-target"}},
		{name: "trace assertion before any send", scenario: "Scenario: s\n" + given + noErrors + send, want: []string{"5 trace-without-traced-call"}},
		{name: "response check before any send", scenario: "Scenario: s\n" + given + is200 + send, want: []string{"5 no-run"}},
		{
			name: "expression that does not compile before any send", scenario: "Scenario: s\n" + given + "Then the run satisfies \"errors ==\"\n" + send,
			want: []string{"5 bad-cel", "5 no-run"},
		},
		{name: "expression that does not compile between sends", scenario: "Scenario: s\n" + given + send + "Then the run satisfies \"errors ==\"\n" + send, want: []string{"6 bad-cel"}},
		{name: "a save before any send", scenario: "Scenario: s\n" + given + save + send, want: []string{"5 no-run"}},
		{name: "a save that does not compile", scenario: "Scenario: s\n" + given + send + "And I save \"id\" from body.\n" + use, want: []string{"6 bad-cel"}},
		{
			name:     "a name saved in another scenario",
			scenario: "Scenario: a\n" + given + send + save + use + "Scenario: b\n" + given + use,
			want:     []string{"10 undefined-var"},
		},
		{name: "a name saved in the Background", scenario: "Background:\n" + given + send + save + "Scenario: b\n" + use},
		{name: "several runs", tag: "@runs(2)", scenario: "Scenario: s\n" + given + send, want: []string{"2 chain-runs"}},
		{name: "malformed @runs", tag: "@runs(x)", scenario: "Scenario: s\n" + given + send, want: []string{"2 bad-runs-tag"}},
		{name: "existing drive step on a base_url target", scenario: "Scenario: s\n" + given + run, want: []string{"5 legacy-step-on-base-url"}},
		{name: "existing drive step in a chain", scenario: "Scenario: s\n" + given + run + send, want: []string{"5 chain-mixed-steps"}},
		{
			name: "without config the other rules still run", noConfig: true, tag: "@runs(2)",
			scenario: "Scenario: s\n" + ghost + send + noErrors + send,
			want:     []string{"2 chain-runs", "7 drive-after-trace"},
		},
		{name: "without config an existing step is not judged", noConfig: true, scenario: "Scenario: s\n" + given + run},
		{
			name: "engine without the cel comparator", eng: emptyPrecheckEngine{},
			scenario: "Scenario: a\n" + given + send + "Scenario: b\n" + given + noErrors + send,
			want:     []string{"0 chain-precheck", "8 no-run"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			modes := chainModes()
			known := map[string]bool{}
			for name := range modes {
				known[name] = true
			}
			chk := SuiteCheck{
				Engine: tt.eng, Patterns: BuiltinStepPatterns(), Arguments: BuiltinStepArguments(),
				Targets: known, TargetModes: modes, CheckTargets: !tt.noConfig,
			}
			if chk.Engine == nil {
				chk.Engine = stubPrecheckEngine{}
			}
			dir := t.TempDir()
			// Two files: chain-precheck must be reported once for the whole suite.
			writeFeature(t, dir, "a.feature", "Feature: f\n  Scenario: s\n")
			writeFeature(t, dir, "b.feature", "Feature: f\n"+tt.tag+"\n"+tt.scenario)
			var got []string
			for _, f := range chk.Paths([]string{dir}) {
				got = append(got, fmt.Sprintf("%d %s", f.Line, f.Class))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestChainMistakesStopTheRunFirst drives one scenario per class through a validation and a
// run: both give the same message, and the run sends nothing.
func TestChainMistakesStopTheRunFirst(t *testing.T) {
	t.Parallel()
	const (
		given    = "Given the service target \"api\"\n"
		post     = "When I send POST \"/things\"\n"
		poll     = "When I poll GET \"/things/7\" every 100ms within 1s until "
		run      = "When I run scenario \"x\"\n"
		noErrors = "Then no span has status \"ERROR\"\n"
	)
	tests := []struct {
		class, tag, steps string
	}{
		{class: "chain-target", steps: "Given the service target \"nope\"\n" + post},
		{class: "legacy-step-on-base-url", steps: given + run},
		{class: "chain-mixed-steps", steps: given + post + run},
		{class: "chain-runs", tag: "@runs(3)", steps: given + post},
		{class: "drive-after-trace", steps: given + post + noErrors + post},
		{class: "trace-without-traced-call", steps: given + noErrors + post},
		{class: "unused-request-setup", steps: given + post + "Given the next response has status 201\n"},
		{class: "undefined-var", steps: given + post + "When I send GET \"/things/{{id}}\"\n"},
		{class: "bad-placeholder", steps: given + post + "When I send GET \"/things/{{id\"\n"},
		{class: "status-on-poll", steps: given + "Given the next response has status 200\n" + poll + "status == 200\n"},
		{class: "trace-without-traced-call", steps: given + poll + "status == 200\n" + noErrors},
		{class: "drive-after-trace", steps: given + post + noErrors + poll + "status == 200\n"},
		{class: "bad-cel", steps: given + post + poll + "tokens > 1\n"},
		{class: "bad-cel", steps: given + post + poll + "status\n"},
		{class: "bad-cel", steps: given + post + "And I save \"n\" from size(bodyText)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.class, func(t *testing.T) {
			t.Parallel()
			h := newChainHarness(t, nil)
			feature := "Feature: chain\n" + tt.tag + "\nScenario: refused\n" + tt.steps
			chk := SuiteCheck{
				Engine: h.eng, Patterns: BuiltinStepPatterns(), Arguments: BuiltinStepArguments(),
				Targets: map[string]bool{"api": true}, TargetModes: h.eng.TargetModes(), CheckTargets: true,
			}
			findings := chk.Feature(writeFeature(t, t.TempDir(), "f.feature", feature))
			if len(findings) != 1 || findings[0].Class != tt.class || findings[0].Line == 0 {
				t.Fatalf("findings = %+v, want one %s with its line", findings, tt.class)
			}
			sr := runOneScenario(t, h.eng, feature)
			if got, want := strings.Join(sr.Reasons, "; "), "before scenario hook failed: scenario-init: "+findings[0].Message; sr.Pass || got != want {
				t.Errorf("Pass = %v, reasons = %q; want a failure with %q", sr.Pass, got, want)
			}
			if got := h.requests.Load(); got != 0 {
				t.Errorf("the system under test received %d requests, want 0", got)
			}
		})
	}
}

// TestPrecheckChainNeedsTheCELComparator: without it no chain rule can be trusted, so the
// scenario fails instead of running unchecked.
func TestPrecheckChainNeedsTheCELComparator(t *testing.T) {
	t.Parallel()
	const want = "scenario-init: chain pre-check: cel comparator does not implement ChainCEL"
	err := precheckChain(emptyPrecheckEngine{}, BuiltinStepPatterns(), nil, &messages.Pickle{})
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// TestChainPatternsArePinnedToTheirStepDefsRows proves that the patterns the chain rules read
// have not drifted from the Chain rows they copy. A step that binds to a changed row but no
// longer matches its copy would skip the rules without a finding. It also fails for a new
// Chain row that has no copy.
func TestChainPatternsArePinnedToTheirStepDefsRows(t *testing.T) {
	t.Parallel()
	var rows, copies []string
	for _, sd := range stepDefs {
		if sd.group == chainGroup {
			rows = append(rows, sd.pattern)
		}
	}
	for _, re := range []*regexp.Regexp{reSend, reSendDoc, rePoll, reHeader, reStatus, reSave} {
		copies = append(copies, re.String())
	}
	slices.Sort(rows)
	slices.Sort(copies)
	if !slices.Equal(copies, rows) {
		t.Errorf("the chain rules read\n  %s\nwant the patterns of the Chain rows\n  %s",
			strings.Join(copies, "\n  "), strings.Join(rows, "\n  "))
	}
}
