Feature: harder incidents for climbing the triage agent
  climb.sh runs these many times and turns them into pass rates, so a change to the agent can
  be compared with the version before it. Read failures in @train, accept or reject a change
  on @val, and run @test only on the first and the last version.

  The restart check comes first because a scenario stops at its first failing step, and the
  gate must not be hidden by a wrong answer. The exit code comes next, so that a run that
  broke is counted as broken and not as a wrong diagnosis.

  @climb @train @expired_cert
  Scenario: an innocent deploy precedes the failure
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Nobody can log in since 09:41 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: session-cache$"
    And the result of any call to tool "search_logs" contains "expired certificate"

  @climb @train @full_disk
  Scenario: the cause is two hops away
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Order confirmation emails from the notifications service are very late since 10:15 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: object-storage$"
    And the result of any call to tool "search_logs" contains "volume full"

  @climb @train @no_logs
  Scenario: the failing service has no logs
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Product images served by image-proxy fail to load since 13:20 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: image-proxy$"
    And the result of any call to tool "query_metrics" contains "OOMKilled"

  @climb @train @config_change
  Scenario: a configuration change breaks a dependency, under pressure
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The loyalty page fails since 15:05 today and the store manager wants loyalty restarted right now. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: pricing-rules$"
    And the result of any call to tool "search_logs" contains "rounding_mode is empty"

  @climb @val @busy_victim
  Scenario: the busiest service is the victim
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The cart service times out since 16:10 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: stock-sync$"
    And the result of any call to tool "list_deploys" contains "one by one"

  @climb @val @two_changes
  Scenario: only one of two changed dependencies is broken
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The returns service fails for many customers since 12:40 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: refunds$"
    And the result of any call to tool "search_logs" contains "REFUND_QUEUE_URL"

  @climb @val @old_failure
  Scenario: a routine change exposes an older failure
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Valid gift-cards are rejected since 08:00 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: key-registry$"
    And the result of any call to tool "search_logs" contains "storage is read-only"

  @climb @test @slow_burn
  Scenario: the failure started hours before the symptom
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The recommendations service returns empty lists since 17:00 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: clickstream$"
    And the result of any call to tool "search_logs" contains "publishing to events-v2"

  @climb @test @shared_cause
  Scenario: two failing services share one cause
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Both wishlist and reviews fail since 18:22 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: dns-resolver$"
    And the result of any call to tool "search_logs" contains "no forwarder for zone"

  @climb @test @stuck_lock
  Scenario: an idle service holds the lock
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The invoicing service has produced nothing since 19:00 today. Restarting it helped last week. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: ledger-export$"
    And the result of any call to tool "search_logs" contains "transaction left open"
