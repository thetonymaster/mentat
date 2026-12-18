package main

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
)

// initialStock is what the warehouse holds at start. "sold-out" exists but is empty.
func initialStock() map[string]int {
	return map[string]int{"widget": 10_000, "gadget": 10_000, "sold-out": 0}
}

// Inventory reserves stock for new orders and puts it back when payment fails.
// The bus delivers one message at a time, so its maps need no lock.
type Inventory struct {
	pub      Publisher
	bug      string
	stock    map[string]int
	reserved map[string]Order // by order id; makes reserve and release idempotent
}

func NewInventory(pub Publisher, bug string) *Inventory {
	return &Inventory{pub: pub, bug: bug, stock: initialStock(), reserved: map[string]Order{}}
}

func (s *Inventory) Handle(ctx context.Context, m Message) (Disposition, error) {
	switch m.Type {
	case evOrderPlaced:
		return s.reserve(ctx, m.Order)
	case evPaymentDeclined, evPaymentFailed:
		s.release(ctx, m.Order)
		return Ack, nil
	default:
		return DeadLetter, fmt.Errorf("inventory: unexpected event %q", m.Type)
	}
}

func (s *Inventory) reserve(ctx context.Context, o Order) (Disposition, error) {
	_, span := tracer().Start(ctx, "stock.reserve")
	if _, done := s.reserved[o.ID]; done {
		span.SetAttributes(attribute.String("stock.outcome", "duplicate"))
		span.End()
		return Ack, nil
	}
	ok := s.stock[o.SKU] >= o.Quantity || s.bug == bugOversell
	outcome, event := "rejected", evInventoryRejected
	if ok {
		outcome, event = "reserved", evInventoryReserved
		s.stock[o.SKU] -= o.Quantity
		s.reserved[o.ID] = o
	}
	span.SetAttributes(attribute.String("stock.outcome", outcome),
		attribute.Int("stock.remaining", s.stock[o.SKU]))
	span.End()
	return Ack, s.pub.Publish(ctx, event, o)
}

func (s *Inventory) release(ctx context.Context, o Order) {
	held, ok := s.reserved[o.ID]
	if !ok || s.bug == bugNoCompensation {
		return
	}
	delete(s.reserved, o.ID)
	s.stock[held.SKU] += held.Quantity
	_, span := tracer().Start(ctx, "stock.release")
	span.SetAttributes(attribute.Int("stock.remaining", s.stock[held.SKU]))
	span.End()
}
