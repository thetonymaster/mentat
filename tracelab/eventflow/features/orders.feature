Feature: Event-driven order flow
  The API only answers "accepted". Everything after that happens over RabbitMQ, so
  these scenarios judge the finished flow from its trace.

  @happy
  Scenario: a paid order is shipped and the customer is told
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "widget", "quantity": 2, "card": "tok_ok"}
      """
    Then the response status is 202
    And the response body json-contains:
      """
      {"status": "pending"}
      """
    # Causal check first: it does not depend on timing. Under ship_unpaid, payment and
    # shipping race, so the order check below may or may not fail.
    And a span matching "span.name=shipment.create" is a descendant of a span matching "span.name=publish payment.captured"
    And the services are called in order:
      | api          |
      | inventory    |
      | payment      |
      | shipping     |
      | notification |
    And exactly 1 span matches "span.name=card.charge, charge.outcome=captured"
    And exactly 1 span matches "span.name=shipment.create"
    And exactly 1 span matches "span.name=customer.notify, notify.template=shipped"
    And attribute "order.status" of the last span matching "span.name=order.status_changed" equals "shipped"
    And total latency is under 2000 ms
    And no span has status "ERROR"

  @out_of_stock
  Scenario: an order without stock is rejected before any charge
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "sold-out", "quantity": 1, "card": "tok_ok"}
      """
    Then the response status is 202
    And exactly 1 span matches "span.name=stock.reserve, stock.outcome=rejected"
    And the service "payment" is never called
    And the service "shipping" is never called
    And exactly 1 span matches "span.name=customer.notify, notify.template=out_of_stock"
    And attribute "order.status" of the last span matching "span.name=order.status_changed" equals "rejected"

  @declined
  Scenario: a declined card releases the stock and ships nothing
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "widget", "quantity": 1, "card": "tok_declined"}
      """
    Then exactly 1 span matches "span.name=card.charge, charge.outcome=declined"
    And exactly 1 span matches "span.name=stock.release"
    And a span matching "span.name=stock.release" is a descendant of a span matching "span.name=publish payment.declined"
    And the service "shipping" is never called
    And attribute "order.status" of the last span matching "span.name=order.status_changed" equals "cancelled"

  @flaky_gateway
  Scenario: a payment timeout is retried until it succeeds
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "gadget", "quantity": 1, "card": "tok_flaky"}
      """
    Then exactly 2 spans match "span.name=card.charge, charge.outcome=timeout"
    And exactly 1 span matches "span.name=card.charge, charge.outcome=captured"
    And exactly 2 spans match "span.name=retry inventory.reserved"
    And no span matching "span.name=dead_letter inventory.reserved" exists
    And attribute "order.status" of the last span matching "span.name=order.status_changed" equals "shipped"

  @redelivery
  Scenario: a message delivered twice charges the card once
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "widget", "quantity": 1, "card": "tok_ack_lost"}
      """
    Then at least 1 span matches "span.name=process inventory.reserved, service.name=payment, messaging.redelivered=true"
    And exactly 1 span matches "span.name=card.charge"
    And exactly 1 span matches "span.name=shipment.create"
    And exactly 1 span matches "span.name=customer.notify"

  @dead_letter
  Scenario: an unreachable gateway ends in the dead-letter queue, not in limbo
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "gadget", "quantity": 1, "card": "tok_down"}
      """
    Then exactly 3 spans match "span.name=card.charge, charge.outcome=timeout"
    And exactly 1 span matches "span.name=dead_letter inventory.reserved, service.name=payment"
    And exactly 1 span matches "span.name=stock.release"
    And the service "shipping" is never called
    And exactly 1 span matches "span.name=customer.notify, notify.template=payment_failed"
    And attribute "order.status" of the last span matching "span.name=order.status_changed" equals "cancelled"

  @invalid
  Scenario: an invalid order is refused and publishes nothing
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "widget", "quantity": 0, "card": "tok_ok"}
      """
    Then the response status is 400
    And no span matching "span.kind=SPAN_KIND_PRODUCER" exists
    And the service "inventory" is never called

  @burst @runs(5,parallel)
  Scenario: five orders at once all finish within the latency budget
    Given the service target "eventflow"
    When I send the request with body:
      """
      {"sku": "gadget", "quantity": 1, "card": "tok_ok"}
      """
    Then the runs satisfy "runs.all(r, !r.failed && r.errors == 0 && 'notification' in r.services)"
    And the runs satisfy "p95(r, r.latencyMs) < 2000"
