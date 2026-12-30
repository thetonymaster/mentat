package steps

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	messages "github.com/cucumber/messages/go/v21"
	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/engine"
	"github.com/thetonymaster/mentat/internal/report"
	"github.com/thetonymaster/mentat/internal/result"
)

// noRunReason is the fragment every undriven assertion's failure must carry. Asserting
// it, rather than only "the scenario failed", is what separates the guard from a
// comparator that happens to reject zero-valued Evidence for its own reasons.
const noRunReason = "no run driven; use a When ... step first"

// noRunEngine is the engine both the runtime and the static tests use. Its custom
// comparators PASS whatever Evidence they get, so an undriven scenario that fails can
// only have been failed by the guard. "overlap" contributes a phrase colliding with a
// built-in When, which is legal and makes that one sentence ambiguous.
func noRunEngine(t *testing.T) *engine.Engine {
	t.Helper()
	return customComparatorEngine(t,
		withComparator("revenue-shape", &l3Phrase{pass: true}),
		withComparator("tolerant", &revenueShape{}),
		withComparator("overlap", &validationComparator{
			name:    "overlap",
			phrases: []core.ContributedPhrase{wellFormed(`^I run scenario "ambiguous"$`)},
		}),
	)
}

// runOneScenario runs a single-scenario feature through the real initializer and
// returns the ScenarioResult it collected. Strict matches mentat.Run.
func runOneScenario(t *testing.T, eng *engine.Engine, feature string, opts ...initOption) result.ScenarioResult {
	t.Helper()
	col := report.NewCollector()
	var out bytes.Buffer
	suite := godog.TestSuite{
		ScenarioInitializer: mustInit(initializer(eng, col, nil, nil, opts...)),
		Options: &godog.Options{
			Format:          "pretty",
			Output:          &out,
			Strict:          true,
			FeatureContents: []godog.Feature{{Name: "norun", Contents: []byte(feature)}},
		},
	}
	status := suite.Run()
	rep := col.Report(time.Unix(0, 0), 0, false)
	if rep.Total != 1 {
		t.Fatalf("collected %d scenarios, want 1\n%s", rep.Total, out.String())
	}
	sr := rep.Scenarios[0]
	if (status == 0) != sr.Pass {
		t.Fatalf("suite status %d disagrees with collected Pass=%v\n%s", status, sr.Pass, out.String())
	}
	return sr
}

// TestAssertionWithoutARunFails pins CO-1: an assertion step that executes before any
// When step has nothing to judge, so it must fail. It used to be compared against a
// zero-valued Evidence, and every sentence below PASSED.
func TestAssertionWithoutARunFails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		tag        string
		steps      string
		comparator string
	}{
		{name: "result equals", steps: `Then the result equals ""`, comparator: "result"},
		{name: "response status", steps: `Then the response status is 0`, comparator: "result"},
		{name: "result contains", steps: `Then the result contains ""`, comparator: "result"},
		{name: "result matches regex", steps: `Then the result matches regex ".*"`, comparator: "result"},
		{name: "run satisfies", steps: `Then the run satisfies "true"`, comparator: "cel"},
		{
			name:       "assertion placed before the When",
			steps:      "Then the result equals \"\"\n    When I run scenario \"x\"",
			comparator: "result",
		},
		{
			name:       "custom comparator through the generic step",
			steps:      "Then the \"tolerant\" comparator is satisfied by:\n      \"\"\"\n      {}\n      \"\"\"",
			comparator: "tolerant",
		},
		{name: "contributed phrase", steps: `Then the revenue floor is 4 USD`, comparator: "revenue-shape"},
		{
			// Nothing was driven, so "evaluates only the first run" would be untrue.
			name:       "missing run is reported ahead of the multi-run guard",
			tag:        "@runs(2)",
			steps:      `Then the result equals ""`,
			comparator: "result",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			sr := runOneScenario(t, noRunEngine(t), "Feature: norun\n  "+tt.tag+"\n  Scenario: undriven\n    Given the agent target \"bot\"\n    "+tt.steps+"\n")
			if sr.Pass {
				t.Fatalf("scenario PASSED although nothing was driven before the assertion")
			}
			want := tt.comparator + ": " + noRunReason
			if got := strings.Join(sr.Reasons, "; "); !strings.Contains(got, want) {
				t.Errorf("reasons = %q, want them to contain %q", got, want)
			}
			if len(sr.Runs) != 0 {
				t.Errorf("recorded %d runs, want 0: the scenario must stop before any later When", len(sr.Runs))
			}
		})
	}
}

// TestNoRunFindingAgreesWithTheRunner drives each feature through BOTH the static check
// and a real run, because a validator that certifies a suite the runner refuses (or the
// reverse) is the drift SuiteCheck exists to prevent.
func TestNoRunFindingAgreesWithTheRunner(t *testing.T) {
	t.Parallel()

	const (
		given = "    Given the agent target \"bot\"\n"
		when  = "    When I run scenario \"x\"\n"
		then  = "    Then the result contains \"\"\n"
	)
	tests := []struct {
		name string
		body string // everything after the "Feature:" line, so its first line is line 2
		// wantLine is the line of the one no-run finding; 0 means none.
		wantLine int
		// wantOther is the one finding of another class expected, if any.
		wantOther string
		wantPass  bool
	}{
		{name: "assertion without a When", body: "  Scenario: s\n" + given + then, wantLine: 4},
		{name: "only the first of several assertions is reported", body: "  Scenario: s\n" + given + then + then, wantLine: 4},
		{name: "assertion before the When", body: "  Scenario: s\n" + given + then + when, wantLine: 4},
		{name: "aggregate assertion without a When", body: "  @runs(2)\n  Scenario: s\n" + given + "    Then the runs satisfy \"true\"\n", wantLine: 5},
		{name: "contributed phrase without a When", body: "  Scenario: s\n" + given + "    Then the revenue floor is 4 USD\n", wantLine: 4},
		{name: "assertion in a Background before the When", body: "  Background:\n" + given + then + "  Scenario: s\n" + when, wantLine: 4},
		{name: "unbound step after the assertion does not hide it", body: "  Scenario: s\n" + given + then + "    When I do something unknown\n", wantLine: 4, wantOther: "unbound-step"},
		{name: "When before the assertion", body: "  Scenario: s\n" + given + when + then, wantPass: true},
		{name: "When in a Background", body: "  Background:\n" + given + when + "  Scenario: s\n" + then, wantPass: true},
		{name: "no assertions at all", body: "  Scenario: s\n" + given, wantPass: true},
		{name: "earlier unbound step may be the intended When", body: "  Scenario: s\n" + given + "    When I run scenarios \"x\"\n" + then, wantOther: "unbound-step"},
		{name: "earlier ambiguous step may be the intended When", body: "  Scenario: s\n" + given + "    When I run scenario \"ambiguous\"\n" + then, wantOther: "ambiguous-step"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng := noRunEngine(t)
			feature := "Feature: norun\n" + tt.body

			pats, args, _, err := EngineStepChecks(eng)
			if err != nil {
				t.Fatalf("EngineStepChecks: %v", err)
			}
			findings := SuiteCheck{
				Engine:       eng,
				Patterns:     pats,
				Targets:      map[string]bool{"bot": true},
				CheckTargets: true,
				CheckShapes:  true,
				Arguments:    args,
			}.Feature(writeFeature(t, t.TempDir(), "norun.feature", feature))

			var noRun, other []Finding
			for _, f := range findings {
				if f.Class == "no-run" {
					noRun = append(noRun, f)
				} else {
					other = append(other, f)
				}
			}
			if tt.wantLine == 0 && len(noRun) != 0 {
				t.Errorf("want no no-run finding, got %+v", noRun)
			}
			if tt.wantLine != 0 && (len(noRun) != 1 || noRun[0].Line != tt.wantLine) {
				t.Errorf("want one no-run finding at line %d, got %+v", tt.wantLine, noRun)
			}
			if tt.wantOther == "" && len(other) != 0 {
				t.Errorf("want no other findings, got %+v", other)
			}
			if tt.wantOther != "" && (len(other) != 1 || other[0].Class != tt.wantOther) {
				t.Errorf("want one %s finding, got %+v", tt.wantOther, other)
			}

			sr := runOneScenario(t, eng, feature)
			if sr.Pass != tt.wantPass {
				t.Errorf("run Pass = %v, want %v (reasons %q)", sr.Pass, tt.wantPass, sr.Reasons)
			}
			// The common tail of checkExp's and checkRuns' messages.
			refused := strings.Contains(strings.Join(sr.Reasons, "; "), "driven; use a When ... step first")
			if static := len(noRun) > 0; refused != static {
				t.Errorf("runner refused for a missing run = %v but the static check said %v; reasons %q", refused, static, sr.Reasons)
			}
		})
	}
}

// probeHandler calls a step handler with a plausible value for each parameter. Every
// string is the path of a readable file, so the body-fixture step can drive too.
func probeHandler(t *testing.T, h any, file string) {
	t.Helper()
	fn := reflect.ValueOf(h)
	args := make([]reflect.Value, 0, fn.Type().NumIn())
	for i := range fn.Type().NumIn() {
		text := "1"
		if fn.Type().In(i).Kind() == reflect.String {
			text = file
		}
		args = append(args, probeArg(t, fn.Type().In(i), text))
	}
	// The step's own error is irrelevant: assertions are expected to refuse here.
	fn.Call(args)
}

// runExample calls a row's handler with the captures of the row's own example, and returns
// the step's error. The keyword is dropped and only the first line is matched, as the
// runner does.
func runExample(t *testing.T, sd stepDef, w *world) error {
	t.Helper()
	line, _, _ := strings.Cut(sd.example, "\n")
	_, text, _ := strings.Cut(line, " ")
	caps := regexp.MustCompile(sd.pattern).FindStringSubmatch(text)
	if caps == nil {
		t.Fatalf("example %q does not match its own pattern %q", text, sd.pattern)
	}
	fn := reflect.ValueOf(sd.handler(w))
	args := make([]reflect.Value, 0, fn.Type().NumIn())
	for i := range fn.Type().NumIn() {
		text := "" // a docstring or table has no capture
		if i+1 < len(caps) {
			text = caps[i+1]
		}
		args = append(args, probeArg(t, fn.Type().In(i), text))
	}
	err, _ := fn.Call(args)[0].Interface().(error)
	return err
}

// probeArg converts text to a step handler's parameter type. A docstring or table gets a
// fixed value.
func probeArg(t *testing.T, in reflect.Type, text string) reflect.Value {
	t.Helper()
	switch in {
	case reflect.TypeFor[string]():
		return reflect.ValueOf(text)
	case reflect.TypeFor[int]():
		n, err := strconv.Atoi(text)
		if err != nil {
			t.Fatalf("int parameter: %v", err)
		}
		return reflect.ValueOf(n)
	case reflect.TypeFor[float64]():
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatalf("float64 parameter: %v", err)
		}
		return reflect.ValueOf(f)
	case reflect.TypeFor[*godog.DocString]():
		return reflect.ValueOf(&godog.DocString{Content: "{}"})
	case reflect.TypeFor[*godog.Table]():
		return reflect.ValueOf(&godog.Table{Rows: []*messages.PickleTableRow{
			{Cells: []*messages.PickleTableCell{{Value: "x"}}},
		}})
	}
	t.Fatalf("a handler parameter has type %s, which this probe cannot supply; teach it so the row's effect stays checked", in)
	return reflect.Value{}
}

// TestStepEffectsMatchWhatHandlersDo executes every built-in handler against an undriven
// world and compares what happened with the row's declared effect. A new drive row that
// forgets effectDrive fails here instead of making `no-run` reject valid features.
func TestStepEffectsMatchWhatHandlersDo(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"shipped"}`)
	}))
	t.Cleanup(srv.Close)
	ctrl := gomock.NewController(t)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).Return("r").AnyTimes()
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(happyTrace(), nil).AnyTimes()
	eng, err := engine.Build(mustResolve(t, config.Config{
		OTLPEndpoint: "x",
		Targets: map[string]config.Target{
			"web": {Adapter: "http", HTTP: config.HTTP{URL: srv.URL, Method: "POST"}, MaxConcurrency: 1},
			"api": {Adapter: "http", HTTP: config.HTTP{BaseURL: srv.URL}, MaxConcurrency: 1},
		},
	}), mocks.NewMockTraceStore(ctrl), cor)
	if err != nil {
		t.Fatalf("engine.Build: %v", err)
	}
	file := filepath.Join(t.TempDir(), "body.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write body fixture: %v", err)
	}

	for _, sd := range stepDefs {
		t.Run(sd.pattern, func(t *testing.T) {
			target := "web"
			if sd.group == "Chain" {
				target = "api"
			}
			w := &world{eng: eng, ctx: context.Background(), target: target}
			if sd.group == "Chain" {
				// An assertion has nothing to judge here, so its example must fail.
				if err := runExample(t, sd, w); (err != nil) != (sd.effect == effectAssert) {
					t.Errorf("the row's example returned %v", err)
				}
			} else {
				probeHandler(t, sd.handler(w), file)
			}

			observed := effectAssert
			switch {
			case len(w.evs) > 0 || w.calls > 0:
				observed = effectDrive
			case w.target != target || w.pendingHeaders != nil || w.pendingStatus != 0:
				observed = effectSetup
			}
			if sd.effect != observed {
				t.Errorf("declared effect %d, but the handler's observed effect is %d (0 assert, 1 setup, 2 drive)", sd.effect, observed)
			}
			// Catches a drive row this probe's arguments failed to drive.
			if sd.group == "Drive" && sd.effect == effectAssert {
				t.Errorf("a Drive row must be marked effectDrive or effectSetup")
			}
			// By pattern, not by group: the Chain group may hold assertions.
			if (strings.HasPrefix(sd.pattern, "^I send ") || strings.HasPrefix(sd.pattern, "^I poll ")) && sd.effect == effectAssert {
				t.Errorf("a step that sends a request must not be an assertion")
			}
		})
	}
}

// TestShippedFeaturesHaveNoNoRunFinding pins that the rule rejects none of this
// repository's own scenarios.
func TestShippedFeaturesHaveNoNoRunFinding(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	dirs := []string{filepath.Join(root, "features"), filepath.Join(root, "examples"), filepath.Join(root, "testdata")}
	// Without this, a moved directory would leave the assertion below checking nothing.
	for _, d := range dirs {
		if files, _ := featureFiles([]string{d}); len(files) == 0 {
			t.Fatalf("no feature files under %s", d)
		}
	}
	for _, f := range builtinSuiteCheck().Paths(dirs) {
		if f.Class == "no-run" {
			t.Errorf("%s:%d: %s", f.File, f.Line, f.Message)
		}
	}
}
