package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

// firehose builds the headers RabbitMQ 4 puts on a publish.<exchange> event.
func firehose(mutate func(amqp.Table)) amqp.Table {
	h := amqp.Table{
		"exchange_name": "orders",
		"routing_keys":  []any{"inventory.reserved"},
		"routed_queues": []any{"payment", "api"},
		"node":          "rabbit@host",
		"properties": amqp.Table{
			"message_id": "m1",
			"type":       "inventory.reserved",
			"headers": amqp.Table{
				"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
				"baggage":     "test.run.id=r1,test.scenario=happy",
				"x-attempt":   int64(1),
			},
		},
	}
	if mutate != nil {
		mutate(h)
	}
	return h
}

func TestParseFirehose(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		headers amqp.Table
		want    firehoseEvent
		wantErr string
	}{
		{name: "reads route, id and trace headers", headers: firehose(nil), want: firehoseEvent{
			Exchange: "orders", RoutingKey: "inventory.reserved", RoutedQueues: []string{"payment", "api"},
			MessageID: "m1", Carrier: map[string]string{
				"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
				"baggage":     "test.run.id=r1,test.scenario=happy",
			},
		}},
		{name: "default exchange, retry queue, byte headers", headers: firehose(func(h amqp.Table) {
			h["exchange_name"] = ""
			h["routing_keys"] = []any{[]byte("payment.retry")}
			h["routed_queues"] = []any{"payment.retry"}
			h["properties"].(amqp.Table)["headers"] = amqp.Table{"baggage": []byte("test.run.id=r2")}
		}), want: firehoseEvent{
			Exchange: "", RoutingKey: "payment.retry", RoutedQueues: []string{"payment.retry"},
			MessageID: "m1", Carrier: map[string]string{"baggage": "test.run.id=r2"},
		}},
		{name: "unrouted message has an empty route", headers: firehose(func(h amqp.Table) {
			h["routed_queues"] = []any{}
		}), want: firehoseEvent{
			Exchange: "orders", RoutingKey: "inventory.reserved", RoutedQueues: []string{}, MessageID: "m1",
			Carrier: map[string]string{
				"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
				"baggage":     "test.run.id=r1,test.scenario=happy",
			},
		}},
		{name: "no message id and no headers", headers: firehose(func(h amqp.Table) {
			h["properties"] = amqp.Table{}
		}), want: firehoseEvent{
			Exchange: "orders", RoutingKey: "inventory.reserved", RoutedQueues: []string{"payment", "api"},
			Carrier: map[string]string{},
		}},
		{name: "missing routed_queues is an error", headers: firehose(func(h amqp.Table) {
			delete(h, "routed_queues")
		}), wantErr: "routed_queues: expected array, got <nil>"},
		{name: "no routing key is an error", headers: firehose(func(h amqp.Table) {
			h["routing_keys"] = []any{}
		}), wantErr: "routing_keys: expected at least one key"},
		{name: "non-string queue is an error", headers: firehose(func(h amqp.Table) {
			h["routed_queues"] = []any{int64(3)}
		}), wantErr: "routed_queues[0]: expected string, got int64"},
		{name: "missing properties is an error", headers: firehose(func(h amqp.Table) {
			delete(h, "properties")
		}), wantErr: "properties: expected table"},
		{name: "non-string message id is an error", headers: firehose(func(h amqp.Table) {
			h["properties"].(amqp.Table)["message_id"] = int64(7)
		}), wantErr: "message_id: expected string, got int64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseFirehose(tt.headers)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseFirehose: %v", err)
			}
			if got.Exchange != tt.want.Exchange || got.RoutingKey != tt.want.RoutingKey ||
				got.MessageID != tt.want.MessageID || !slices.Equal(got.RoutedQueues, tt.want.RoutedQueues) ||
				!maps.Equal(got.Carrier, tt.want.Carrier) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// eventflowQueues is the topology the app declares, as the management API lists it.
var eventflowQueues = []mgmtQueue{
	{Name: "dead-letters", Arguments: map[string]any{}},
	{Name: "payment", Arguments: map[string]any{"x-dead-letter-exchange": "orders.dlx"}},
	{Name: "payment.retry", Arguments: map[string]any{
		"x-message-ttl": float64(500), "x-dead-letter-exchange": "", "x-dead-letter-routing-key": "payment"}},
	{Name: "shipping", Arguments: map[string]any{"x-dead-letter-exchange": "orders.dlx"}},
	{Name: "amq.gen-witness", Arguments: map[string]any{}},
}

func TestDelayTargets(t *testing.T) {
	t.Parallel()
	want := map[string]string{"payment.retry": "payment"}
	if got := delayTargets(eventflowQueues); !maps.Equal(got, want) {
		t.Errorf("delayTargets = %v, want %v", got, want)
	}
}

func TestObligations(t *testing.T) {
	t.Parallel()
	delays := delayTargets(eventflowQueues)
	ignore := map[string]bool{"dead-letters": true}
	tests := []struct {
		name    string
		routed  []string
		delays  map[string]string
		want    []string
		wantErr string
	}{
		{"plain queues stay", []string{"payment", "api"}, delays, []string{"payment", "api"}, ""},
		{"a delay queue owes work from the queue it feeds", []string{"payment.retry"}, delays, []string{"payment"}, ""},
		{"an ignored queue owes nothing", []string{"dead-letters"}, delays, []string{}, ""},
		{"a queue nothing reads still owes work", []string{"shipping"}, delays, []string{"shipping"}, ""},
		{"duplicates collapse", []string{"payment", "payment.retry"}, delays, []string{"payment"}, ""},
		{"nothing routed", nil, delays, []string{}, ""},
		{"a delay cycle is an error", []string{"a"}, map[string]string{"a": "b", "b": "a"}, nil, "delay-queue hops"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := obligations(tt.routed, tt.delays, ignore)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("obligations(%v) error = %v, want containing %q", tt.routed, err, tt.wantErr)
				}
				return
			}
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("obligations(%v) = %v, %v; want %v", tt.routed, got, err, tt.want)
			}
		})
	}
}

func TestParseIgnore(t *testing.T) {
	t.Parallel()
	want := map[string]bool{"dead-letters": true, "audit": true}
	if got := parseIgnore(" dead-letters, ,audit "); !maps.Equal(got, want) {
		t.Errorf("parseIgnore = %v, want %v", got, want)
	}
}

func TestLedgerOutcome(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		disp      Disposition
		settleErr error
		want      string
	}{
		{"ack leaves the queue", Ack, nil, "done"},
		{"retry forwards a new publish", Retry, nil, "done"},
		{"dead letter leaves the queue", DeadLetter, nil, "done"},
		{"requeue puts it back", Requeue, nil, "requeued"},
		{"a failed settle leaves it unacked", Ack, errors.New("channel closed"), "requeued"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ledgerOutcome(tt.disp, tt.settleErr); got != tt.want {
				t.Errorf("ledgerOutcome(%v, %v) = %q, want %q", tt.disp, tt.settleErr, got, tt.want)
			}
		})
	}
}

func TestFailureDisposition(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		want Disposition
	}{
		{"a failure while running is poison", context.Background(), DeadLetter},
		{"a failure during shutdown goes back to the queue", cancelled, Requeue},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := failureDisposition(tt.ctx); got != tt.want {
				t.Errorf("failureDisposition = %v, want %v", got, tt.want)
			}
		})
	}
}
