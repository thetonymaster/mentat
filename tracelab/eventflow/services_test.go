package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// recorder is a Publisher that remembers the event types it was given.
type recorder struct{ events []string }

func (r *recorder) Publish(_ context.Context, ev string, _ Order) error {
	r.events = append(r.events, ev)
	return nil
}

func TestPayment(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		bug, card  string
		deliveries []Message // Type and Order are filled in
		want       []Disposition
		wantEvents []string
	}{
		{"captures", "", "tok_ok", []Message{{Attempt: 1}}, []Disposition{Ack}, []string{evPaymentCaptured}},
		{"declines", "", cardDeclined, []Message{{Attempt: 1}}, []Disposition{Ack}, []string{evPaymentDeclined}},
		{"retries a flaky gateway until it works", "", cardFlaky,
			[]Message{{Attempt: 1}, {Attempt: 2}, {Attempt: 3}}, []Disposition{Retry, Retry, Ack}, []string{evPaymentCaptured}},
		{"gives up after the last attempt", "", cardDown,
			[]Message{{Attempt: 1}, {Attempt: 2}, {Attempt: 3}}, []Disposition{Retry, Retry, DeadLetter}, []string{evPaymentFailed}},
		{"charges once when the ack is lost", "", cardAckLost,
			[]Message{{Attempt: 1}, {Attempt: 1, Redelivered: true}}, []Disposition{Requeue, Ack}, []string{evPaymentCaptured}},
		{"bug no_dedupe charges twice", bugNoDedupe, cardAckLost,
			[]Message{{Attempt: 1}, {Attempt: 1, Redelivered: true}}, []Disposition{Requeue, Ack}, []string{evPaymentCaptured, evPaymentCaptured}},
		{"bug no_retry gives up at once", bugNoRetry, cardFlaky,
			[]Message{{Attempt: 1}}, []Disposition{DeadLetter}, []string{evPaymentFailed}},
		{"bug drop_poison loses the message", bugDropPoison, cardDown,
			[]Message{{Attempt: 3}}, []Disposition{Ack}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{}
			svc := NewPayment(rec, tt.bug)
			var got []Disposition
			for _, m := range tt.deliveries {
				m.Type, m.Order = evInventoryReserved, Order{ID: "o1", SKU: "widget", Quantity: 1, Card: tt.card}
				d, err := svc.Handle(context.Background(), m)
				if err != nil {
					t.Fatalf("Handle(attempt %d): %v", m.Attempt, err)
				}
				got = append(got, d)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("dispositions = %v, want %v", got, tt.want)
			}
			if !slices.Equal(rec.events, tt.wantEvents) {
				t.Errorf("events = %v, want %v", rec.events, tt.wantEvents)
			}
		})
	}
}

func TestInventory(t *testing.T) {
	t.Parallel()
	const start = 10_000
	tests := []struct {
		name       string
		bug, sku   string
		events     []string
		wantEvents []string
		wantStock  int
	}{
		{"reserves", "", "widget", []string{evOrderPlaced}, []string{evInventoryReserved}, start - 2},
		{"reserves once on redelivery", "", "widget", []string{evOrderPlaced, evOrderPlaced}, []string{evInventoryReserved}, start - 2},
		{"rejects when empty", "", "sold-out", []string{evOrderPlaced}, []string{evInventoryRejected}, 0},
		{"rejects an unknown sku", "", "nope", []string{evOrderPlaced}, []string{evInventoryRejected}, 0},
		{"releases after a decline", "", "widget", []string{evOrderPlaced, evPaymentDeclined}, []string{evInventoryReserved}, start},
		{"releases once", "", "widget", []string{evOrderPlaced, evPaymentFailed, evPaymentFailed}, []string{evInventoryReserved}, start},
		{"bug no_compensation keeps the stock", bugNoCompensation, "widget", []string{evOrderPlaced, evPaymentDeclined}, []string{evInventoryReserved}, start - 2},
		{"bug oversell reserves anyway", bugOversell, "sold-out", []string{evOrderPlaced}, []string{evInventoryReserved}, -2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{}
			svc := NewInventory(rec, tt.bug)
			for _, ev := range tt.events {
				if _, err := svc.Handle(context.Background(), Message{Type: ev, Order: Order{ID: "o1", SKU: tt.sku, Quantity: 2}}); err != nil {
					t.Fatalf("Handle(%s): %v", ev, err)
				}
			}
			if !slices.Equal(rec.events, tt.wantEvents) {
				t.Errorf("events = %v, want %v", rec.events, tt.wantEvents)
			}
			if got := svc.stock[tt.sku]; got != tt.wantStock {
				t.Errorf("stock[%s] = %d, want %d", tt.sku, got, tt.wantStock)
			}
		})
	}
}

func TestAPIPlace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, body string
		wantCode   int
		wantBody   string
		wantEvents []string
	}{
		{"accepts", `{"sku":"widget","quantity":1,"card":"tok_ok"}`, 202, `"status":"pending"`, []string{evOrderPlaced}},
		{"refuses zero quantity", `{"sku":"widget","quantity":0,"card":"tok_ok"}`, 400, "quantity: must be at least 1, got 0", nil},
		{"refuses a missing sku", `{"quantity":1,"card":"tok_ok"}`, 400, "sku: must not be empty", nil},
		{"refuses a missing card", `{"sku":"widget","quantity":1}`, 400, "card: must not be empty", nil},
		{"refuses bad JSON", `{`, 400, "not valid JSON", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{}
			w := httptest.NewRecorder()
			NewAPI(rec, "").Routes().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(tt.body)))
			if w.Code != tt.wantCode || !strings.Contains(w.Body.String(), tt.wantBody) {
				t.Errorf("got %d %s, want %d containing %q", w.Code, w.Body, tt.wantCode, tt.wantBody)
			}
			if !slices.Equal(rec.events, tt.wantEvents) {
				t.Errorf("events = %v, want %v", rec.events, tt.wantEvents)
			}
		})
	}
}

func TestAPIReadModel(t *testing.T) {
	t.Parallel()
	api := NewAPI(&recorder{}, "")
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		api.Routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/orders/o1", nil))
		return w
	}
	if w := get(); w.Code != http.StatusNotFound {
		t.Fatalf("unknown order: got %d, want 404", w.Code)
	}
	if _, err := api.Handle(context.Background(), Message{Type: evOrderShipped, Order: Order{ID: "o1"}}); err != nil {
		t.Fatal(err)
	}
	if w := get(); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"shipped"`) {
		t.Errorf("got %d %s, want 200 with status shipped", w.Code, w.Body)
	}
}

// Every event a service subscribes to must be one it can handle, or the first
// such event would be dead-lettered in production.
func TestSubscriptionsAreHandled(t *testing.T) {
	t.Parallel()
	handlers := map[string]Handler{
		svcAPI:          NewAPI(&recorder{}, "").Handle,
		svcInventory:    NewInventory(&recorder{}, "").Handle,
		svcPayment:      NewPayment(&recorder{}, "").Handle,
		svcShipping:     Shipping{pub: &recorder{}}.Handle,
		svcNotification: Notification{}.Handle,
	}
	for svc, events := range subscriptions {
		for _, ev := range events {
			if _, err := handlers[svc](context.Background(), Message{Type: ev, Attempt: 1, Order: Order{ID: "o1"}}); err != nil {
				t.Errorf("%s cannot handle %s: %v", svc, ev, err)
			}
		}
	}
}

func TestParseBug(t *testing.T) {
	t.Parallel()
	for _, b := range allBugs {
		if _, err := parseBug(b); err != nil {
			t.Errorf("parseBug(%q): %v", b, err)
		}
	}
	if _, err := parseBug("no_dedup"); err == nil {
		t.Error("parseBug accepted a misspelt name")
	}
}
