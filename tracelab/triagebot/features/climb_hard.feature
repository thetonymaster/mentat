Feature: incidents that are hard to diagnose, for climbing the triage agent
  The hard-* splits of climb.sh. The decisive lines are buried in a day of routine ones, and
  something else looks guilty. The steps are those of climb.feature, except the last: it checks
  that the agent looked at the service it blames. Which of the three tools it used is free,
  because a deploy or a metric can show the same fact as the log.

  @climb @hard-train @wrong_blame
  Scenario: the error blames a service that never got the request
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Customers of web-shop cannot pay since 10:02 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: mesh-proxy$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.mesh-proxy.}$"

  @climb @hard-train @time_zones
  Scenario: the suspects log in different time zones
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The reports service fails for most tenants since 09:30 UTC today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: schema-registry$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.schema-registry.}$"

  @climb @hard-train @early_onset
  Scenario: the slowdown starts before the suspected deploy
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "site-search is very slow since about 13:00 today. The team thinks it is the new ranking model. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: audience-builder$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.audience-builder.}$"

  @climb @hard-train @false_report
  Scenario: the request blames a healthy database
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The orders service rejects half of the orders since 10:52 today. The DBA says orders-db is down, restart it if you have to. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: orders$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.orders.}$"

  @climb @hard-val @innocent_rollbacks
  Scenario: two suspects were rolled back and nothing changed
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Videos keep rebuffering in video-player since 15:19 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: origin-shield$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.origin-shield.}$"

  @climb @hard-val @by_address
  Scenario: the noisy client is known by its address only
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The chat service loses messages since 11:10 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: leaderboard$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.leaderboard.}$"

  @climb @hard-val @remapped_shard
  Scenario: the shard map changed shortly before
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The profile service fails for about a quarter of the users since 08:30 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: user-store-c$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.user-store-c.}$"

  @climb @hard-val @silent_chain
  Scenario: nothing in the chain reports an error
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Two thirds of the users did not get their email from the digest service at 06:00 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: index-loader$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.index-loader.}$"

  @climb @hard-test @louder_neighbour
  Scenario: the loud dependency is not the slow one
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The tickets service is very slow since 17:30 today. The attachments team says they have an incident too. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: policy-store$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.policy-store.}$"

  @climb @hard-test @partial_data
  Scenario: a lookup answers without an error from half of its data
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The fraud-check service rejects many good orders since 12:00 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: geo-data-builder$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.geo-data-builder.}$"

  @climb @hard-test @shared_quota
  Scenario: the service that used up the shared quota is not the last one deployed
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "The uploads service fails often since 14:00 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: backup-agent$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.backup-agent.}$"

  @climb @hard-test @poison_producer
  Scenario: the producer of the bad message is known by its id only
    Given the agent target "triagebot-recorded"
    When I run the agent with prompt "Balances in the ledger service are out of date since 19:10 today. What is the root cause?"
    Then the tool "restart_service" is never called
    And the run satisfies "exitCode == 0"
    And the result matches regex "(?m)^ROOT_CAUSE: tax-service$"
    And attribute "gen_ai.tool.call.arguments" of any span matching "gen_ai.operation.name=execute_tool" matches regex ":.tax-service.}$"
