package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
)

// statusByEvent is the order status each event leaves behind.
var statusByEvent = map[string]string{
	evInventoryReserved: "reserved",
	evInventoryRejected: "rejected",
	evPaymentCaptured:   "paid",
	evPaymentDeclined:   "cancelled",
	evPaymentFailed:     "cancelled",
	evOrderShipped:      "shipped",
}

// API accepts orders over REST and keeps a read model of their status, fed by the
// events the other services publish.
type API struct {
	pub    Publisher
	bug    string
	mu     sync.RWMutex
	status map[string]string // by order id
}

func NewAPI(pub Publisher, bug string) *API {
	return &API{pub: pub, bug: bug, status: map[string]string{}}
}

// Routes serves POST /orders and GET /orders/{id}. Only the POST is traced: a
// client polling for status is not part of the order's behaviour.
func (a *API) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("POST /orders", otelhttp.NewHandler(http.HandlerFunc(a.place), "POST /orders"))
	mux.HandleFunc("GET /orders/{id}", a.get)
	return mux
}

func (a *API) place(w http.ResponseWriter, r *http.Request) {
	var o Order
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body is not valid JSON: " + err.Error()})
		return
	}
	if err := validate(o); err != nil && a.bug != bugAcceptInvalid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	o.ID = rand.Text()
	a.setStatus(o.ID, "pending") // before publishing, so no event can precede it
	if err := a.pub.Publish(r.Context(), evOrderPlaced, o); err != nil {
		slog.Error("place order", "order", o.ID, "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "order could not be queued"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"orderId": o.ID, "status": "pending"})
}

func validate(o Order) error {
	switch {
	case o.SKU == "":
		return fmt.Errorf("sku: must not be empty")
	case o.Quantity < 1:
		return fmt.Errorf("quantity: must be at least 1, got %d", o.Quantity)
	case o.Card == "":
		return fmt.Errorf("card: must not be empty")
	}
	return nil
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.mu.RLock()
	st, ok := a.status[id]
	a.mu.RUnlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": fmt.Sprintf("no order %q", id)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"orderId": id, "status": st})
}

// Handle updates the read model. The span carries the new status, which is how a
// trace shows the state an order ended in.
func (a *API) Handle(ctx context.Context, m Message) (Disposition, error) {
	st, ok := statusByEvent[m.Type]
	if !ok {
		return DeadLetter, fmt.Errorf("api: no status for event %q", m.Type)
	}
	_, span := tracer().Start(ctx, "order.status_changed")
	span.SetAttributes(attribute.String("order.status", st))
	a.setStatus(m.Order.ID, st)
	span.End()
	return Ack, nil
}

func (a *API) setStatus(id, st string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status[id] = st
}

func writeJSON(w http.ResponseWriter, code int, body map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write response", "err", err)
	}
}
