package steps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
)

// fakeClock moves only when a poll waits. It starts far from the real time, because the
// real deadlines of the requests must not depend on what it shows.
type fakeClock struct {
	at    time.Time
	waits []time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{at: time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)}
}

func (c *fakeClock) now() time.Time { return c.at }

func (c *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.waits = append(c.waits, d)
	c.at = c.at.Add(d)
	return nil
}

// reply is one answer of a pollServer.
type reply struct {
	status int
	body   string
}

// Statuses of replies that are not responses.
const (
	hang = 0  // never comes
	drop = -1 // the connection is closed instead
)

// pollServer answers with its replies in order, and then with the last one again.
type pollServer struct {
	*httptest.Server
	mu   sync.Mutex
	seen []*http.Request
}

func newPollServer(t *testing.T, replies ...reply) *pollServer {
	t.Helper()
	s := &pollServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen = append(s.seen, r)
		next := replies[min(len(s.seen), len(replies))-1]
		s.mu.Unlock()
		if next.status == hang {
			<-r.Context().Done()
			return
		}
		if next.status == drop {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(next.status)
		_, _ = io.WriteString(w, next.body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *pollServer) requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

// pollWorld is a world whose polls run on a fake clock.
func pollWorld(t *testing.T, srv *pollServer, edit func(*config.Target)) (*world, *fakeClock) {
	t.Helper()
	w := worldOn(t, srv.URL, edit, 0, nil, nil)
	clock := newFakeClock()
	w.now, w.sleep = clock.now, clock.sleep
	return w, clock
}

func TestPollStopsAtTheFirstResponseThatMeetsTheCondition(t *testing.T) {
	t.Parallel()
	const ms = time.Millisecond
	pending, shipped := reply{200, `{"status":"pending"}`}, reply{200, `{"status":"shipped"}`}
	tests := []struct {
		name     string
		replies  []reply
		cond     string // empty means body.status == "shipped"
		attempts int
	}{
		{name: "first response", replies: []reply{shipped}, attempts: 1},
		{name: "third response", replies: []reply{pending, pending, shipped, pending}, attempts: 3},
		{name: "after a 404 that has no such body", replies: []reply{{404, `not found`}, {503, ``}, shipped}, attempts: 3},
		{name: "a non-2xx response that meets it", replies: []reply{pending, {404, `gone`}}, cond: `status == 404`, attempts: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newPollServer(t, tt.replies...)
			w, clock := pollWorld(t, srv, nil)
			cond := tt.cond
			if cond == "" {
				cond = `body.status == "shipped"`
			}
			if err := w.poll("GET", "/a", "200ms", "20s", cond); err != nil {
				t.Fatalf("poll: %v", err)
			}
			if got := len(srv.requests()); got != tt.attempts {
				t.Errorf("%d attempts, want %d", got, tt.attempts)
			}
			if want := slices.Repeat([]time.Duration{200 * ms}, tt.attempts-1); !slices.Equal(clock.waits, want) {
				t.Errorf("waits = %v, want %v", clock.waits, want)
			}
			met := tt.replies[tt.attempts-1]
			if len(w.evs) != 1 || w.calls != 1 {
				t.Fatalf("%d samples and %d calls, want one of each", len(w.evs), w.calls)
			}
			if ev := w.evs[0]; ev.RunID != "r" || ev.Failed || ev.Output.Status != met.status || string(ev.Output.Body) != met.body || string(w.ev.Output.Body) != met.body {
				t.Errorf("evidence = %+v, want the response %+v of run r", ev, met)
			}
		})
	}
}

// TestPollFailures covers how a poll ends without a response that meets its condition.
// Every row polls each 200ms within 1s on the fake clock, unless it says otherwise.
func TestPollFailures(t *testing.T) {
	t.Parallel()
	pending := reply{200, `{"status":"pending"}`}
	long := strings.Repeat("x", 511) + `"tail`
	tests := []struct {
		name          string
		replies       []reply
		every, within string // empty means 200ms and 1s
		cond          string // empty means body.status == "shipped"
		setup         func(w *world) error
		close         bool   // the system under test is down
		want          string // "URL" stands for its address
		requests      int
		last          reply // what the evidence keeps
	}{
		{
			name: "timeout", replies: []reply{{404, "none\n"}, {503, ""}, {404, ""}, pending},
			want:     `call #1: poll GET URL/a: timed out after 1s (5 attempts); statuses seen: 200 ×2, 404 ×2, 503 ×1; last response: 200 "{\"status\":\"pending\"}"`,
			requests: 5, last: pending,
		},
		{
			name: "the last wait is cut at the time limit", replies: []reply{pending}, every: "400ms",
			want:     `call #1: poll GET URL/a: timed out after 1s (3 attempts); statuses seen: 200 ×3; last response: 200 "{\"status\":\"pending\"}"`,
			requests: 3, last: pending,
		},
		{
			name: "only the start of a long body is shown", replies: []reply{{500, long}},
			want:     `call #1: poll GET URL/a: timed out after 1s (5 attempts); statuses seen: 500 ×5; last response: 500 "` + strings.Repeat("x", 511) + `\""`,
			requests: 5, last: reply{500, long},
		},
		{
			name: "missing field on a 2xx response", replies: []reply{{404, `{}`}, {200, `{"stauts":"shipped"}`}},
			want:     `call #1: GET URL/a: cel: evaluating "body.status == \"shipped\"": no such key: status`,
			requests: 2, last: reply{200, `{"stauts":"shipped"}`},
		},
		{
			name: "2xx response that is not JSON", replies: []reply{{202, `<html>`}},
			want:     `call #1: GET URL/a: cel: response body is not valid JSON: invalid character '<' looking for beginning of value`,
			requests: 1, last: reply{202, `<html>`},
		},
		{
			name: "transport error", replies: []reply{pending}, close: true,
			want: `call #1: GET URL/a: engine: call GET URL/a: http: GET URL/a for run ""`,
		},
		{
			name: "interval below the limit", replies: []reply{pending}, every: "50ms",
			want: `call #1: poll GET /a: every 50ms must be at least 100ms and less than within 1s`,
		},
		{
			name: "interval just below the limit", replies: []reply{pending}, every: "99.999ms",
			want: `call #1: poll GET /a: every 99.999ms must be at least 100ms and less than within 1s`,
		},
		{
			name: "interval as long as the time limit", replies: []reply{pending}, every: "1s",
			want: `call #1: poll GET /a: every 1s must be at least 100ms and less than within 1s`,
		},
		{
			name: "interval that is not a duration", replies: []reply{pending}, every: "200",
			want: `call #1: poll GET /a: every "200": time: missing unit in duration "200"`,
		},
		{
			name: "time limit that is not a duration", replies: []reply{pending}, within: "soon",
			want: `call #1: poll GET /a: within "soon": time: invalid duration "soon"`,
		},
		{
			name: "condition that reads the trace", replies: []reply{{404, ""}}, cond: `tokens < 10`,
			want: `call #1: poll GET /a: until tokens < 10: references trace variable "tokens"`,
		},
		{
			name: "condition that is not a condition", replies: []reply{{404, ""}}, cond: `status`,
			want: `call #1: poll GET /a: until status: cel: expression "status" must evaluate to bool, got int`,
		},
		{
			name: "declared status", replies: []reply{pending}, setup: func(w *world) error { return w.queueStatus(200) },
			want: `call #1: poll GET /a: a poll does not take a declared status; put the expected status in its condition`,
		},
		{
			name: "reserved header", replies: []reply{pending}, setup: func(w *world) error { return w.queueHeader("baggage", "s3cret") },
			want: `call #1: GET URL/a: engine: request header "Baggage" is reserved for correlation`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newPollServer(t, tt.replies...)
			w, _ := pollWorld(t, srv, nil)
			if tt.close {
				srv.Close()
			}
			if tt.setup != nil {
				if err := tt.setup(w); err != nil {
					t.Fatalf("setup: %v", err)
				}
			}
			or := func(s, other string) string {
				if s == "" {
					return other
				}
				return s
			}
			err := w.poll("GET", "/a", or(tt.every, "200ms"), or(tt.within, "1s"), or(tt.cond, `body.status == "shipped"`))
			want := strings.ReplaceAll(tt.want, "URL", srv.URL)
			if err == nil || err.Error() != want && (!tt.close || !strings.HasPrefix(err.Error(), want)) {
				t.Fatalf("error = %v\nwant    %s", err, want)
			}
			if got := len(srv.requests()); got != tt.requests {
				t.Errorf("the system under test received %d requests, want %d", got, tt.requests)
			}
			if len(w.evs) != 1 || w.calls != 1 {
				t.Fatalf("%d samples and %d calls, want one of each", len(w.evs), w.calls)
			}
			ev := w.evs[0]
			if !ev.Failed || ev.FailureKind != core.FailureKindDriver || ev.FailureMsg != err.Error() || !w.ev.Failed {
				t.Errorf("evidence = %+v, want a driver failure with the step's error", ev)
			}
			if ev.Output.Status != tt.last.status || string(ev.Output.Body) != tt.last.body {
				t.Errorf("output = %d %q, want %+v", ev.Output.Status, ev.Output.Body, tt.last)
			}
			if w.pendingStatus != 0 || len(w.pendingHeaders) != 0 {
				t.Errorf("still queued: status %d, headers %v", w.pendingStatus, w.pendingHeaders)
			}
		})
	}
}

// TestPollKeepsTheLastResponseWhenARequestFails uses POST, which the HTTP client does not
// send again by itself.
func TestPollKeepsTheLastResponseWhenARequestFails(t *testing.T) {
	t.Parallel()
	srv := newPollServer(t, reply{200, `{"s":0}`}, reply{status: drop}, reply{200, `{"s":1}`})
	w, _ := pollWorld(t, srv, nil)
	err := w.poll("POST", "/a", "200ms", "1s", "body.s == 1.0")
	if want := "call #1: POST " + srv.URL + "/a: engine: call POST "; err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %v, want the prefix %q", err, want)
	}
	if got := len(srv.requests()); got != 2 {
		t.Errorf("%d attempts, want 2: a request that fails is not tried again", got)
	}
	if ev := w.ev; !ev.Failed || ev.FailureKind != core.FailureKindDriver || ev.Output.Status != 200 || string(ev.Output.Body) != `{"s":0}` {
		t.Errorf("evidence = %+v, want a driver failure with the last response", ev)
	}
}

// TestPollAttemptsAreUntracedAndCarryTheHeaders also covers that a header is used up by the
// poll, and that saved values are filled in once.
func TestPollAttemptsAreUntracedAndCarryTheHeaders(t *testing.T) {
	t.Parallel()
	srv := newPollServer(t, reply{200, `{"n":1.0}`}, reply{200, `{"n":1.0}`}, reply{200, `{"n":2.0}`})
	w, _ := pollWorld(t, srv, nil)
	w.vars = map[string]string{"id": "a b", "key": "k-1"}
	if err := w.queueHeader("x-key", "{{key}}"); err != nil {
		t.Fatalf("queueHeader: %v", err)
	}
	if err := w.poll("PUT", "/{{id}}?q={{id}}", "100ms", "1s", "body.n == 2.0"); err != nil {
		t.Fatalf("poll: %v", err)
	}
	if err := w.sendRequest("GET", "/after"); err != nil {
		t.Fatalf("send: %v", err)
	}
	var got []string
	for _, r := range srv.requests() {
		got = append(got, fmt.Sprintf("%s %s key=%q a=%q baggage=%q", r.Method, r.RequestURI, r.Header.Get("X-Key"), r.Header.Get("X-A"), r.Header.Get("baggage")))
	}
	attempt := `PUT /a%20b?q=a+b key="k-1" a="target" baggage=""`
	want := []string{attempt, attempt, attempt, `GET /after key="" a="target" baggage="test.run.id=r"`}
	if !slices.Equal(got, want) {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if w.calls != 2 {
		t.Errorf("calls = %d, want 2: a poll is one call", w.calls)
	}
}

// TestPollTimeIsBounded covers what ends a poll in real time. The time limit of each row is
// far below the 5s after which the test gives up.
func TestPollTimeIsBounded(t *testing.T) {
	t.Parallel()
	const ms = time.Millisecond
	pending := regexp.QuoteMeta(`last response: 200 "{\"s\":0}"`)
	slow, never := reply{200, `{"s":0}`}, reply{status: hang}
	budget := func(raw string) func(*config.Target) {
		return func(tg *config.Target) { tg.RunTimeout = raw }
	}
	tests := []struct {
		name     string
		replies  []reply
		within   string
		edit     func(*config.Target)
		future   bool          // the poll's clock is far ahead of the real one, and does not move
		idle     time.Duration // spent between a first send and the poll
		min, max time.Duration // elapsed time in the message
		want     string        // regular expression, after the elapsed time
	}{
		{
			name: "a response that never comes", replies: []reply{slow, never}, within: "300ms",
			min: 300 * ms, max: 2 * time.Second, want: `\(2 attempts\); statuses seen: 200 ×1; ` + pending,
		},
		{
			name: "no response at all", replies: []reply{never}, within: "200ms",
			min: 200 * ms, max: 2 * time.Second, want: `\(1 attempts\); statuses seen: none; last response: none`,
		},
		{
			name: "a clock in the future", replies: []reply{never}, within: "200ms", future: true,
			want: `\(1 attempts\); statuses seen: none; last response: none`,
		},
		{
			name: "the run budget ends while waiting", replies: []reply{slow}, within: "20s", edit: budget("350ms"),
			min: 250 * ms, max: 2 * time.Second, want: `\([1-4] attempts\); statuses seen: 200 ×[1-4]; ` + pending,
		},
		{
			name: "the run budget ends during an attempt", replies: []reply{slow, never}, within: "20s", edit: budget("350ms"),
			min: 250 * ms, max: 2 * time.Second, want: `\(2 attempts\); statuses seen: 200 ×1; ` + pending,
		},
		{
			name: "the run budget is spent before the poll", replies: []reply{slow}, within: "20s", edit: budget("250ms"), idle: 300 * ms,
			max: 100 * ms, want: `\(0 attempts\); statuses seen: none; last response: none`,
		},
		{
			name: "an unbounded run", replies: []reply{slow}, within: "250ms", edit: budget("unbounded"),
			min: 250 * ms, max: 2 * time.Second, want: `\([1-3] attempts\); statuses seen: 200 ×[1-3]; ` + pending,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newPollServer(t, tt.replies...)
			w := worldOn(t, srv.URL, tt.edit, 0, nil, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			w.ctx = ctx
			if tt.future {
				w.now = func() time.Time { return time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC) }
			}
			call := 1
			if tt.idle != 0 {
				if err := w.sendRequest("GET", "/first"); err != nil {
					t.Fatalf("send: %v", err)
				}
				time.Sleep(tt.idle)
				call = 2
			}
			err := w.poll("GET", "/a", "100ms", tt.within, "body.s == 1.0")
			if err == nil {
				t.Fatal("the poll succeeded")
			}
			re := regexp.MustCompile(fmt.Sprintf(`^call #%d: poll GET %s/a: timed out after (\S+) %s$`, call, regexp.QuoteMeta(srv.URL), tt.want))
			m := re.FindStringSubmatch(err.Error())
			if m == nil {
				t.Fatalf("error = %v\nwant a match of %s", err, re)
			}
			if got, err := time.ParseDuration(m[1]); err != nil || got < tt.min || got > tt.max {
				t.Errorf("elapsed = %s, want %s to %s", m[1], tt.min, tt.max)
			}
		})
	}
}

// TestPollReportsACancelledScenario: only the poll's own time gives a poll timeout.
func TestPollReportsACancelledScenario(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		reply reply
		// deadline ends the scenario by a time limit instead of a cancellation.
		deadline bool
		want     string // "URL" stands for the server's address
		wantErr  error
	}{
		{name: "while waiting", reply: reply{404, ""}, want: "call #1: GET URL/a: waiting for the next attempt: context canceled", wantErr: context.Canceled},
		{name: "while waiting, by a deadline", reply: reply{404, ""}, deadline: true, want: "call #1: GET URL/a: waiting for the next attempt: context deadline exceeded", wantErr: context.DeadlineExceeded},
		{name: "during an attempt", reply: reply{status: hang}, want: "call #1: GET URL/a: engine: call GET URL/a: http: ", wantErr: context.Canceled},
		{name: "during an attempt, by a deadline", reply: reply{status: hang}, deadline: true, want: "call #1: GET URL/a: engine: call GET URL/a: http: ", wantErr: context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newPollServer(t, tt.reply)
			w := worldOn(t, srv.URL, nil, 0, nil, nil)
			ctx, cancel := context.WithCancel(context.Background())
			if tt.deadline {
				ctx, cancel = context.WithTimeout(context.Background(), 200*time.Millisecond)
			} else {
				time.AfterFunc(200*time.Millisecond, cancel)
			}
			defer cancel()
			w.ctx = ctx
			start := time.Now()
			err := w.poll("GET", "/a", "19s", "20s", "status == 200")
			if want := strings.ReplaceAll(tt.want, "URL", srv.URL); err == nil || !strings.HasPrefix(err.Error(), want) || !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v with the prefix %q", err, tt.wantErr, want)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("the poll ended after %s, want it to end with the scenario", took)
			}
		})
	}
}

// TestADeadlineErrorIsNotAlwaysThePolls: the HTTP client's own time limit gives an error
// that looks the same, and the poll still has time then.
func TestADeadlineErrorIsNotAlwaysThePolls(t *testing.T) {
	t.Parallel()
	timeout := fmt.Errorf("Client.Timeout exceeded: %w", context.DeadlineExceeded)
	after := func(d time.Duration) context.Context {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		t.Cleanup(cancel)
		return ctx
	}
	tests := []struct {
		name              string
		scenario, attempt time.Duration
		budget            string // run budget, spent when the check is made; empty means 5m
		err               error
		want              bool
	}{
		{name: "the run budget is spent", scenario: time.Hour, attempt: time.Minute, budget: "1ns", err: timeout, want: true},
		{name: "the attempt has time left", scenario: time.Hour, attempt: time.Minute, err: timeout},
		{name: "the attempt is over", scenario: time.Hour, attempt: -1, err: timeout, want: true},
		{name: "the scenario is over too", scenario: -1, attempt: -1, err: timeout},
		{name: "another error when the attempt is over", scenario: time.Hour, attempt: -1, err: io.ErrUnexpectedEOF},
		{name: "no error when the attempt is over", scenario: time.Hour, attempt: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := worldOn(t, "http://127.0.0.1:1", func(tg *config.Target) { tg.RunTimeout = tt.budget }, 0, nil, nil)
			if err := w.beginChain(); err != nil {
				t.Fatalf("beginChain: %v", err)
			}
			if got := w.ranOut(after(tt.scenario), after(tt.attempt), tt.err); got != tt.want {
				t.Errorf("ranOut = %v, want %v", got, tt.want)
			}
		})
	}
}
