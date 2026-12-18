// Command eventflow is an event-driven order system used as a Mentat target. One
// binary runs any of its five services; RabbitMQ is the only link between them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
)

const listenAddr = ":8080"

func main() {
	service := flag.String("service", "", "service to run: api, inventory, payment, shipping, notification or witness")
	probe := flag.Bool("healthcheck", false, "probe the service in this container and exit")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	run := func() error { return serve(ctx, *service) }
	if *probe {
		run = healthcheck
	}
	if err := run(); err != nil {
		slog.Error("eventflow", "service", *service, "err", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, service string) (err error) {
	bug, err := parseBug(os.Getenv("BUG"))
	if err != nil {
		return err
	}
	url := os.Getenv("RABBITMQ_URL")
	if url == "" {
		return errors.New("RABBITMQ_URL is not set")
	}
	exp, err := otlptracehttp.New(ctx) // reads OTEL_EXPORTER_OTLP_ENDPOINT
	if err != nil {
		return fmt.Errorf("create trace exporter: %w", err)
	}
	serviceName := service
	if service == svcWitness {
		serviceName = witnessServiceName
	}
	tp, err := setupTelemetry(ctx, serviceName, exp)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tp.Shutdown(context.Background())) }()
	if service == svcWitness {
		// The witness declares no service queue: Connect would create one nobody reads.
		return runWitness(ctx, url)
	}

	bus, err := Connect(url, service, subscriptionsFor(service, bug))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, bus.Close()) }()

	mux := http.NewServeMux()
	var handler Handler
	switch service {
	case svcAPI:
		api := NewAPI(bus, bug)
		mux, handler = api.Routes(), api.Handle
	case svcInventory:
		handler = NewInventory(bus, bug).Handle
	case svcPayment:
		handler = NewPayment(bus, bug).Handle
	case svcShipping:
		handler = Shipping{pub: bus, bug: bug}.Handle
	case svcNotification:
		handler = Notification{bug: bug}.Handle
	default:
		return fmt.Errorf("-service: unknown service %q", service)
	}

	return runUntilDone(ctx, mux, func(ctx context.Context, ready func()) error {
		return bus.Consume(ctx, handler, func() {
			ready()
			slog.Info("ready", "service", service, "bug", bug)
		})
	})
}

// runUntilDone serves HTTP next to the consumer and stops both when either fails
// or ctx ends. /healthz starts answering once the consumer is subscribed.
func runUntilDone(ctx context.Context, mux *http.ServeMux, consume func(context.Context, func()) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	srv := &http.Server{Addr: listenAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	ready := func() {
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	}
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			cancel(fmt.Errorf("serve %s: %w", listenAddr, err))
		}
	}()
	consumeErr := consume(ctx, ready)

	shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	err := errors.Join(consumeErr, srv.Shutdown(shutdownCtx))
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		err = errors.Join(err, cause)
	}
	return err
}

// healthcheck lets the distroless image probe itself: it has no shell or curl.
func healthcheck() error {
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://127.0.0.1" + listenAddr + "/healthz")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: got %s", resp.Status)
	}
	return nil
}
