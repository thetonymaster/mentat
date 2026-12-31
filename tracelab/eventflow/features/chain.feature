Feature: Chained requests against the order flow

  @chain_shipped
  Scenario: a paid order can be read back as shipped
    Given the service target "eventflow-api"
    And the next response has status 202
    When I send POST "/orders" with body:
      """
      {"sku": "widget", "quantity": 1, "card": "tok_ok"}
      """
    And I save "id" from body.orderId
    And I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]
    Then the response body json-contains:
      """
      {"status": "shipped"}
      """
    And exactly 1 span matches "span.name=card.charge, charge.outcome=captured"
    And exactly 1 span matches "span.name=shipment.create"
    And the services are called in order:
      | api          |
      | inventory    |
      | payment      |
      | shipping     |
      | notification |

  @chain_declined
  Scenario: a declined order is never shipped and ends cancelled
    Given the service target "eventflow-api"
    And the next response has status 202
    When I send POST "/orders" with body:
      """
      {"sku": "widget", "quantity": 1, "card": "tok_declined"}
      """
    And I save "id" from body.orderId
    And I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]
    Then the service "shipping" is never called
    And the response body json-contains:
      """
      {"status": "cancelled"}
      """

  @chain_rejected
  Scenario: a sold-out order ends rejected
    Given the service target "eventflow-api"
    And the next response has status 202
    When I send POST "/orders" with body:
      """
      {"sku": "sold-out", "quantity": 1, "card": "tok_ok"}
      """
    And I save "id" from body.orderId
    And I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]
    Then the response body json-contains:
      """
      {"status": "rejected"}
      """

  @chain_missing
  Scenario: an unknown order is a declared 404
    Given the service target "eventflow-api"
    And the next response has status 404
    When I send GET "/orders/does-not-exist"
    Then the response status is 404
