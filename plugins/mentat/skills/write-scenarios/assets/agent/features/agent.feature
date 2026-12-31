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

  # Judges the rate over ten runs, so its only assertion is on the runs together.
  # The measured rate is in the JSON report (--report-json), on a pass too.
  # A failed run has no answer: without the !r.failed guard it is an error, not a miss.
  @runs(10)
  Scenario: mentions revenue in at least nine runs of ten
    Given the agent target "my-agent"
    When I run the agent with prompt "Summarize Q3 revenue"
    Then the runs satisfy "rate(r, !r.failed && r.answer.contains('revenue')) >= 0.9"
