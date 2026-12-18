package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	exchange        = "orders"
	deadLetterFan   = "orders.dlx"
	deadLetterQueue = "dead-letters"
	retryDelay      = 500 * time.Millisecond
	headerAttempt   = "x-attempt"
	confirmTimeout  = 5 * time.Second
)

// tracer resolves lazily so it uses the provider setupTelemetry installs.
func tracer() trace.Tracer { return otel.Tracer("eventflow") }

// Bus is the RabbitMQ side of one service: its queue, its retry queue and a
// confirmed publishing channel.
type Bus struct {
	queue string
	conn  *amqp.Connection
	pub   *amqp.Channel
	sub   *amqp.Channel
}

// Connect dials the broker and declares the shared exchanges plus this service's
// queues. Declarations are idempotent, so start order does not matter.
func Connect(url, service string, events []string) (*Bus, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("dial rabbitmq: %w", err)
	}
	b := &Bus{queue: service, conn: conn}
	if err := b.setup(events); err != nil {
		return nil, errors.Join(fmt.Errorf("set up queue %q: %w", service, err), conn.Close())
	}
	return b, nil
}

func (b *Bus) setup(events []string) error {
	var err error
	if b.pub, err = b.conn.Channel(); err != nil {
		return fmt.Errorf("open publish channel: %w", err)
	}
	if err = b.pub.Confirm(false); err != nil {
		return fmt.Errorf("enable publisher confirms: %w", err)
	}
	if b.sub, err = b.conn.Channel(); err != nil {
		return fmt.Errorf("open consume channel: %w", err)
	}
	if err = b.sub.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %q: %w", exchange, err)
	}
	if err = b.sub.ExchangeDeclare(deadLetterFan, "fanout", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %q: %w", deadLetterFan, err)
	}
	queues := []struct {
		name string
		args amqp.Table
	}{
		{deadLetterQueue, nil},
		{b.queue, amqp.Table{"x-dead-letter-exchange": deadLetterFan}},
		// Nothing consumes the retry queue: messages expire back into b.queue.
		{b.queue + ".retry", amqp.Table{
			"x-message-ttl":             retryDelay.Milliseconds(),
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": b.queue,
		}},
	}
	for _, q := range queues {
		if _, err = b.sub.QueueDeclare(q.name, true, false, false, false, q.args); err != nil {
			return fmt.Errorf("declare queue %q: %w", q.name, err)
		}
	}
	if err = b.sub.QueueBind(deadLetterQueue, "", deadLetterFan, false, nil); err != nil {
		return fmt.Errorf("bind queue %q: %w", deadLetterQueue, err)
	}
	// Bindings outlive the process, so also remove the ones this version no longer
	// wants. Unbinding something that is not bound is a no-op in RabbitMQ.
	for _, ev := range allEvents {
		if slices.Contains(events, ev) {
			continue
		}
		if err = b.sub.QueueUnbind(b.queue, ev, exchange, nil); err != nil {
			return fmt.Errorf("unbind %q from %q: %w", b.queue, ev, err)
		}
	}
	for _, ev := range events {
		if err = b.sub.QueueBind(b.queue, ev, exchange, false, nil); err != nil {
			return fmt.Errorf("bind %q to %q: %w", b.queue, ev, err)
		}
	}
	return nil
}

// Close drops the connection and every channel on it.
func (b *Bus) Close() error { return b.conn.Close() }

// Publish emits a domain event and waits for the broker to confirm it.
func (b *Bus) Publish(ctx context.Context, eventType string, o Order) error {
	return b.send(ctx, "publish "+eventType, exchange, eventType, eventType, o, 1)
}

func (b *Bus) send(ctx context.Context, spanName, exch, key, eventType string, o Order, attempt int) (err error) {
	// Every publish, retries included, gets its own id: the broker witness reports
	// where the broker routed it under the same id, which is what closes the ledger.
	msgID := rand.Text()
	ctx, span := tracer().Start(ctx, spanName, trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(append(messageAttrs(eventType, o, attempt),
			attribute.String(attrMessageID, msgID))...))
	defer func() { endSpan(span, err) }()

	body, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("encode %s for order %q: %w", eventType, o.ID, err)
	}
	headers := amqp.Table{headerAttempt: int64(attempt)}
	otel.GetTextMapPropagator().Inject(ctx, amqpCarrier(headers))

	ctx, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	conf, err := b.pub.PublishWithDeferredConfirmWithContext(ctx, exch, key, false, false, amqp.Publishing{
		Type: eventType, MessageId: msgID, Headers: headers, ContentType: "application/json",
		DeliveryMode: amqp.Persistent, Body: body,
	})
	if err != nil {
		return fmt.Errorf("publish %s for order %q: %w", eventType, o.ID, err)
	}
	ok, err := conf.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("await confirm of %s for order %q: %w", eventType, o.ID, err)
	}
	if !ok {
		return fmt.Errorf("broker refused %s for order %q", eventType, o.ID)
	}
	return nil
}

// Consume handles deliveries one at a time until ctx ends or the broker closes
// the channel. Losing the broker is an error: the process exits and restarts.
// ready is called once the subscription is live.
func (b *Bus) Consume(ctx context.Context, h Handler, ready func()) error {
	deliveries, err := b.sub.Consume(b.queue, b.queue, false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %q: %w", b.queue, err)
	}
	ready()
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("consume %q: broker closed the channel", b.queue)
			}
			if err := b.process(ctx, d, h); err != nil {
				return err
			}
		}
	}
}

// process runs one delivery inside a CONSUMER span. It returns an error only when
// the delivery could not be settled with the broker.
func (b *Bus) process(ctx context.Context, d amqp.Delivery, h Handler) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, amqpCarrier(d.Headers))
	m, err := decode(d)
	ids := deliveryAttrs(d.MessageId, b.queue)
	ctx = received(ctx, d.Type, m, ids)
	ctx, span := tracer().Start(ctx, "process "+d.Type, trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(append(ids, attribute.String("messaging.operation.type", "process"))...))

	disp := DeadLetter
	if err == nil {
		span.SetAttributes(messageAttrs(m.Type, m.Order, m.Attempt)...)
		span.SetAttributes(attribute.Bool("messaging.redelivered", m.Redelivered))
		disp, err = h(ctx, m)
	}
	if err != nil {
		slog.Error("handler failed", "queue", b.queue, "type", d.Type, "err", err)
		disp = failureDisposition(ctx)
	}
	settleErr := b.settle(ctx, d, m, disp)
	span.SetAttributes(attribute.String(attrOutcome, ledgerOutcome(disp, settleErr)))
	endSpan(span, errors.Join(err, settleErr))
	return settleErr
}

// failureDisposition settles a delivery whose handler failed. During shutdown the
// failure is the cancelled context, not the message, so it goes back to the queue;
// otherwise it is poison and is dead-lettered.
func failureDisposition(ctx context.Context) Disposition {
	if ctx.Err() != nil {
		return Requeue
	}
	return DeadLetter
}

// ledgerOutcome says whether this delivery left the queue ("done") or will be
// delivered again ("requeued"). A retry counts as done: it forwards the message as a
// new publish, which carries its own ledger obligations. A failed settle leaves the
// delivery unacked, so the broker delivers it again.
func ledgerOutcome(disp Disposition, settleErr error) string {
	if settleErr != nil || disp == Requeue {
		return "requeued"
	}
	return "done"
}

// received records that this service has taken the message, in a span that ends at
// once. A span is exported only when it ends, so without this a slow handler would
// stay invisible until it finished, possibly after Mentat has judged the run. It does
// not help with messages still waiting in the queue: those have no span yet.
func received(ctx context.Context, eventType string, m Message, ids []attribute.KeyValue) context.Context {
	attrs := append(messageAttrs(eventType, m.Order, m.Attempt), ids...)
	attrs = append(attrs, attribute.String("messaging.operation.type", "receive"))
	ctx, span := tracer().Start(ctx, "receive "+eventType, trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(attrs...))
	span.End()
	return ctx
}

func (b *Bus) settle(ctx context.Context, d amqp.Delivery, m Message, disp Disposition) error {
	switch disp {
	case Ack:
		return d.Ack(false)
	case Requeue:
		return d.Nack(false, true)
	case Retry:
		// Publish before acking: a crash in between duplicates the message, never loses it.
		if err := b.send(ctx, "retry "+m.Type, "", b.queue+".retry", m.Type, m.Order, m.Attempt+1); err != nil {
			return err
		}
		return d.Ack(false)
	case DeadLetter:
		_, span := tracer().Start(ctx, "dead_letter "+d.Type)
		err := d.Nack(false, false)
		endSpan(span, err)
		return err
	default:
		return fmt.Errorf("unknown disposition %d for %s", disp, d.Type)
	}
}

func decode(d amqp.Delivery) (Message, error) {
	m := Message{Type: d.Type, Redelivered: d.Redelivered}
	attempt, ok := d.Headers[headerAttempt].(int64)
	if !ok {
		return m, fmt.Errorf("%s: header %s: expected int64, got %T", d.Type, headerAttempt, d.Headers[headerAttempt])
	}
	m.Attempt = int(attempt)
	if err := json.Unmarshal(d.Body, &m.Order); err != nil {
		return m, fmt.Errorf("decode %s body %q: %w", d.Type, d.Body, err)
	}
	return m, nil
}

func messageAttrs(eventType string, o Order, attempt int) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("messaging.system", "rabbitmq"),
		attribute.String("event.type", eventType),
		attribute.String("order.id", o.ID),
		attribute.Int("messaging.attempt", attempt),
	}
}

// Attribute keys of the obligation ledger, shared with the broker witness.
const (
	attrMessageID   = "messaging.message.id"
	attrDestination = "messaging.destination.name"
	attrConsumers   = "test.ledger.consumers" // read by Mentat's ledger mode
	attrOutcome     = "test.ledger.outcome"   // read by Mentat's ledger mode: done or requeued
)

// deliveryAttrs identify one delivery: which message, taken from which queue. A
// receive or process span carrying them settles the ledger item the witness opened.
func deliveryAttrs(messageID, queue string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String(attrMessageID, messageID),
		attribute.String(attrDestination, queue),
	}
}

// endSpan closes span, marking it failed when err is non-nil.
func endSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

// amqpCarrier lets the OTel propagator read and write AMQP message headers.
type amqpCarrier amqp.Table

func (c amqpCarrier) Get(k string) string {
	s, _ := c[k].(string) // an absent or non-string header carries no trace context
	return s
}
func (c amqpCarrier) Set(k, v string) { c[k] = v }
func (c amqpCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
