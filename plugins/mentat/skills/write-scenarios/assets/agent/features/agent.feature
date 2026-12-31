Feature: Agent behaviour
  Scenario: answers from a search, within budget
    Given the agent target "my-agent"
    When I run the agent with prompt "Summarize Q3 revenue"
    Then the agent calls tools in order:
      | search    |
      | summarize |
    And the tool "delete_record" is never called
    And total tokens are under 5000
    And no span has status "ERROR"
    And the result contains "revenue"
