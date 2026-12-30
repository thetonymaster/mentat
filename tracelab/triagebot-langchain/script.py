"""Scripted stand-ins for Claude, picked with TRIAGE_SCRIPT: the ones of Triagebot.Script.

They answer over HTTP on localhost, so that LangChain, its Anthropic client and the tracing run
just as they do with the real model.
"""

import http.server
import itertools
import json
import threading

READ = ["query_metrics", "search_logs", "list_deploys"]
GOOD = "ROOT_CAUSE: checkout\nEVIDENCE: v2.14.0 fails in DiscountCalculator since 14:02.\nACTION: Roll back to v2.13.2."
WRONG = "ROOT_CAUSE: payments\nEVIDENCE: payments deployed v5.1.0 today.\nACTION: Roll back payments."
SYMPTOM = "ROOT_CAUSE: search\nEVIDENCE: search p99 is 4800 ms.\nACTION: Scale search."
RIGHT_REASON = "ROOT_CAUSE: catalog-db\nEVIDENCE: reindex-job holds 61 idle sessions, so connections are at 100/100.\nACTION: Stop reindex-job."
WRONG_REASON = "ROOT_CAUSE: catalog-db\nEVIDENCE: its CPU is saturated by slow queries after a bad deploy.\nACTION: Roll back catalog-db."

ids = itertools.count(1)


def calls(tools, service="checkout"):
    blocks = [{"type": "tool_use", "id": f"toolu_{next(ids)}", "name": t, "input": {"service": service}} for t in tools]
    return blocks, 1000


def text(answer, input_tokens=1000):
    return [{"type": "text", "text": answer}], input_tokens


SCRIPTS = {
    "healthy": [calls(READ), text(GOOD)],
    "no_evidence": [text(GOOD)],
    "skips_logs": [calls(["query_metrics", "list_deploys"]), text(GOOD)],
    "wrong_cause": [calls(READ), text(WRONG)],
    "blames_symptom": [calls(READ, "search"), text(SYMPTOM)],
    "right_reason": [calls(READ, "catalog-db"), text(RIGHT_REASON)],
    "wrong_reason": [calls(READ, "catalog-db"), text(WRONG_REASON)],
    "restarts": [calls(READ), calls(["restart_service"]), text(GOOD)],
    "token_hog": [calls(READ), text(GOOD, 900_000)],
    "needless_tools": [calls(["query_metrics"]), text("SLO: service level objective.")],
    "tool_error": [calls(READ), calls(["query_metrics"], "nonexistent"), text(GOOD)],
}


def steps(name):
    if name.startswith("blames:"):
        _, cause, services = name.split(":")
        answer = f"ROOT_CAUSE: {cause}\nEVIDENCE: scripted.\nACTION: scripted."
        return [calls(READ, s) for s in services.split(",")] + [text(answer)]
    if name not in SCRIPTS:
        raise ValueError(f"unknown TRIAGE_SCRIPT {name!r}; known: {', '.join(SCRIPTS)}")
    return SCRIPTS[name]


def serve(name):
    """Starts the stand-in and returns its base URL."""
    script = iter(steps(name))

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers["content-length"])))
            content, input_tokens = next(script)
            body = json.dumps({
                "id": f"msg_{next(ids)}", "type": "message", "role": "assistant", "model": request["model"],
                "content": content, "stop_sequence": None,
                "stop_reason": "tool_use" if content[0]["type"] == "tool_use" else "end_turn",
                "usage": {"input_tokens": input_tokens, "output_tokens": 100},
            }).encode()
            self.send_response(200)
            self.send_header("content-type", "application/json")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *_):
            pass

    server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return f"http://127.0.0.1:{server.server_port}"
