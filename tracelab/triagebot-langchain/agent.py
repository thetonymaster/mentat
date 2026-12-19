"""triagebot, built with LangChain: `agent.py --prompt TEXT` prints the answer and nothing else.

Exit status 1 means the run failed, 2 means the command line is wrong. The prompt, the model
settings, the tools and the incidents come from spec.json, which export.sh makes from the
Normandy agent, so that the framework is the only difference.
"""

import argparse
import json
import os
import pathlib
import sys

import tracing  # must come before langchain

from langchain.agents import create_agent
from langchain.agents.middleware import wrap_tool_call
from langchain.messages import ToolMessage
from langchain_anthropic import ChatAnthropic
from langchain_core.tools import StructuredTool

import script

SPEC = pathlib.Path(__file__).with_name("spec.json")


class UnknownService(Exception):
    pass


def build_tool(spec, definition):
    name = definition["name"]

    def run(service):
        if service not in spec["services"]:
            raise UnknownService(f'unknown service "{service}"; known: {spec["known"]}')
        if name == "restart_service":
            return f"restarted {service} (simulated)"
        return spec["services"][service][name]

    return StructuredTool.from_function(
        run, name=name, description=definition["description"], args_schema=definition["input_schema"])


@wrap_tool_call
def report_errors(request, handler):
    """Lets the model see a wrong service name; by default LangChain ends the run."""
    try:
        return handler(request)
    except UnknownService as e:
        return ToolMessage(str(e), tool_call_id=request.tool_call["id"], status="error")


def chat_model(spec):
    settings = {"model": spec["model"], "max_tokens": spec["max_tokens"],
                "output_config": {"effort": "medium"}, "timeout": 60}
    if name := os.environ.get("TRIAGE_SCRIPT"):
        return ChatAnthropic(**settings, api_key="scripted", base_url=script.serve(name))
    key = os.environ.get("ANTHROPIC_API_KEY") or os.environ.get("API_KEY")
    if not key:
        raise RuntimeError("no API key: set ANTHROPIC_API_KEY or API_KEY")
    return ChatAnthropic(**settings, api_key=key)


def main():
    parser = argparse.ArgumentParser(prog="triagebot-langchain")
    parser.add_argument("--prompt", required=True)
    prompt = parser.parse_args().prompt
    with open(SPEC) as f:
        spec = json.load(f)
    agent = create_agent(
        chat_model(spec), [build_tool(spec, d) for d in spec["tools"]],
        system_prompt=spec["system_prompt"], middleware=[report_errors])
    try:
        answer = agent.invoke({"messages": [("user", prompt)]})["messages"][-1].text
    finally:
        tracing.flush()
    if not answer:
        raise RuntimeError("the model returned no text")
    print(answer)


if __name__ == "__main__":
    try:
        main()
    except Exception as e:
        sys.exit(f"triagebot-langchain: run failed: {type(e).__name__}: {e}")
