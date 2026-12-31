package config

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thetonymaster/mentat/internal/core"
)

func TestLoadAppliesPerAdapterConcurrencyDefaults(t *testing.T) {
	tests := []struct {
		name            string
		adapter         string
		extraYAML       string
		wantConcurrency int
	}{
		{name: "shell defaults to 1", adapter: "shell", wantConcurrency: 1},
		{
			name:    "http defaults to 8",
			adapter: "http",
			extraYAML: `
    http:
      url: "http://localhost:8080"
      method: GET`,
			wantConcurrency: 8,
		},
		// An adapter with no per-adapter default (existence is now validated at
		// engine.Build against the driver registry, D3/FR-005) falls back to a
		// conservative concurrency of 1 at load time rather than erroring.
		{name: "unlisted adapter defaults to 1", adapter: "telepathy", wantConcurrency: 1},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(`
tempo: { endpoint: "http://localhost:3200" }
otlpEndpoint: "http://localhost:4318"
poll: { interval: "200ms", stableFor: 3, timeout: "30s" }
targets:
  target-a:
    adapter: ` + tt.adapter + `
    command: ["go", "run", "./cmd"]` + tt.extraYAML + `
`)
			cfg, err := Load(data)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got := cfg.Targets["target-a"].MaxConcurrency
			if got != tt.wantConcurrency {
				t.Fatalf("%s default concurrency = %d, want %d", tt.adapter, got, tt.wantConcurrency)
			}
			if cfg.OTLPEndpoint != "http://localhost:4318" {
				t.Fatalf("otlpEndpoint = %q, want %q", cfg.OTLPEndpoint, "http://localhost:4318")
			}
		})
	}
}

func TestLoadRejectsNegativeMaxConcurrency(t *testing.T) {
	_, err := Load([]byte(`targets: { mytarget: { adapter: shell, max_concurrency: -1 } }`))
	if err == nil {
		t.Fatal("expected error for negative max_concurrency")
	}
	msg := err.Error()
	if !strings.Contains(msg, "mytarget") {
		t.Fatalf("error %q does not contain target name %q", msg, "mytarget")
	}
	if !strings.Contains(msg, "-1") {
		t.Fatalf("error %q does not contain value %q", msg, "-1")
	}
}

// TestLoadAcceptsUnregisteredAdapter proves the D3/FR-005 migration: adapter
// existence is no longer Load's concern (it moved to engine.Build against the
// driver registry, the single source of truth). Load accepts an adapter value it
// has no per-adapter default for, returning nil error and defaulting concurrency
// to 1. A misspelled adapter KEY (adaptor:) is still caught by strict decode —
// that path lives in TestLoadRejectsUnknownKeys and is a different failure class.
func TestLoadAcceptsUnregisteredAdapter(t *testing.T) {
	cfg, err := Load([]byte(`targets: { x: { adapter: telepathy } }`))
	if err != nil {
		t.Fatalf("Load rejected an unregistered adapter value, but existence is validated at engine.Build now: %v", err)
	}
	got := cfg.Targets["x"].MaxConcurrency
	if got != 1 {
		t.Fatalf("target x MaxConcurrency = %d, want 1 (unlisted-adapter default)", got)
	}
}

func TestLoadRejectsMalformedYAML(t *testing.T) {
	_, err := Load([]byte("targets: [unterminated"))
	if err == nil {
		t.Fatal("expected error for malformed YAML")
	}
}

func TestLoadStore(t *testing.T) {
	tests := []struct {
		name      string
		yaml      string
		wantStore string
	}{
		{
			name:      "defaults to tempo when unset",
			yaml:      "tempo:\n  endpoint: http://localhost:3200\n",
			wantStore: "tempo",
		},
		{
			name:      "keeps explicit store",
			yaml:      "store: jaeger\ntempo:\n  endpoint: http://localhost:3200\n",
			wantStore: "jaeger",
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Store != tt.wantStore {
				t.Fatalf("Store = %q, want %q", c.Store, tt.wantStore)
			}
		})
	}
}

// TestLoadStorePath pins the file-store config contract (US5): storePath is
// REQUIRED when store is "file" (empty → a hard load error naming the field) and
// carried through to Config; when store is anything else, storePath is ignored.
func TestLoadStorePath(t *testing.T) {
	tests := []struct {
		name       string
		yaml       string
		wantPath   string
		wantErr    bool
		wantErrSub string
	}{
		{
			name:     "file store keeps storePath",
			yaml:     "store: file\nstorePath: ./captures\n",
			wantPath: "./captures",
		},
		{
			name:       "file store without storePath errors naming the field",
			yaml:       "store: file\n",
			wantErr:    true,
			wantErrSub: "storePath",
		},
		{
			name:     "non-file store ignores absent storePath",
			yaml:     "store: tempo\ntempo:\n  endpoint: http://localhost:3200\n",
			wantPath: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load([]byte(tt.yaml))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantErr {
				if !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErrSub)
				}
				return
			}
			if c.StorePath != tt.wantPath {
				t.Fatalf("StorePath = %q, want %q", c.StorePath, tt.wantPath)
			}
		})
	}
}

// TestLoadExtract pins the targets.<n>.extract config contract (US8, data-model
// config-`extract` row): default (absent) is whole; marker requires a marker;
// pattern must compile AND carry at least one capture group; an unknown mode is a
// load error. Valid configs convert to the right core.ExtractPolicy, and the
// pattern is precompiled once at load (the compiled regexp rides the policy).
func TestLoadExtract(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		yaml         string
		wantErr      bool
		errSub       string
		assertPolicy func(t *testing.T, p core.ExtractPolicy)
	}{
		{
			name: "absent extract defaults to whole (empty mode, nil pattern)",
			yaml: `targets:
  a: { adapter: shell, command: ["true"] }
`,
			assertPolicy: func(t *testing.T, p core.ExtractPolicy) {
				if p.Mode != "" {
					t.Fatalf("Mode = %q, want empty (whole default)", p.Mode)
				}
				if p.Pattern != nil {
					t.Fatalf("Pattern = %v, want nil for whole", p.Pattern)
				}
			},
		},
		{
			name: "explicit whole mode loads",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: whole }
`,
			assertPolicy: func(t *testing.T, p core.ExtractPolicy) {
				if p.Mode != core.ExtractWhole {
					t.Fatalf("Mode = %q, want %q", p.Mode, core.ExtractWhole)
				}
			},
		},
		{
			name: "marker mode with marker loads and converts",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: marker, marker: "ANSWER:" }
`,
			assertPolicy: func(t *testing.T, p core.ExtractPolicy) {
				if p.Mode != core.ExtractMarker || p.Marker != "ANSWER:" {
					t.Fatalf("policy = %+v, want mode=marker marker=ANSWER:", p)
				}
			},
		},
		{
			name: "marker mode without marker errors naming the requirement",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: marker }
`,
			wantErr: true,
			errSub:  "marker is required",
		},
		{
			name: "pattern mode with a valid single-group regex loads, compiles, and converts",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: pattern, pattern: 'id=(\w+)' }
`,
			assertPolicy: func(t *testing.T, p core.ExtractPolicy) {
				if p.Mode != core.ExtractPattern {
					t.Fatalf("Mode = %q, want %q", p.Mode, core.ExtractPattern)
				}
				if p.Pattern == nil {
					t.Fatal("Pattern is nil, want a precompiled regexp riding the policy")
				}
				m := p.Pattern.FindStringSubmatch("id=xyz")
				if len(m) < 2 || m[1] != "xyz" {
					t.Fatalf("compiled pattern did not capture as expected: %v", m)
				}
			},
		},
		{
			name: "pattern mode without pattern errors naming the requirement",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: pattern }
`,
			wantErr: true,
			errSub:  "pattern is required",
		},
		{
			name: "pattern that does not compile errors naming the pattern",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: pattern, pattern: 'id=(' }
`,
			wantErr: true,
			errSub:  "id=(",
		},
		{
			name: "pattern with zero capture groups errors",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: pattern, pattern: 'id=\w+' }
`,
			wantErr: true,
			errSub:  "capture group",
		},
		{
			name: "unknown mode errors naming the mode",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: telepathy }
`,
			wantErr: true,
			errSub:  "telepathy",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Load([]byte(tt.yaml))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantErr {
				if !strings.Contains(err.Error(), tt.errSub) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.errSub)
				}
				return
			}
			p := cfg.Targets["a"].Extract.Policy()
			if tt.assertPolicy != nil {
				tt.assertPolicy(t, p)
			}
		})
	}
}

// TestLoadRejectsExtractOnNonShellAdapter pins FR-010 / Constitution IV (no silent
// fallbacks): answer extraction is stdout-scoped and only the shell adapter produces
// stdout, so a marker/pattern extract policy on a non-shell adapter (e.g. http) is a
// LOUD config-load failure naming the target, the adapter, and the shell requirement
// — rather than being silently accepted and then ignored at runtime (http.go sets
// Answer = whole body and never reads the policy). whole/empty/absent extract remains
// valid for every adapter (it is the default no-op), which is load-bearing for SC-008
// (zero verdict changes for existing http targets that carry no extract block).
func TestLoadRejectsExtractOnNonShellAdapter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
		errSubs []string // all must appear when wantErr
	}{
		{
			name: "http adapter with marker extract is rejected naming target, adapter, and shell",
			yaml: `targets:
  web:
    adapter: http
    http: { url: "http://localhost:8080", method: GET }
    extract: { mode: marker, marker: "ANSWER:" }
`,
			wantErr: true,
			errSubs: []string{"web", "http", "shell", "marker"},
		},
		{
			name: "http adapter with pattern extract is rejected naming target, adapter, and shell",
			yaml: `targets:
  web:
    adapter: http
    http: { url: "http://localhost:8080", method: GET }
    extract: { mode: pattern, pattern: 'id=(\w+)' }
`,
			wantErr: true,
			errSubs: []string{"web", "http", "shell", "pattern"},
		},
		{
			name: "shell adapter with marker extract still loads (primary supported case)",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: marker, marker: "ANSWER:" }
`,
			wantErr: false,
		},
		{
			name: "shell adapter with pattern extract still loads (primary supported case)",
			yaml: `targets:
  a:
    adapter: shell
    command: ["true"]
    extract: { mode: pattern, pattern: 'id=(\w+)' }
`,
			wantErr: false,
		},
		{
			name: "http adapter with no extract block still loads (SC-008 zero verdict changes)",
			yaml: `targets:
  web:
    adapter: http
    http: { url: "http://localhost:8080", method: GET }
`,
			wantErr: false,
		},
		{
			name: "http adapter with whole extract mode still loads",
			yaml: `targets:
  web:
    adapter: http
    http: { url: "http://localhost:8080", method: GET }
    extract: { mode: whole }
`,
			wantErr: false,
		},
		{
			name: "http adapter with empty extract mode still loads",
			yaml: `targets:
  web:
    adapter: http
    http: { url: "http://localhost:8080", method: GET }
    extract: { mode: "" }
`,
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Load([]byte(tt.yaml))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load err=%v wantErr=%v", err, tt.wantErr)
			}
			if !tt.wantErr {
				return
			}
			for _, sub := range tt.errSubs {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q does not contain %q", err.Error(), sub)
				}
			}
		})
	}
}

func TestLoadPricing(t *testing.T) {
	data := []byte(`
store: tempo
pricing:
  claude-opus-4-8:   { inputPerMTok: 15.0, outputPerMTok: 75.0 }
  claude-sonnet-4-6: { inputPerMTok: 3.0,  outputPerMTok: 15.0 }
`)
	cfg, err := Load(data)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	opus, ok := cfg.Pricing["claude-opus-4-8"]
	if !ok {
		t.Fatalf("pricing missing claude-opus-4-8; got %+v", cfg.Pricing)
	}
	if opus.InputPerMTok != 15.0 || opus.OutputPerMTok != 75.0 {
		t.Fatalf("opus rate = %+v, want {15 75}", opus)
	}
	if cfg.Pricing["claude-sonnet-4-6"].OutputPerMTok != 15.0 {
		t.Fatalf("sonnet outputPerMTok = %v, want 15", cfg.Pricing["claude-sonnet-4-6"].OutputPerMTok)
	}
}

func TestLoadRejectsInvalidPricing(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
		errSub  string
	}{
		{
			name:    "negative inputPerMTok rejected",
			yaml:    "pricing:\n  claude-opus-4-8: { inputPerMTok: -1.0, outputPerMTok: 75.0 }\n",
			wantErr: true,
			errSub:  `claude-opus-4-8": inputPerMTok`,
		},
		{
			name:    "negative outputPerMTok rejected",
			yaml:    "pricing:\n  claude-sonnet-4-6: { inputPerMTok: 3.0, outputPerMTok: -15.0 }\n",
			wantErr: true,
			errSub:  `claude-sonnet-4-6": outputPerMTok`,
		},
		{
			name:    "NaN inputPerMTok rejected",
			yaml:    "pricing:\n  m: { inputPerMTok: .nan, outputPerMTok: 1.0 }\n",
			wantErr: true,
			errSub:  `m": inputPerMTok`,
		},
		{
			name:    "infinite outputPerMTok rejected",
			yaml:    "pricing:\n  m: { inputPerMTok: 1.0, outputPerMTok: .inf }\n",
			wantErr: true,
			errSub:  `m": outputPerMTok`,
		},
		{
			name:    "empty model name rejected",
			yaml:    "pricing:\n  \"\": { inputPerMTok: 1.0, outputPerMTok: 1.0 }\n",
			wantErr: true,
			errSub:  "model name must be non-empty",
		},
		{
			name:    "zero rate is allowed (free model)",
			yaml:    "pricing:\n  free-model: { inputPerMTok: 0.0, outputPerMTok: 0.0 }\n",
			wantErr: false,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load([]byte(tt.yaml))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if !strings.Contains(err.Error(), tt.errSub) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.errSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
		})
	}
}

func TestLoadExpectationsDefault(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{"defaults when absent", "store: tempo\n", "expectations"},
		{"explicit value preserved", "store: tempo\nexpectations: ./exp\n", "./exp"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Expectations != tt.want {
				t.Errorf("Expectations = %q, want %q", c.Expectations, tt.want)
			}
		})
	}
}

func TestLoadPollSearchLimitDefault(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		yaml string
		want int
	}{
		{
			name: "defaults to 100 when poll block omitted",
			yaml: "store: tempo\n",
			want: 100,
		},
		{
			name: "defaults to 100 when searchLimit omitted from poll block",
			yaml: "poll:\n  interval: 200ms\n  timeout: 30s\n  stableFor: 3\n",
			want: 100,
		},
		{
			name: "explicit searchLimit preserved",
			yaml: "poll:\n  searchLimit: 250\n",
			want: 250,
		},
		{
			name: "non-positive searchLimit defaults to 100",
			yaml: "poll:\n  searchLimit: 0\n",
			want: 100,
		},
		{
			name: "negative searchLimit defaults to 100",
			yaml: "poll:\n  searchLimit: -5\n",
			want: 100,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Poll.SearchLimit != tt.want {
				t.Fatalf("Poll.SearchLimit = %d, want %d", c.Poll.SearchLimit, tt.want)
			}
		})
	}
}

func TestLoadJudgeDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		yaml        string
		wantBackend string
		wantModel   string
		wantVotes   int
		wantTemp    float64
	}{
		{
			name:        "block omitted entirely applies all defaults (model is fast-tier haiku)",
			yaml:        "store: tempo\n",
			wantBackend: "claude",
			wantModel:   "claude-haiku-4-5",
			wantVotes:   1,
			wantTemp:    0,
		},
		{
			name:        "empty backend defaults to claude (temperature set so votes>1 is valid)",
			yaml:        "judge:\n  model: claude-haiku-4-5\n  votes: 3\n  temperature: 0.7\n",
			wantBackend: "claude",
			wantModel:   "claude-haiku-4-5",
			wantVotes:   3,
			wantTemp:    0.7,
		},
		{
			name:        "empty model defaults to fast-tier haiku",
			yaml:        "judge:\n  backend: claude\n  votes: 1\n",
			wantBackend: "claude",
			wantModel:   "claude-haiku-4-5",
			wantVotes:   1,
			wantTemp:    0,
		},
		{
			name:        "zero votes defaults to 1",
			yaml:        "judge:\n  backend: claude\n  model: claude-opus-4-8\n",
			wantBackend: "claude",
			wantModel:   "claude-opus-4-8",
			wantVotes:   1,
			wantTemp:    0,
		},
		{
			name:        "fully specified valid block round-trips",
			yaml:        "judge:\n  backend: claude\n  model: claude-sonnet-4-6\n  votes: 5\n  temperature: 0.7\n",
			wantBackend: "claude",
			wantModel:   "claude-sonnet-4-6",
			wantVotes:   5,
			wantTemp:    0.7,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Judge.Backend != tt.wantBackend {
				t.Errorf("Judge.Backend = %q, want %q", c.Judge.Backend, tt.wantBackend)
			}
			if c.Judge.Model != tt.wantModel {
				t.Errorf("Judge.Model = %q, want %q", c.Judge.Model, tt.wantModel)
			}
			if c.Judge.Votes != tt.wantVotes {
				t.Errorf("Judge.Votes = %d, want %d", c.Judge.Votes, tt.wantVotes)
			}
			if c.Judge.Temperature != tt.wantTemp {
				t.Errorf("Judge.Temperature = %v, want %v", c.Judge.Temperature, tt.wantTemp)
			}
		})
	}
}

func TestLoadRejectsInvalidJudge(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
		errSub  string
	}{
		{
			name:    "negative votes rejected",
			yaml:    "judge:\n  votes: -1\n",
			wantErr: true,
			errSub:  "judge.votes must be >= 1, got -1",
		},
		{
			name:    "even votes 2 rejected",
			yaml:    "judge:\n  votes: 2\n",
			wantErr: true,
			errSub:  "judge.votes must be odd, got 2",
		},
		{
			name:    "even votes 4 rejected",
			yaml:    "judge:\n  votes: 4\n",
			wantErr: true,
			errSub:  "judge.votes must be odd, got 4",
		},
		{
			name:    "odd votes 3 with temperature allowed",
			yaml:    "judge:\n  votes: 3\n  temperature: 0.7\n",
			wantErr: false,
		},
		{
			name:    "odd votes 5 with temperature allowed",
			yaml:    "judge:\n  votes: 5\n  temperature: 0.7\n",
			wantErr: false,
		},
		{
			name:    "negative temperature rejected",
			yaml:    "judge:\n  temperature: -0.5\n",
			wantErr: true,
			errSub:  "judge.temperature must be finite and >= 0, got -0.5",
		},
		{
			name:    "NaN temperature rejected",
			yaml:    "judge:\n  temperature: .nan\n",
			wantErr: true,
			errSub:  "judge.temperature must be finite and >= 0",
		},
		{
			name:    "infinite temperature rejected",
			yaml:    "judge:\n  temperature: .inf\n",
			wantErr: true,
			errSub:  "judge.temperature must be finite and >= 0",
		},
		{
			name:    "zero temperature allowed",
			yaml:    "judge:\n  votes: 1\n  temperature: 0\n",
			wantErr: false,
		},
		{
			name:    "negative max_cost_usd rejected (no silent unlimited fallback)",
			yaml:    "judge:\n  votes: 1\n  max_cost_usd: -0.01\n",
			wantErr: true,
			errSub:  "judge.max_cost_usd must be finite and >= 0",
		},
		{
			name:    "zero max_cost_usd allowed (unlimited)",
			yaml:    "judge:\n  votes: 1\n  max_cost_usd: 0\n",
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Load([]byte(tt.yaml))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if !strings.Contains(err.Error(), tt.errSub) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.errSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
		})
	}
}

// TestLoadJudgeMaxCostUSD proves the optional judge.max_cost_usd budget knob loads
// (US6): an explicit ceiling round-trips, and an omitted one defaults to 0 —
// unlimited, today's behaviour (no budget accounting).
func TestLoadJudgeMaxCostUSD(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yaml    string
		wantMax float64
	}{
		{
			name:    "omitted defaults to unlimited (0)",
			yaml:    "judge:\n  votes: 1\n",
			wantMax: 0,
		},
		{
			name:    "explicit ceiling round-trips",
			yaml:    "judge:\n  votes: 1\n  max_cost_usd: 0.05\n",
			wantMax: 0.05,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Judge.MaxCostUSD != tt.wantMax {
				t.Errorf("Judge.MaxCostUSD = %v, want %v", c.Judge.MaxCostUSD, tt.wantMax)
			}
		})
	}
}

// TestLoadDefaultsJudgeModelToFastTier proves the US6 default swap (judge-ledger
// contract, Defaults policy): an omitted or empty judge.model resolves to the
// pinned fast-tier default (Haiku-class). The fast tier is >=80% cheaper per token
// than the former Opus-tier default (SC-006, price-sheet math in the PR) and,
// unlike Opus, accepts the temperature knob best-of-N voting needs.
func TestLoadDefaultsJudgeModelToFastTier(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		yaml string
	}{
		{name: "judge block omitted entirely", yaml: "store: tempo\n"},
		{name: "judge block present but model empty", yaml: "judge:\n  backend: claude\n  votes: 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Judge.Model != "claude-haiku-4-5" {
				t.Fatalf("Judge.Model = %q, want fast-tier default %q", c.Judge.Model, "claude-haiku-4-5")
			}
		})
	}
}

// TestLoadRejectsVotesWithoutTemperature proves the US6 best-of-N guard (judge-ledger
// contract, Defaults policy): votes>1 at temperature 0 sends near-identical calls, so
// majority voting is pointless. Load fails loudly with a message naming BOTH remedies
// — raise temperature OR drop to votes: 1 — rather than silently running a useless
// best-of-N (Constitution IV: no silent fallback). votes==1 (the default) and votes>1
// with a positive temperature both load clean.
func TestLoadRejectsVotesWithoutTemperature(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
		errSubs []string // all must appear when wantErr
	}{
		{
			name:    "votes 3 at temperature 0 rejected naming both remedies",
			yaml:    "judge:\n  votes: 3\n",
			wantErr: true,
			errSubs: []string{"votes=3", "temperature=0", "raise temperature", "set votes: 1"},
		},
		{
			name:    "votes 5 at temperature 0 rejected naming both remedies",
			yaml:    "judge:\n  votes: 5\n",
			wantErr: true,
			errSubs: []string{"votes=5", "raise temperature", "set votes: 1"},
		},
		{
			name:    "votes 3 with temperature 0.7 loads clean",
			yaml:    "judge:\n  votes: 3\n  temperature: 0.7\n",
			wantErr: false,
		},
		{
			name:    "votes 1 at temperature 0 (the defaults) loads clean",
			yaml:    "judge:\n  votes: 1\n  temperature: 0\n",
			wantErr: false,
		},
		{
			name:    "omitted judge block (votes defaults to 1) loads clean",
			yaml:    "store: tempo\n",
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Load([]byte(tt.yaml))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				for _, sub := range tt.errSubs {
					if !strings.Contains(err.Error(), sub) {
						t.Fatalf("error %q does not contain %q", err.Error(), sub)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
		})
	}
}

func TestLoadHTTPTarget(t *testing.T) {
	tests := []struct {
		name        string
		yaml        string
		wantErr     bool
		wantErrSub  string
		wantURL     string
		wantMethod  string
		wantConc    int
		wantHeaders map[string]string
	}{
		{
			name: "valid http target loads with default concurrency 8",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      url: "http://localhost:8080/orders"
      method: POST
      headers:
        Content-Type: application/json
`,
			wantURL:     "http://localhost:8080/orders",
			wantMethod:  "POST",
			wantConc:    8,
			wantHeaders: map[string]string{"Content-Type": "application/json"},
		},
		{
			name: "http target without headers loads (headers optional)",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      url: "http://localhost:8080/orders"
      method: POST
`,
			wantURL:    "http://localhost:8080/orders",
			wantMethod: "POST",
			wantConc:   8,
		},
		{
			name: "http target missing url is a descriptive error",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      method: POST
`,
			wantErr:    true,
			wantErrSub: `target "checkout": http.url (one endpoint) or http.base_url (chain steps) is required when adapter is http`,
		},
		{
			name: "http target missing method is a descriptive error",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      url: "http://localhost:8080/orders"
`,
			wantErr:    true,
			wantErrSub: `target "checkout": http.method is required`,
		},
		{
			name: "http target whitespace-only url is a descriptive error",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      url: "   "
      method: POST
`,
			wantErr:    true,
			wantErrSub: `target "checkout": http.url (one endpoint) or http.base_url (chain steps) is required when adapter is http`,
		},
		{
			name: "http target whitespace-only method is a descriptive error",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      url: "http://localhost:8080/orders"
      method: "   "
`,
			wantErr:    true,
			wantErrSub: `target "checkout": http.method is required`,
		},
		{
			name: "http target trims surrounding whitespace on url and method",
			yaml: `
targets:
  checkout:
    adapter: http
    http:
      url: "  http://localhost:8080/orders  "
      method: "  POST  "
`,
			wantURL:    "http://localhost:8080/orders",
			wantMethod: "POST",
			wantConc:   8,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load([]byte(tt.yaml))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got := cfg.Targets["checkout"]
			if got.HTTP.URL != tt.wantURL {
				t.Errorf("URL = %q, want %q", got.HTTP.URL, tt.wantURL)
			}
			if got.HTTP.Method != tt.wantMethod {
				t.Errorf("Method = %q, want %q", got.HTTP.Method, tt.wantMethod)
			}
			if got.MaxConcurrency != tt.wantConc {
				t.Errorf("MaxConcurrency = %d, want %d", got.MaxConcurrency, tt.wantConc)
			}
			for k, v := range tt.wantHeaders {
				if got.HTTP.Headers[k] != v {
					t.Errorf("Headers[%q] = %q, want %q", k, got.HTTP.Headers[k], v)
				}
			}
		})
	}
}

// TestLoadHTTPBaseURL covers the load-time rules of http.base_url (feature 017), which
// are checked in a fixed order: a target that breaks two rules reports the earlier one.
func TestLoadHTTPBaseURL(t *testing.T) {
	t.Parallel()
	badURL := func(v string) string {
		return fmt.Sprintf(`target "api": http.base_url %q: expected an absolute http(s) URL with no query or fragment`, v)
	}
	tests := []struct {
		name    string
		adapter string // empty means http
		http    string
		want    string
		wantErr string
	}{
		{name: "base_url only", http: `base_url: "http://h:1/api/v2"`, want: "http://h:1/api/v2"},
		{name: "https is accepted", http: `base_url: "https://h"`, want: "https://h"},
		{name: "trailing slash is removed", http: `base_url: "http://h/"`, want: "http://h"},
		{name: "surrounding whitespace is removed", http: `base_url: "  http://h/api/ "`, want: "http://h/api"},
		{
			name: "both keys", http: `url: "http://h/a", method: GET, base_url: "http://h"`,
			wantErr: `target "api": http.url and http.base_url are mutually exclusive; set one`,
		},
		{
			name: "neither key", http: `method: GET`,
			wantErr: `target "api": http.url (one endpoint) or http.base_url (chain steps) is required when adapter is http`,
		},
		{
			name: "whitespace-only base_url counts as unset", http: `base_url: "  "`,
			wantErr: `target "api": http.url (one endpoint) or http.base_url (chain steps) is required when adapter is http`,
		},
		{
			name: "base_url with method", http: `base_url: "http://h", method: GET`,
			wantErr: `target "api": http.method "GET" is not used with http.base_url; each chain step names its method`,
		},
		{
			name: "method is reported before a bad base_url", http: `base_url: "h:1", method: GET`,
			wantErr: `target "api": http.method "GET" is not used with http.base_url; each chain step names its method`,
		},
		{name: "no scheme", http: `base_url: "localhost/api"`, wantErr: badURL("localhost/api")},
		{name: "other scheme", http: `base_url: "ftp://h"`, wantErr: badURL("ftp://h")},
		{name: "no host", http: `base_url: "http:///api"`, wantErr: badURL("http:///api")},
		{name: "unparsable", http: `base_url: "http://h:port"`, wantErr: badURL("http://h:port")},
		{name: "password", http: `base_url: "https://u:s3cret@h?x=1"`, wantErr: badURL("https://u:xxxxx@h?x=1")},
		{name: "password, unparsable", http: `base_url: "https://u:s3cret@h:port"`, wantErr: badURL("<redacted URL>")},
		{name: "password, no scheme", http: `base_url: "u:s3cret@h"`, wantErr: badURL("<redacted URL>")},
		{name: "query string", http: `base_url: "http://h?q=1"`, wantErr: badURL("http://h?q=1")},
		{name: "empty query string", http: `base_url: "http://h?"`, wantErr: badURL("http://h?")},
		{name: "fragment", http: `base_url: "http://h#f"`, wantErr: badURL("http://h#f")},
		// url.Parse drops an empty fragment, and the step path appended after "#" would
		// then never reach the server.
		{name: "empty fragment", http: `base_url: "http://h#"`, wantErr: badURL("http://h#")},
		{
			name: "adapter that is not http", adapter: "shell", http: `base_url: "http://h"`,
			wantErr: `target "api": http.base_url is set but adapter is "shell"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			adapter := cmp.Or(tt.adapter, "http")
			cfg, err := Load([]byte(fmt.Sprintf("targets:\n  api: { adapter: %s, http: { %s } }\n", adapter, tt.http)))
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("Load error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Targets["api"].HTTP.BaseURL; got != tt.want {
				t.Errorf("BaseURL = %q, want %q", got, tt.want)
			}
			// Load's result goes through Resolve again before it reaches the engine.
			again, err := Resolve(cfg)
			if err != nil {
				t.Fatalf("Resolve of a loaded config: %v", err)
			}
			c, err := again.Config()
			if err != nil {
				t.Fatalf("Config: %v", err)
			}
			if !reflect.DeepEqual(c, cfg) {
				t.Errorf("resolving twice changed the config:\n%+v\n%+v", cfg, c)
			}
		})
	}
}

// --- Feature 005 (D2): strict decode rejects unknown keys --------------------

// TestLoadRejectsUnknownKeys proves FR-004/SC-002: a misspelled or stray key at
// any nesting level is a hard, named error, not a silent fallback to defaults.
// One typo is injected per config section; the error must name the offending key.
func TestLoadRejectsUnknownKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yaml    string
		wantKey string // the offending key name must appear in the error
	}{
		{
			name:    "root-level typo",
			yaml:    "stroe: tempo\n",
			wantKey: "stroe",
		},
		{
			name:    "stray root key with no matching section",
			yaml:    "reporters: []\n",
			wantKey: "reporters",
		},
		{
			name:    "poll section typo",
			yaml:    "poll:\n  timout: 30s\n",
			wantKey: "timout",
		},
		{
			name:    "judge section typo",
			yaml:    "judge:\n  vote: 3\n",
			wantKey: "vote",
		},
		{
			name:    "tempo section typo",
			yaml:    "tempo:\n  endpont: http://localhost:3200\n",
			wantKey: "endpont",
		},
		{
			name:    "target typo",
			yaml:    "targets:\n  x:\n    adaptor: shell\n",
			wantKey: "adaptor",
		},
		{
			name:    "target http section typo",
			yaml:    "targets:\n  x:\n    adapter: http\n    http:\n      url: http://localhost:8080\n      mehtod: POST\n",
			wantKey: "mehtod",
		},
		{
			name:    "pricing wrong-case key (yaml.v3 is case-sensitive on tags)",
			yaml:    "pricing:\n  m: { inputPerMtok: 1.0, outputPerMTok: 1.0 }\n",
			wantKey: "inputPerMtok",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Load([]byte(tt.yaml))
			if err == nil {
				t.Fatalf("expected error for unknown key %q, got nil", tt.wantKey)
			}
			if !strings.Contains(err.Error(), tt.wantKey) {
				t.Fatalf("error %q does not name the offending key %q", err.Error(), tt.wantKey)
			}
		})
	}
}

// TestLoadValidConfigUnchangedUnderStrictDecode is the regression guard for the
// strict decode: a representative config that mirrors the real mentat.yaml (all
// documented sections, a shell target with a per-target run_timeout override, and
// an http target with headers) must still load and resolve its values unchanged.
func TestLoadValidConfigUnchangedUnderStrictDecode(t *testing.T) {
	t.Parallel()
	data := []byte(`
tempo: { endpoint: "http://localhost:3200" }
otlpEndpoint: "http://localhost:4318"
poll: { interval: "200ms", timeout: "30s", stableFor: 3, searchLimit: 100 }
run_timeout: 5m
kill_grace: 7s
targets:
  research-agent:
    adapter: shell
    command: ["go", "run", "./cmd"]
    run_timeout: 2s
  checkout:
    adapter: http
    max_concurrency: 8
    http:
      url: "http://localhost:8080/orders"
      method: POST
      headers:
        Content-Type: application/json
`)
	cfg, err := Load(data)
	if err != nil {
		t.Fatalf("Load valid config: %v", err)
	}
	if cfg.Tempo.Endpoint != "http://localhost:3200" {
		t.Errorf("Tempo.Endpoint = %q, want %q", cfg.Tempo.Endpoint, "http://localhost:3200")
	}
	if cfg.Poll.SearchLimit != 100 {
		t.Errorf("Poll.SearchLimit = %d, want 100", cfg.Poll.SearchLimit)
	}
	shell := cfg.Targets["research-agent"]
	if shell.Adapter != "shell" {
		t.Errorf("research-agent Adapter = %q, want shell", shell.Adapter)
	}
	wantShellBudget := RunBudget{Timeout: 2 * time.Second, Unbounded: false, KillGrace: 7 * time.Second}
	if shell.Budget != wantShellBudget {
		t.Errorf("research-agent Budget = %+v, want %+v", shell.Budget, wantShellBudget)
	}
	http := cfg.Targets["checkout"]
	if http.Adapter != "http" {
		t.Errorf("checkout Adapter = %q, want http", http.Adapter)
	}
	if http.HTTP.Headers["Content-Type"] != "application/json" {
		t.Errorf("checkout Content-Type header = %q, want application/json", http.HTTP.Headers["Content-Type"])
	}
}

// TestLoadAbsentOptionalKeysApplyDefaults proves absence is not an unknown key: a
// minimal config, and an empty document, both load and receive documented defaults
// (store->tempo, poll.searchLimit->100, judge defaults, and a resolved budget).
func TestLoadAbsentOptionalKeysApplyDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		yaml string
	}{
		{name: "minimal shell target", yaml: "targets:\n  a: { adapter: shell, command: [\"true\"] }\n"},
		{name: "empty document", yaml: ""},
		{name: "comment-only document", yaml: "# nothing here\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Store != "tempo" {
				t.Errorf("Store = %q, want tempo (default)", cfg.Store)
			}
			if cfg.Poll.SearchLimit != 100 {
				t.Errorf("Poll.SearchLimit = %d, want 100 (default)", cfg.Poll.SearchLimit)
			}
			if cfg.Judge.Backend != "claude" || cfg.Judge.Model != "claude-haiku-4-5" || cfg.Judge.Votes != 1 {
				t.Errorf("Judge = %+v, want defaults {claude claude-haiku-4-5 1 0}", cfg.Judge)
			}
			wantSuite := RunBudget{Timeout: DefaultRunTimeout, Unbounded: false, KillGrace: DefaultKillGrace}
			if cfg.Budget != wantSuite {
				t.Errorf("suite Budget = %+v, want %+v (defaults)", cfg.Budget, wantSuite)
			}
		})
	}
}

// TestLoadRepoMentatYAML is the CRITICAL regression guard: the repo's own
// mentat.yaml must still parse under strict decode. If a real key drifts from the
// structs, this fails loudly here instead of at `mentat run`.
func TestLoadRepoMentatYAML(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "mentat.yaml"))
	if err != nil {
		t.Skipf("mentat.yaml not found (%v); skipping repo-config regression guard", err)
	}
	if _, err := Load(data); err != nil {
		t.Fatalf("repo mentat.yaml must parse under strict decode: %v", err)
	}
}

// --- Feature 003: run lifecycle budget (run_timeout / kill_grace) ------------

func TestLoadResolvesRunBudget(t *testing.T) {
	const defTimeout = 5 * time.Minute
	const defGrace = 10 * time.Second

	tests := []struct {
		name       string
		yaml       string
		wantSuite  RunBudget
		wantTarget RunBudget // resolved budget for target "a"
	}{
		{
			name: "omitted keys apply documented defaults and target inherits",
			yaml: `
targets:
  a: { adapter: shell, command: ["true"] }
`,
			wantSuite:  RunBudget{Timeout: defTimeout, Unbounded: false, KillGrace: defGrace},
			wantTarget: RunBudget{Timeout: defTimeout, Unbounded: false, KillGrace: defGrace},
		},
		{
			name: "explicit suite values resolve and target inherits",
			yaml: `
run_timeout: 2m
kill_grace: 3s
targets:
  a: { adapter: shell, command: ["true"] }
`,
			wantSuite:  RunBudget{Timeout: 2 * time.Minute, Unbounded: false, KillGrace: 3 * time.Second},
			wantTarget: RunBudget{Timeout: 2 * time.Minute, Unbounded: false, KillGrace: 3 * time.Second},
		},
		{
			name: "suite unbounded opt-in propagates to target",
			yaml: `
run_timeout: unbounded
targets:
  a: { adapter: shell, command: ["true"] }
`,
			wantSuite:  RunBudget{Timeout: 0, Unbounded: true, KillGrace: defGrace},
			wantTarget: RunBudget{Timeout: 0, Unbounded: true, KillGrace: defGrace},
		},
		{
			name: "per-target override wins over suite; kill_grace from suite",
			yaml: `
run_timeout: 5m
kill_grace: 7s
targets:
  a: { adapter: shell, command: ["true"], run_timeout: 10m }
`,
			wantSuite:  RunBudget{Timeout: defTimeout, Unbounded: false, KillGrace: 7 * time.Second},
			wantTarget: RunBudget{Timeout: 10 * time.Minute, Unbounded: false, KillGrace: 7 * time.Second},
		},
		{
			name: "per-target unbounded override while suite is bounded",
			yaml: `
run_timeout: 5m
targets:
  a: { adapter: shell, command: ["true"], run_timeout: unbounded }
`,
			wantSuite:  RunBudget{Timeout: defTimeout, Unbounded: false, KillGrace: defGrace},
			wantTarget: RunBudget{Timeout: 0, Unbounded: true, KillGrace: defGrace},
		},
		{
			name: "per-target bounded override while suite is unbounded",
			yaml: `
run_timeout: unbounded
targets:
  a: { adapter: shell, command: ["true"], run_timeout: 30s }
`,
			wantSuite:  RunBudget{Timeout: 0, Unbounded: true, KillGrace: defGrace},
			wantTarget: RunBudget{Timeout: 30 * time.Second, Unbounded: false, KillGrace: defGrace},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Budget != tt.wantSuite {
				t.Fatalf("suite Budget = %+v, want %+v", cfg.Budget, tt.wantSuite)
			}
			got := cfg.Targets["a"].Budget
			if got != tt.wantTarget {
				t.Fatalf("target %q Budget = %+v, want %+v", "a", got, tt.wantTarget)
			}
		})
	}
}

// --- Feature 008: per-target completeness block -----------------------------

// TestLoadCompletenessMode pins the per-target completeness.mode config contract
// (feature 008, data-model config.Target additive): an omitted block or an empty
// mode resolves to "settle" (the default), "strict" is accepted verbatim, and any
// other value is a hard load error naming the target and the offending value
// (contracts §4, Constitution IV — no silent fallback to a default mode).
func TestLoadCompletenessMode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		yaml     string
		wantMode string
		wantErr  bool
		errExact string // exact error when wantErr
	}{
		{
			name:     "omitted completeness block defaults to settle",
			yaml:     "targets:\n  a: { adapter: shell, command: [\"true\"] }\n",
			wantMode: "settle",
		},
		{
			name:     "block present but mode omitted defaults to settle",
			yaml:     "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: { settle: 2s }\n",
			wantMode: "settle",
		},
		{
			name:     "explicit settle mode preserved",
			yaml:     "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: { mode: settle }\n",
			wantMode: "settle",
		},
		{
			name:     "explicit strict mode preserved",
			yaml:     "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: { mode: strict }\n",
			wantMode: "strict",
		},
		{
			name:     "unknown mode is a hard error naming target and value",
			yaml:     "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: { mode: eventual }\n",
			wantErr:  true,
			errExact: `target "a": completeness.mode must be "settle", "strict" or "ledger", got "eventual"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Load([]byte(tt.yaml))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantErr {
				if err.Error() != tt.errExact {
					t.Fatalf("error = %q, want exactly %q", err.Error(), tt.errExact)
				}
				return
			}
			if got := cfg.Targets["a"].Completeness.Mode; got != tt.wantMode {
				t.Fatalf("Completeness.Mode = %q, want %q", got, tt.wantMode)
			}
		})
	}
}

// TestLoadCompletenessLedger pins completeness mode "ledger": it is accepted on any
// adapter, carries NO settle window (no kind-default is applied — time never decides a
// ledger conclusion), and any settle value written alongside it, raw or resolved,
// zero or not, is a hard load error naming the target and the value.
func TestLoadCompletenessLedger(t *testing.T) {
	t.Parallel()
	const shell = "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: "
	const http = "targets:\n  a:\n    adapter: http\n    http: { url: \"http://x\", method: POST }\n    completeness: "
	tests := []struct {
		name     string
		yaml     string
		errExact string
	}{
		{name: "shell ledger has no settle window", yaml: shell + "{ mode: ledger }\n"},
		{name: "http ledger has no settle window (no 5s default)", yaml: http + "{ mode: ledger }\n"},
		{
			name:     "ledger with a settle value is refused",
			yaml:     http + "{ mode: ledger, settle: 5s }\n",
			errExact: `target "a": completeness.settle "5s" is not allowed with mode "ledger" (ledger mode concludes on the closed ledger, not a window); remove settle`,
		},
		{
			name:     "ledger with an explicit zero settle is refused too",
			yaml:     shell + "{ mode: ledger, settle: 0s }\n",
			errExact: `target "a": completeness.settle "0s" is not allowed with mode "ledger" (ledger mode concludes on the closed ledger, not a window); remove settle`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Load([]byte(tt.yaml))
			if tt.errExact != "" {
				if err == nil || err.Error() != tt.errExact {
					t.Fatalf("error = %v, want exactly %q", err, tt.errExact)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got := cfg.Targets["a"].Completeness
			if got.Mode != "ledger" || got.Settle != 0 {
				t.Fatalf("Completeness = %+v, want mode ledger with zero settle", got)
			}
		})
	}
}

// TestResolveCompletenessLedgerCodePath pins the code-path half: a resolved Settle
// written in code alongside mode "ledger" is refused, and an already-resolved ledger
// block resolves again unchanged (idempotency).
func TestResolveCompletenessLedgerCodePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		in       Completeness
		errExact string
	}{
		{name: "resolved ledger block is idempotent", in: Completeness{Mode: "ledger"}},
		{
			name:     "resolved settle alongside ledger is refused",
			in:       Completeness{Mode: "ledger", Settle: 2 * time.Second},
			errExact: `target "a": Completeness.Settle 2s is not allowed with mode "ledger" (ledger mode concludes on the closed ledger, not a window); remove it`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := resolveCompleteness("a", "http", tt.in)
			if tt.errExact != "" {
				if err == nil || err.Error() != tt.errExact {
					t.Fatalf("error = %v, want exactly %q", err, tt.errExact)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveCompleteness: %v", err)
			}
			if got != tt.in {
				t.Fatalf("resolveCompleteness = %+v, want unchanged %+v", got, tt.in)
			}
		})
	}
}

// TestLoadCompletenessSettle pins the completeness.settle duration contract
// (feature 008, contracts §4): an explicit Go-duration string resolves to that
// window, zero is allowed, an unparsable value is a hard load error wrapping the
// parse error, and a negative value is a hard load error naming the target and the
// value (Constitution IV — no silent fallback to a default window).
func TestLoadCompletenessSettle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		settle     string // the completeness.settle YAML value
		wantSettle time.Duration
		wantErr    bool
		errSubs    []string // all must appear when wantErr
	}{
		{name: "explicit 3s resolves", settle: "3s", wantSettle: 3 * time.Second},
		{name: "explicit 750ms resolves", settle: "750ms", wantSettle: 750 * time.Millisecond},
		{name: "zero is allowed (no error)", settle: "0s", wantSettle: 0},
		{
			name:    "unparsable value wraps the parse error naming the target",
			settle:  "banana",
			wantErr: true,
			errSubs: []string{`target "a": completeness.settle:`, "banana"},
		},
		{
			name:    "negative value is rejected naming target and value",
			settle:  "-5s",
			wantErr: true,
			errSubs: []string{`target "a": completeness.settle: must be >= 0, got -5s`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			yaml := "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness:\n      mode: settle\n      settle: " + tt.settle + "\n"
			cfg, err := Load([]byte(yaml))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantErr {
				for _, sub := range tt.errSubs {
					if !strings.Contains(err.Error(), sub) {
						t.Fatalf("error %q does not contain %q", err.Error(), sub)
					}
				}
				return
			}
			if got := cfg.Targets["a"].Completeness.Settle; got != tt.wantSettle {
				t.Fatalf("Completeness.Settle = %v, want %v", got, tt.wantSettle)
			}
		})
	}
}

// TestLoadCompletenessKindDefaults pins the adapter kind-default settle window
// (feature 008, contracts §1): when the completeness block omits settle, the shell
// (spawned) adapter resolves to 2s and http (request-scoped) to 5s. An explicit
// settle overrides the kind-default, and the default applies even in strict mode.
// mcp/grpc are a documented forward-mapping only — no driver implements them — so
// their defaults are intentionally NOT asserted here (no speculative surface).
func TestLoadCompletenessKindDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		yaml       string
		wantSettle time.Duration
	}{
		{
			name:       "shell with no completeness block defaults to 2s",
			yaml:       "targets:\n  a: { adapter: shell, command: [\"true\"] }\n",
			wantSettle: 2 * time.Second,
		},
		{
			name:       "http with no completeness block defaults to 5s",
			yaml:       "targets:\n  a:\n    adapter: http\n    http: { url: \"http://localhost:8080\", method: GET }\n",
			wantSettle: 5 * time.Second,
		},
		{
			name:       "shell strict mode with settle omitted still gets the 2s default",
			yaml:       "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: { mode: strict }\n",
			wantSettle: 2 * time.Second,
		},
		{
			name:       "explicit settle overrides the shell kind-default",
			yaml:       "targets:\n  a:\n    adapter: shell\n    command: [\"true\"]\n    completeness: { settle: 1s }\n",
			wantSettle: 1 * time.Second,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Load([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Targets["a"].Completeness.Settle; got != tt.wantSettle {
				t.Fatalf("Completeness.Settle = %v, want %v", got, tt.wantSettle)
			}
		})
	}
}

func TestLoadRejectsBadLifecycleConfig(t *testing.T) {
	tests := []struct {
		name       string
		yaml       string
		wantErrSub []string // all substrings must appear
	}{
		{
			name:       "suite run_timeout typo is a parse error",
			yaml:       `run_timeout: foo`,
			wantErrSub: []string{"run_timeout", "foo"},
		},
		{
			name: "per-target run_timeout typo names the target",
			yaml: `
targets:
  a: { adapter: shell, command: ["true"], run_timeout: nope }
`,
			wantErrSub: []string{"run_timeout", "a", "nope"},
		},
		{
			name:       "zero kill_grace is rejected (must be > 0)",
			yaml:       `kill_grace: 0s`,
			wantErrSub: []string{"kill_grace"},
		},
		{
			name:       "negative kill_grace is rejected",
			yaml:       `kill_grace: -5s`,
			wantErrSub: []string{"kill_grace"},
		},
		{
			name:       "kill_grace typo is a parse error",
			yaml:       `kill_grace: soon`,
			wantErrSub: []string{"kill_grace", "soon"},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load([]byte(tt.yaml))
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			for _, sub := range tt.wantErrSub {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q does not contain %q", err.Error(), sub)
				}
			}
		})
	}
}
