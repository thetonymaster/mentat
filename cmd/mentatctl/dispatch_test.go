package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFileStoreConfig writes a config that replays the committed fixtures in
// testdata/traces/<lab> through the "file" store: no network, no SUT.
func writeFileStoreConfig(t *testing.T, lab string) string {
	t.Helper()
	fix, err := filepath.Abs(filepath.Join("..", "..", "testdata", "traces", lab))
	if err != nil {
		t.Fatalf("fixture dir: %v", err)
	}
	cfg := filepath.Join(t.TempDir(), "mentat.yaml")
	body := "store: file\nstorePath: " + fix + "\npoll: { interval: \"10ms\", stableFor: 1, timeout: \"1s\" }\ntargets: {}\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return cfg
}

// TestDispatch pins dispatch's observable behaviour (stdout and error text) for
// every verb, so a refactor cannot change what mentatctl prints unnoticed.
func TestDispatch(t *testing.T) {
	t.Parallel()
	agent := writeFileStoreConfig(t, "researchbot")
	service := writeFileStoreConfig(t, "orderflow")
	feature := filepath.Join("..", "..", "features", "research_agent.feature")
	tests := []struct {
		name        string
		domain, sub string
		rest        []string
		wantOut     string // exact stdout, unless wantContains is set
		wantContain string // substring of stdout (long godog output)
		wantErr     string // exact error text; "" = success
	}{
		{
			name: "agent trace", domain: "agent", sub: "trace", rest: []string{"--config", agent, "happy"},
			wantOut: "Run happy (7 spans, 1 root trace(s))\n\n+- invoke_agent researchbot in=1200 out=600\n  +- chat claude-x\n  +- execute_tool search tool=search\n  +- execute_tool fetch_doc tool=fetch_doc\n  +- chat claude-x\n  +- execute_tool summarize tool=summarize\n  +- chat claude-x\n",
		},
		{
			name: "agent tools", domain: "agent", sub: "tools", rest: []string{"--config", agent, "happy"},
			wantOut: "Run happy: 3 tool call(s)\n 1. search\n 2. fetch_doc\n 3. summarize\n",
		},
		{
			name: "agent diff", domain: "agent", sub: "diff", rest: []string{"--config", agent, "happy", "extra_tool"},
			wantOut: "A=happy  B=extra_tool\n 1   A:search          B:search\n 2   A:fetch_doc       B:fetch_doc\n 3 ≠ A:summarize       B:delete_record\n 4 ≠ A:—               B:summarize\n",
		},
		{
			name: "service services", domain: "service", sub: "services", rest: []string{"--config", service, "happy"},
			wantOut: "Run happy: 5 service call(s)\n 1. gateway\n 2. auth\n 3. inventory\n 4. payment\n 5. notify\n",
		},
		{
			name: "service diff", domain: "service", sub: "diff", rest: []string{"--config", service, "happy", "inventory_out"},
			wantOut: "A=happy  B=inventory_out\n 1   A:gateway         B:gateway\n 2   A:auth            B:auth\n 3   A:inventory       B:inventory\n 4 ≠ A:payment         B:—\n 5 ≠ A:notify          B:—\n",
		},
		{
			name: "service services on agent fixture", domain: "service", sub: "services", rest: []string{"--config", agent, "happy"},
			wantErr: `ctl: format services run happy: sequence: span[0] ("invoke_agent researchbot") missing service.name`,
		},
		{
			name: "agent replay", domain: "agent", sub: "replay", rest: []string{"--config", agent, "--feature", feature, "happy"},
			wantContain: "Research agent behaviour",
			wantErr:     "replay: feature failed against run happy (status 1)",
		},
		{
			name: "replay without feature", domain: "agent", sub: "replay", rest: []string{"--config", agent, "happy"},
			wantErr: "replay: --feature is required to re-evaluate a run",
		},
		{
			name: "trace without id", domain: "agent", sub: "trace", rest: []string{"--config", agent},
			wantErr: "trace: need a run id (or --last)",
		},
		{
			name: "diff with one id", domain: "agent", sub: "diff", rest: []string{"--config", agent, "happy"},
			wantErr: "diff: need two run ids",
		},
		{
			name: "unsupported flag", domain: "agent", sub: "trace", rest: []string{"--config", agent, "--feature", "x", "happy"},
			wantErr: `flag "--feature" is not supported by the "trace" command`,
		},
		{
			name: "verb outside domain", domain: "agent", sub: "services", rest: []string{"--config", agent, "happy"},
			wantErr: `verb "services" is only valid for the service domain`,
		},
		{
			name: "run unknown target", domain: "agent", sub: "run", rest: []string{"--config", agent, "--target", "nope", "--prompt", "hi"},
			wantErr: `ctl: drive target "nope" with args [--prompt hi]: engine: unknown target "nope"`,
		},
		{
			name: "run prompt and prompt-file", domain: "agent", sub: "run", rest: []string{"--config", agent, "--target", "nope", "--prompt", "hi", "--prompt-file", "x"},
			wantErr: "--prompt and --prompt-file are mutually exclusive",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := dispatch(tt.domain, tt.sub, tt.rest, &out)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("dispatch: unexpected error: %v", err)
			case tt.wantErr != "" && err == nil:
				t.Fatalf("dispatch: want error %q, got nil (stdout %q)", tt.wantErr, out.String())
			case tt.wantErr != "" && err.Error() != tt.wantErr:
				t.Errorf("error = %q\n want  %q", err.Error(), tt.wantErr)
			}
			if tt.wantContain != "" {
				if !strings.Contains(out.String(), tt.wantContain) {
					t.Errorf("stdout lacks %q:\n%s", tt.wantContain, out.String())
				}
				return
			}
			if out.String() != tt.wantOut {
				t.Errorf("stdout = %q\n want   %q", out.String(), tt.wantOut)
			}
		})
	}
}
