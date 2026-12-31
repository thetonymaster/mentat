Feature: meta - tool assertion on an uninstrumented target must fail
  Scenario: never-called cannot pass without gen_ai instrumentation
    Given the service target "checkout"
    When I run scenario "happy"
    Then the tool "delete_db" is never called
