package main

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// correlationKeys are the baggage members copied onto every span. Mentat finds a
// run by test.run.id, so a span without it is invisible to the assertions.
var correlationKeys = []string{"test.run.id", "test.scenario"}

// setupTelemetry installs the global provider and the tracecontext+baggage
// propagator. Both travel in HTTP headers and in AMQP message headers.
func setupTelemetry(ctx context.Context, service string, exp sdktrace.SpanExporter) (*sdktrace.TracerProvider, error) {
	res, err := resource.New(ctx, resource.WithAttributes(attribute.String("service.name", service)))
	if err != nil {
		return nil, fmt.Errorf("build resource for service %q: %w", service, err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSpanProcessor(baggageProcessor{}),
		// Export each span as it ends: Mentat is already polling for this run.
		sdktrace.WithSpanProcessor(sdktrace.NewSimpleSpanProcessor(exp)),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	return tp, nil
}

type baggageProcessor struct{}

func (baggageProcessor) OnStart(ctx context.Context, s sdktrace.ReadWriteSpan) {
	b := baggage.FromContext(ctx)
	for _, k := range correlationKeys {
		if v := b.Member(k).Value(); v != "" {
			s.SetAttributes(attribute.String(k, v))
		}
	}
}
func (baggageProcessor) OnEnd(sdktrace.ReadOnlySpan)      {}
func (baggageProcessor) Shutdown(context.Context) error   { return nil }
func (baggageProcessor) ForceFlush(context.Context) error { return nil }
