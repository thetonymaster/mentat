package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	svcWitness         = "witness"
	witnessServiceName = "broker-witness" // service.name on ROUTE spans
	traceExchange      = "amq.rabbitmq.trace"
	vhost              = "/"
	defaultMgmtURL     = "http://guest:guest@rabbitmq:15672"
)

// Witness turns RabbitMQ's firehose into ROUTE spans: for each publish, the queues
// some consumer owes work from. It only consumes; it never publishes, so it cannot
// feed its own input.
type Witness struct {
	mgmt   *mgmtClient
	delays map[string]string   // delay queue -> the queue it feeds
	ignore map[string]bool     // queues nothing is expected to read
	seen   map[string]struct{} // every queue the last refresh listed
}

func runWitness(ctx context.Context, amqpURL string) (err error) {
	raw := os.Getenv("RABBITMQ_MGMT_URL")
	if raw == "" {
		raw = defaultMgmtURL
	}
	mgmt, err := newMgmtClient(raw)
	if err != nil {
		return err
	}
	if err := mgmt.enableTracing(ctx); err != nil {
		return err
	}
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		return fmt.Errorf("dial rabbitmq: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()

	w := &Witness{mgmt: mgmt, ignore: parseIgnore(os.Getenv("WITNESS_IGNORE_QUEUES"))}
	if err := w.refresh(ctx); err != nil {
		return err
	}
	sub, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("open consume channel: %w", err)
	}
	// Exclusive and server-named: it dies with this connection, so a restarted
	// witness never inherits a stale backlog.
	q, err := sub.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		return fmt.Errorf("declare witness queue: %w", err)
	}
	if err := sub.QueueBind(q.Name, "publish.#", traceExchange, false, nil); err != nil {
		return fmt.Errorf("bind %q to %s: %w", q.Name, traceExchange, err)
	}
	if err := sub.Qos(256, 0, false); err != nil {
		return fmt.Errorf("set witness prefetch: %w", err)
	}
	deliveries, err := sub.Consume(q.Name, witnessServiceName, false, true, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %q: %w", q.Name, err)
	}

	return runUntilDone(ctx, http.NewServeMux(), func(ctx context.Context, ready func()) error {
		ready()
		slog.Info("ready", "service", svcWitness, "queue", q.Name, "delay_queues", len(w.delays), "ignored", len(w.ignore))
		for {
			select {
			case <-ctx.Done():
				return nil
			case d, ok := <-deliveries:
				if !ok {
					return fmt.Errorf("consume %q: broker closed the channel", q.Name)
				}
				if err := w.witness(ctx, d); err != nil {
					return err
				}
				if err := d.Ack(false); err != nil {
					return fmt.Errorf("ack firehose event: %w", err)
				}
			}
		}
	})
}

// witness emits the ROUTE span for one firehose event. Delay queues can be declared
// after the witness starts, so an unknown queue triggers one refresh first.
func (w *Witness) witness(ctx context.Context, d amqp.Delivery) error {
	ev, err := parseFirehose(d.Headers)
	if err != nil {
		return fmt.Errorf("firehose event %q: %w", d.RoutingKey, err)
	}
	if !w.knows(ev.RoutedQueues) {
		if err := w.refresh(ctx); err != nil {
			return err
		}
	}
	owed, err := obligations(ev.RoutedQueues, w.delays, w.ignore)
	if err != nil {
		return fmt.Errorf("firehose event %q, message %q: %w", d.RoutingKey, ev.MessageID, err)
	}

	parent := otel.GetTextMapPropagator().Extract(context.Background(), propagation.MapCarrier(ev.Carrier))
	attrs := []attribute.KeyValue{
		attribute.String("messaging.system", "rabbitmq"),
		attribute.String("messaging.rabbitmq.exchange", ev.Exchange),
		attribute.String(attrConsumers, strings.Join(owed, ",")),
	}
	if ev.MessageID != "" {
		attrs = append(attrs, attribute.String(attrMessageID, ev.MessageID))
	}
	_, span := tracer().Start(parent, "route "+ev.RoutingKey,
		trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(attrs...))
	span.End()
	return nil
}

// knows reports whether every queue has been seen by the last refresh, as a delay
// queue or as a plain one.
func (w *Witness) knows(queues []string) bool {
	for _, q := range queues {
		if _, ok := w.seen[q]; !ok {
			return false
		}
	}
	return true
}

func (w *Witness) refresh(ctx context.Context) error {
	queues, err := w.mgmt.queues(ctx)
	if err != nil {
		return err
	}
	w.delays = delayTargets(queues)
	w.seen = make(map[string]struct{}, len(queues))
	for _, q := range queues {
		w.seen[q.Name] = struct{}{}
	}
	return nil
}

// parseIgnore reads a comma-separated queue list.
func parseIgnore(raw string) map[string]bool {
	out := map[string]bool{}
	for _, q := range strings.Split(raw, ",") {
		if q = strings.TrimSpace(q); q != "" {
			out[q] = true
		}
	}
	return out
}

// mgmtClient talks to the RabbitMQ management HTTP API.
type mgmtClient struct {
	base       string
	user, pass string
	http       *http.Client
}

func newMgmtClient(raw string) (*mgmtClient, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("RABBITMQ_MGMT_URL %q: %w", raw, err)
	}
	if u.User == nil {
		return nil, fmt.Errorf("RABBITMQ_MGMT_URL %q: expected credentials (http://user:pass@host:port)", raw)
	}
	pass, _ := u.User.Password()
	c := &mgmtClient{user: u.User.Username(), pass: pass, http: &http.Client{Timeout: 5 * time.Second}}
	u.User = nil
	c.base = strings.TrimSuffix(u.String(), "/")
	return c, nil
}

func (c *mgmtClient) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode %s %s: %w", method, path, err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return fmt.Errorf("build %s %s: %w", method, path, err)
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s %s: got %s: %s", method, path, resp.Status, msg)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode %s %s: %w", method, path, err)
	}
	return nil
}

// enableTracing switches the firehose on for the vhost and reads it back: a PUT the
// broker accepts but ignores would otherwise leave the ledger without ROUTE spans.
func (c *mgmtClient) enableTracing(ctx context.Context) error {
	path := "/api/vhosts/" + url.PathEscape(vhost)
	if err := c.do(ctx, http.MethodPut, path, map[string]bool{"tracing": true}, nil); err != nil {
		return fmt.Errorf("enable firehose: %w", err)
	}
	var got struct {
		Tracing bool `json:"tracing"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &got); err != nil {
		return fmt.Errorf("read back firehose state: %w", err)
	}
	if !got.Tracing {
		return fmt.Errorf("firehose on vhost %q: PUT tracing=true accepted, but the vhost reports tracing=false", vhost)
	}
	return nil
}

func (c *mgmtClient) queues(ctx context.Context) ([]mgmtQueue, error) {
	var qs []mgmtQueue
	path := "/api/queues/" + url.PathEscape(vhost) + "?columns=name,arguments"
	if err := c.do(ctx, http.MethodGet, path, nil, &qs); err != nil {
		return nil, fmt.Errorf("list queues: %w", err)
	}
	return qs, nil
}
