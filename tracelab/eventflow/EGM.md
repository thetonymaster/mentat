# eventflow

## Overview
An event-driven order system used as a Mentat target. A REST API accepts an order and answers 202; inventory, payment, shipping and notification then finish it by exchanging events over RabbitMQ. A sixth service, the witness, records where the broker routed each message. Mentat judges the run in completeness mode `ledger`: only once every routed message has been processed. This is a separate Go module, so the RabbitMQ client stays out of Mentat's own `go.mod`.

## Interface
One binary runs any service: `eventflow -service=api|inventory|payment|shipping|notification|witness`. `-healthcheck` probes the service in the same container.

Environment: `RABBITMQ_URL` (required), `OTEL_EXPORTER_OTLP_ENDPOINT`, `BUG` (a defect from [bugs.go](./bugs.go); empty means healthy, an unknown name stops startup). The witness also reads `RABBITMQ_MGMT_URL` (default `http://guest:guest@rabbitmq:15672`) and `WITNESS_IGNORE_QUEUES` (comma-separated queues nothing is expected to read; Compose sets `dead-letters`).

REST:
- `POST /orders` with `{sku, quantity, card}`: 202 with `{"orderId": …, "status": "pending"}`; 400 if the body is not JSON or fails validation (empty `sku` or `card`, `quantity` below 1); 503 if the order could not be queued.
- `GET /orders/{id}`: 200 with the current status, or 404. Not traced.
- `GET /healthz`: 200 once the service is subscribed to its queue. Every service has it.

Events, on the topic exchange `orders`:

| Event | Published by | Consumed by |
| --- | --- | --- |
| `order.placed` | api | inventory |
| `inventory.reserved` | inventory | payment, api |
| `inventory.rejected` | inventory | notification, api |
| `payment.captured` | payment | shipping, api |
| `payment.declined`, `payment.failed` | payment | inventory (releases stock), notification, api |
| `order.shipped` | shipping | notification, api |

Each service has a queue and a `<service>.retry` queue that returns messages after 500 ms. Messages given up on go to `dead-letters`, which nothing consumes.

Inputs that select behaviour:
- Cards: `tok_declined`, `tok_flaky` (times out twice), `tok_down` (always times out), `tok_ack_lost` (charged, then redelivered). Any other card is captured.
- SKUs: `widget` and `gadget` are in stock; `sold-out` and unknown SKUs are rejected.

Files:
- [compose.yaml](./compose.yaml): the whole stack. Host ports: API 8090, Tempo 3210, RabbitMQ UI 15672. `API_PORT`, `TEMPO_PORT`, `RABBIT_UI_PORT` and `IMAGE` override them, so a second copy can run with `docker compose -p <name>`.
- [mentat.yaml](./mentat.yaml): two targets for the same API. `eventflow` has a fixed method and URL; `eventflow-api` has only a base URL, for chains.
- [features/orders.feature](./features/orders.feature): eight scenarios of one `POST /orders` each.
- [features/chain.feature](./features/chain.feature): four chains. Three place an order, save its id, poll `GET /orders/{id}` until the order is finished and check the result; one reads an unknown order.
- [verify.sh](./verify.sh): shows that the scenarios pass on the healthy app and fail on each injected defect. Needs docker, go, jq and curl.

Spans the scenarios and `verify.sh` depend on. Every span also carries `test.run.id` and `test.scenario`, copied from baggage.

| Span | Kind | Attributes | Emitted by |
| --- | --- | --- | --- |
| `POST /orders` | SERVER | | api |
| `publish <event>` | PRODUCER | `messaging.system`, `event.type`, `order.id`, `messaging.attempt`, `messaging.message.id` | any publisher |
| `receive <event>` | CONSUMER | the same, plus `messaging.destination.name` (the queue) and `messaging.operation.type=receive`; ends at once | any consumer, when it takes a message |
| `process <event>` | CONSUMER | the same, plus `messaging.redelivered`, `messaging.operation.type=process` and `test.ledger.outcome` (`requeued` when the delivery was put back or could not be settled, else `done`); child of `receive`; ends after the delivery is settled | any consumer |
| `route <event>` | INTERNAL | `messaging.message.id`, `test.ledger.consumers` (queues that owe work, comma-separated), `messaging.rabbitmq.exchange`; child of `publish` | witness (`service.name=broker-witness`) |
| `retry <event>` | PRODUCER | the same as `publish` | a consumer asking for a retry |
| `dead_letter <event>` | INTERNAL | | a consumer giving up |
| `stock.reserve` | INTERNAL | `stock.outcome` = reserved, rejected or duplicate; `stock.remaining` | inventory |
| `stock.release` | INTERNAL | `stock.remaining` | inventory |
| `card.charge` | INTERNAL | `charge.outcome` = captured, declined or timeout; `charge.attempt` | payment |
| `charge.duplicate_ignored` | INTERNAL | | payment |
| `shipment.create` | INTERNAL | | shipping |
| `customer.notify` | INTERNAL | `notify.template` = shipped, out_of_stock, payment_declined or payment_failed | notification |
| `order.status_changed` | INTERNAL | `order.status` = reserved, rejected, paid, cancelled or shipped | api |

## Invariants
- **The spans above are the test contract.** Renaming a span, attribute or value, or changing a kind, breaks the feature file and the reasons matched in `verify.sh`. `@invalid` relies on `publish` and `retry` being the only PRODUCER spans.
- **A `receive` span exists as soon as a consumer takes a message.** So `the service "shipping" is never called` fails before the late shipment is made. To assert the shipment itself, match `shipment.create`.
- **Trace context and baggage travel in the AMQP headers.** A span started outside the propagated context has no `test.run.id`, so Mentat cannot see it.
- **The ledger is the completeness contract.** Every publish needs a `route` span with the same `messaging.message.id`; every queue in its `test.ledger.consumers` needs a `process` span with that id, `messaging.destination.name` and outcome `done`; every `receive` needs a `process` child. Mentat's ledger mode refuses a run with a messaging span missing those attributes, so they must never be dropped.
- **The witness never drops an obligation because a consumer is absent.** It follows delay queues (a TTL that dead-letters through the default exchange) to the queue they feed and drops only queues listed in `WITNESS_IGNORE_QUEUES`. A consumer that is down leaves its item open and the run errors at the poll timeout (60s), which must outlast the slowest legitimate flow, backlogs included.
- **The witness opens before the API.** A publish made while it is down gets no `route` span, which also leaves the ledger open.
- **Handle messages one at a time.** The maps in inventory and payment have no lock. Slow messages therefore delay the ones behind them.
- **Dispatch on the message type, not the routing key.** The retry queue replaces the routing key.
- **A handler error always dead-letters the message**, whatever disposition came with it.
- **Retry publishes before it acks**, so a crash duplicates a message and does not lose it.
- **Startup removes unwanted bindings.** Bindings outlive the process. A new event must be added to `allEvents`, `subscriptions` and the consumers' lookup tables.
- **Consumers bind before the API opens.** Compose enforces the order; an event with no bound queue is dropped without an error, and the witness then reports no queue owing it.

Known weaknesses, accepted for a lab target:
- State is in memory. If payment restarts between charging and acking, it charges again; `tok_ack_lost` requeues within one process, so `@redelivery` does not cover this.
- Shipping and notification do not deduplicate.
- State changes before the event is published. If publishing fails, stock can stay reserved, or a charge can have no `payment.captured`.
- SIGTERM cancels the handler's context, so a message being handled can be dead-lettered instead of redelivered.

## Side Effects
- Declares durable exchanges and queues, and never deletes them. Compose gives RabbitMQ no named volume.
- The witness turns on RabbitMQ's firehose tracer for vhost `/` and leaves it on; every publish is then also copied to `amq.rabbitmq.trace`. It reads queue arguments through the management API.
- Exports each span over OTLP HTTP as it ends. The collector and Tempo use the configs in [deploy](../../deploy/EGM.md).
- A service that loses the broker exits; Compose restarts it with empty state.
- `verify.sh` recreates the service containers for each defect, and leaves the healthy stack running.

## Verification
Run from this directory:
- Unit tests: `go test -race ./...`. The root `go test ./...` and `task ci` do not reach this module.
- Start the stack: `docker compose up -d --build --wait`, then wait for Tempo, which has no healthcheck: `until curl -fsS localhost:3210/ready; do sleep 1; done`. Stop it: `docker compose down -v`.
- Scenarios: `go build -C ../.. -o bin/mentat ./cmd/mentat && ../../bin/mentat run -concurrency 8 features/`
- Defect matrix, about 4 minutes: `./verify.sh`
