package main

import (
	"context"
	"errors"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
)

// Test cards, in the style of a payment provider's sandbox.
const (
	cardDeclined = "tok_declined" // the provider says no
	cardFlaky    = "tok_flaky"    // times out twice, then works
	cardDown     = "tok_down"     // always times out
	cardAckLost  = "tok_ack_lost" // works, but the service dies before acking
)

const maxPaymentAttempts = 3

var errGatewayTimeout = errors.New("payment gateway timeout")

// Payment charges cards: at most one successful charge per order, and bounded
// retries when the provider times out.
type Payment struct {
	pub     Publisher
	bug     string
	charged map[string]bool // by order id
}

func NewPayment(pub Publisher, bug string) *Payment {
	return &Payment{pub: pub, bug: bug, charged: map[string]bool{}}
}

func (s *Payment) Handle(ctx context.Context, m Message) (Disposition, error) {
	if m.Type != evInventoryReserved {
		return DeadLetter, fmt.Errorf("payment: unexpected event %q", m.Type)
	}
	o := m.Order
	if s.charged[o.ID] && s.bug != bugNoDedupe {
		_, span := tracer().Start(ctx, "charge.duplicate_ignored")
		span.End()
		return Ack, nil
	}

	approved, err := s.charge(ctx, o, m.Attempt)
	if err != nil {
		return s.giveUpOrRetry(ctx, m)
	}
	if !approved {
		return Ack, s.pub.Publish(ctx, evPaymentDeclined, o)
	}
	s.charged[o.ID] = true
	if err := s.pub.Publish(ctx, evPaymentCaptured, o); err != nil {
		return DeadLetter, err
	}
	if o.Card == cardAckLost && !m.Redelivered {
		return Requeue, nil // the broker sees exactly what a crash before ack looks like
	}
	return Ack, nil
}

func (s *Payment) giveUpOrRetry(ctx context.Context, m Message) (Disposition, error) {
	if s.bug == bugDropPoison && m.Attempt >= maxPaymentAttempts {
		return Ack, nil
	}
	if m.Attempt < maxPaymentAttempts && s.bug != bugNoRetry {
		return Retry, nil
	}
	return DeadLetter, s.pub.Publish(ctx, evPaymentFailed, m.Order)
}

// charge stands in for the provider. A non-nil error means the outcome is unknown.
func (s *Payment) charge(ctx context.Context, o Order, attempt int) (approved bool, err error) {
	_, span := tracer().Start(ctx, "card.charge")
	defer func() { endSpan(span, err) }()

	outcome := "captured"
	switch {
	case o.Card == cardDeclined:
		outcome = "declined"
	case o.Card == cardDown, o.Card == cardFlaky && attempt < maxPaymentAttempts:
		outcome, err = "timeout", errGatewayTimeout
	}
	span.SetAttributes(attribute.String("charge.outcome", outcome), attribute.Int("charge.attempt", attempt))
	return outcome == "captured", err
}
