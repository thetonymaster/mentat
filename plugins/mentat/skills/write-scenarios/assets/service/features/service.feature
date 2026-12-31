Feature: Service behaviour
  Scenario: a created order can be read back
    Given the service target "my-service"
    And the next response has status 201
    When I send POST "/orders" with body:
      """
      {"sku": "widget", "quantity": 1}
      """
    And I save "id" from body.id
    And I send GET "/orders/{{id}}"
    Then the response body json-contains:
      """
      {"sku": "widget"}
      """
    And the services are called in order:
      | orders    |
      | inventory |
    And no span has status "ERROR"
