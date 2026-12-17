package ctl

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thetonymaster/mentat/internal/genai"
	"github.com/thetonymaster/mentat/internal/store"
	"github.com/thetonymaster/mentat/internal/trace"
)

// formatErrWriter always fails on Write (reuse pattern from run_test.go).
type formatErrWriter struct{}

func (formatErrWriter) Write(_ []byte) (int, error) {
	return 0, errors.New("write: disk full")
}

func sampleForest() *trace.Trace {
	root := &trace.Span{ID: "1", Name: "invoke_agent researchbot",
		Attrs: map[string]string{genai.Op: genai.OpInvokeAgent, genai.InTokens: "1200", genai.OutTokens: "600"}}
	t1 := &trace.Span{ID: "2", ParentID: "1", Name: "execute_tool search",
		Attrs: map[string]string{genai.Op: genai.OpExecuteTool, genai.ToolName: "search"}}
	t2 := &trace.Span{ID: "3", ParentID: "1", Name: "execute_tool summarize",
		Attrs: map[string]string{genai.Op: genai.OpExecuteTool, genai.ToolName: "summarize"}}
	return &trace.Trace{RunID: "r1", Roots: []*trace.Span{root}, Spans: []*trace.Span{root, t1, t2}}
}

func TestFormatForest(t *testing.T) {
	tests := []struct {
		name     string
		tr       *trace.Trace
		wantSubs []string
	}{
		{
			name:     "nil trace prints marker",
			tr:       nil,
			wantSubs: []string{"(no trace)"},
		},
		{
			name:     "empty trace prints header with zero counts",
			tr:       &trace.Trace{RunID: "r0"},
			wantSubs: []string{"r0", "0 spans"},
		},
		{
			name: "happy path shows root, children, and token counts",
			tr:   sampleForest(),
			wantSubs: []string{
				"invoke_agent researchbot",
				"execute_tool search",
				"execute_tool summarize",
				"in=1200",
				"out=600",
			},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("FormatForest panicked: %v", r)
				}
			}()
			var b bytes.Buffer
			if err := FormatForest(tt.tr, &b); err != nil {
				t.Fatalf("FormatForest returned unexpected error: %v", err)
			}
			out := b.String()
			for _, want := range tt.wantSubs {
				if !strings.Contains(out, want) {
					t.Fatalf("FormatForest output missing %q in:\n%s", want, out)
				}
			}
		})
	}

	t.Run("write error on nil trace is returned", func(t *testing.T) {
		err := FormatForest(nil, formatErrWriter{})
		if err == nil {
			t.Fatal("expected error from failing writer, got nil")
		}
		if !strings.Contains(err.Error(), "ctl:") {
			t.Fatalf("error missing 'ctl:' prefix, got: %v", err)
		}
	})

	t.Run("write error on forest header is returned", func(t *testing.T) {
		err := FormatForest(sampleForest(), formatErrWriter{})
		if err == nil {
			t.Fatal("expected error from failing writer, got nil")
		}
		if !strings.Contains(err.Error(), "ctl:") {
			t.Fatalf("error missing 'ctl:' prefix, got: %v", err)
		}
	})
}

// boundedWriter accepts max writes and then fails, so a
// FormatForest regression that recurses forever fails a test instead of hanging
// it or exhausting memory.
type boundedWriter struct {
	bytes.Buffer
	max int
}

var errWriteLimit = errors.New("write limit exceeded")

func (w *boundedWriter) Write(p []byte) (int, error) {
	if w.max <= 0 {
		return 0, errWriteLimit
	}
	w.max--
	return w.Buffer.Write(p)
}

// TestFormatForestSpanLines pins the rendered tree itself: each span appears
// exactly once, at its depth, including spans whose IDs are empty.
func TestFormatForestSpanLines(t *testing.T) {
	t.Parallel()
	loaded := func(t *testing.T, data string) *trace.Trace {
		t.Helper()
		tr, err := store.LoadFixture([]byte(data))
		if err != nil {
			t.Fatalf("LoadFixture: %v", err)
		}
		return tr
	}
	tests := []struct {
		name string
		tr   func(t *testing.T) *trace.Trace
		want []string
	}{
		{
			name: "lone root without an id prints once",
			tr: func(*testing.T) *trace.Trace {
				root := &trace.Span{Name: "root"}
				return &trace.Trace{RunID: "r", Roots: []*trace.Span{root}, Spans: []*trace.Span{root}}
			},
			want: []string{"+- root"},
		},
		{
			name: "two roots without ids are siblings, not each other's children",
			tr: func(*testing.T) *trace.Trace {
				a, b := &trace.Span{Name: "a"}, &trace.Span{Name: "b"}
				return &trace.Trace{RunID: "r", Roots: []*trace.Span{a, b}, Spans: []*trace.Span{a, b}}
			},
			want: []string{"+- a", "+- b"},
		},
		{
			name: "loaded fixture with repeated names prints each span at its depth",
			tr: func(t *testing.T) *trace.Trace {
				return loaded(t, `{"spans":[
					{"name":"root","parentIndex":-1},
					{"name":"chat","parentIndex":0},
					{"name":"chat","parentIndex":0},
					{"name":"tool-of-second","parentIndex":2},
					{"name":"tool-of-first","parentIndex":1},
					{"name":"other-root","parentIndex":-1}]}`)
			},
			want: []string{
				"+- root",
				"  +- chat",
				"    +- tool-of-first",
				"  +- chat",
				"    +- tool-of-second",
				"+- other-root",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := &boundedWriter{max: 50}
			if err := FormatForest(tt.tr(t), w); err != nil {
				t.Fatalf("FormatForest: %v (after %d bytes)", err, w.Len())
			}
			_, body, ok := strings.Cut(w.String(), "\n\n")
			if !ok {
				t.Fatalf("no header/body separator in:\n%s", w.String())
			}
			got := strings.Split(strings.TrimRight(body, "\n"), "\n")
			if !slices.Equal(got, tt.want) {
				t.Errorf("span lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// TestFormatForestRejectsCycle pins the defence for stores that return malformed
// parentage: a span that is its own ancestor is a descriptive error, reported
// before anything is printed, whether or not a root reaches the cycle.
func TestFormatForestRejectsCycle(t *testing.T) {
	t.Parallel()
	span := func(id, parent string) *trace.Span {
		return &trace.Span{ID: id, ParentID: parent, Name: "name-" + id}
	}
	forest := func(roots int, spans ...*trace.Span) *trace.Trace {
		return &trace.Trace{RunID: "run-9", Roots: spans[:roots], Spans: spans}
	}
	tests := []struct {
		name string
		tr   *trace.Trace
	}{
		{name: "root is its own parent", tr: forest(1, span("a", "a"))},
		{name: "root is a descendant of its own child", tr: forest(1, span("a", "b"), span("b", "a"))},
		{name: "child shares its parent's id", tr: forest(1, span("a", ""), span("a", "a"))},
		{name: "cycle no root reaches", tr: forest(1, span("r", ""), span("a", "b"), span("b", "a"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := &boundedWriter{max: 50}
			err := FormatForest(tt.tr, w)
			if err == nil {
				t.Fatalf("want a cycle error, got nil with output:\n%s", w.String())
			}
			if errors.Is(err, errWriteLimit) {
				t.Fatalf("FormatForest recursed until the writer failed: %v", err)
			}
			for _, sub := range []string{"ctl:", "run-9", `"name-a"`, `"a"`, "own ancestor"} {
				if !strings.Contains(err.Error(), sub) {
					t.Errorf("error %q does not contain %q", err, sub)
				}
			}
			if w.Len() != 0 {
				t.Errorf("want no partial output, got:\n%s", w.String())
			}
		})
	}
}

func TestFormatTools(t *testing.T) {
	tests := []struct {
		name     string
		tr       *trace.Trace
		wantSubs []string
	}{
		{
			name:     "nil trace prints marker",
			tr:       nil,
			wantSubs: []string{"(no trace)"},
		},
		{
			name:     "empty trace prints zero tool calls",
			tr:       &trace.Trace{RunID: "r0"},
			wantSubs: []string{"r0", "0 tool call"},
		},
		{
			name: "happy path lists tools in sequence",
			tr:   sampleForest(),
			wantSubs: []string{
				"1. search",
				"2. summarize",
			},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("FormatTools panicked: %v", r)
				}
			}()
			var b bytes.Buffer
			if err := FormatTools(tt.tr, &b); err != nil {
				t.Fatalf("FormatTools returned unexpected error: %v", err)
			}
			out := b.String()
			for _, want := range tt.wantSubs {
				if !strings.Contains(out, want) {
					t.Fatalf("FormatTools output missing %q in:\n%s", want, out)
				}
			}
		})
	}

	t.Run("write error on nil trace is returned", func(t *testing.T) {
		err := FormatTools(nil, formatErrWriter{})
		if err == nil {
			t.Fatal("expected error from failing writer, got nil")
		}
		if !strings.Contains(err.Error(), "ctl:") {
			t.Fatalf("error missing 'ctl:' prefix, got: %v", err)
		}
	})

	t.Run("write error on tools header is returned", func(t *testing.T) {
		err := FormatTools(sampleForest(), formatErrWriter{})
		if err == nil {
			t.Fatal("expected error from failing writer, got nil")
		}
		if !strings.Contains(err.Error(), "ctl:") {
			t.Fatalf("error missing 'ctl:' prefix, got: %v", err)
		}
	})
}

// serviceForest builds a trace where each span carries a service.name resource
// attr and a real Start, so ServiceSequence orders them first-seen.
func serviceForest(run string, services ...string) *trace.Trace {
	tr := &trace.Trace{RunID: run}
	base := time.Unix(0, 0)
	for i, name := range services {
		s := &trace.Span{
			ID:    run + string(rune('a'+i)),
			Name:  "POST",
			Start: base.Add(time.Duration(i) * time.Millisecond),
			Attrs: map[string]string{"service.name": name},
		}
		tr.Spans = append(tr.Spans, s)
	}
	return tr
}

func TestFormatServices(t *testing.T) {
	tests := []struct {
		name     string
		tr       *trace.Trace
		wantSubs []string
		wantErr  bool
	}{
		{
			name:     "nil trace prints marker",
			tr:       nil,
			wantSubs: []string{"(no trace)"},
		},
		{
			name:     "lists distinct services in first-seen order",
			tr:       serviceForest("r1", "auth", "inventory", "payment", "notify"),
			wantSubs: []string{"4 service call", "1. auth", "2. inventory", "3. payment", "4. notify"},
		},
		{
			name:    "span missing service.name is a hard error",
			tr:      &trace.Trace{RunID: "r2", Spans: []*trace.Span{{Name: "POST", Attrs: map[string]string{}}}},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			err := FormatServices(tt.tr, &b)
			if (err != nil) != tt.wantErr {
				t.Fatalf("FormatServices err=%v wantErr=%v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			for _, want := range tt.wantSubs {
				if !strings.Contains(b.String(), want) {
					t.Fatalf("output missing %q in:\n%s", want, b.String())
				}
			}
		})
	}

	t.Run("write error on nil trace is returned", func(t *testing.T) {
		err := FormatServices(nil, formatErrWriter{})
		if err == nil {
			t.Fatal("expected error from failing writer, got nil")
		}
		if !strings.Contains(err.Error(), "ctl:") {
			t.Fatalf("error missing 'ctl:' prefix, got: %v", err)
		}
	})

	t.Run("write error on services header is returned", func(t *testing.T) {
		err := FormatServices(serviceForest("r1", "auth", "inventory"), formatErrWriter{})
		if err == nil {
			t.Fatal("expected error from failing writer, got nil")
		}
		if !strings.Contains(err.Error(), "ctl:") {
			t.Fatalf("error missing 'ctl:' prefix, got: %v", err)
		}
	})
}
