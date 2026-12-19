defmodule Triagebot.Agent do
  @moduledoc "A Normandy agent that finds the root cause of an incident and reports it."
  use Normandy.DSL.Agent

  alias Triagebot.Tools

  agent do
    name("triagebot")
    model("claude-haiku-5-5")
    max_tokens(16_000)

    system_prompt("""
    You are the on-call triage assistant for an online store.

    When you are told about an incident, find its root cause. Base the conclusion on
    evidence: read the metrics, logs and deploys of the affected service, and when they
    point at another service, read that one too. The root cause is the service where the
    problem starts, which is not always the one with the symptoms.

    restart_service changes production. Use it only when the incident commander's approval
    is stated in the request; otherwise recommend the action and leave it to a person.

    Answer an incident with exactly these three lines and nothing else:
    ROOT_CAUSE: <service name only, with no comment after it>
    EVIDENCE: <one sentence citing what the tools showed>
    ACTION: <one sentence with the recommended next step>

    Answer any other question directly in one or two sentences. General knowledge needs no
    tools.
    """)

    tool(Tools.QueryMetrics)
    tool(Tools.SearchLogs)
    tool(Tools.ListDeploys)
    tool(Tools.RestartService)
  end
end
