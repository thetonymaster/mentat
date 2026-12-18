package main

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
)

// Shipping creates a shipment for every event it is subscribed to. What makes it
// safe is the subscription: only paid orders reach it.
type Shipping struct {
	pub Publisher
	bug string
}

func (s Shipping) Handle(ctx context.Context, m Message) (Disposition, error) {
	if s.bug == bugLateShipUnpaid {
		time.Sleep(lateShipDelay)
	}
	_, span := tracer().Start(ctx, "shipment.create")
	span.End()
	return Ack, s.pub.Publish(ctx, evOrderShipped, m.Order)
}

// templates maps each terminal event to the message the customer gets.
var templates = map[string]string{
	evOrderShipped:      "shipped",
	evInventoryRejected: "out_of_stock",
	evPaymentDeclined:   "payment_declined",
	evPaymentFailed:     "payment_failed",
}

// Notification tells the customer how the order ended.
type Notification struct{ bug string }

func (s Notification) Handle(ctx context.Context, m Message) (Disposition, error) {
	tmpl, ok := templates[m.Type]
	if !ok {
		return DeadLetter, fmt.Errorf("notification: no template for event %q", m.Type)
	}
	_, span := tracer().Start(ctx, "customer.notify")
	defer span.End()
	span.SetAttributes(attribute.String("notify.template", tmpl))
	if s.bug == bugSlowNotify {
		time.Sleep(slowNotifyDelay)
	}
	return Ack, nil
}
