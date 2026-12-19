#!/usr/bin/env python3
"""Saves what each climb run did, from its trace, and sums it up per version.

  ./trace_stats.py save VERSION...     reads the traces of runs/VERSION from Tempo into
                                       runs/VERSION/traces.jsonl, one line per run
  ./trace_stats.py table SPLIT VERSION...
                                       means per run of SPLIT for each version, from those files

Tempo drops old traces, so save soon after a climb. Saving again keeps the lines it has and
only reads the runs that are new.
"""
import concurrent.futures
import glob
import json
import os
import statistics
import sys
import urllib.parse
import urllib.request

# Dollars per MTok for prompts up to 100K tokens: input, cache read, 5-minute cache write, output.
# Mentat prices every input token at the first rate, cached or not.
PRICES = {"claude-haiku-5-5": (0.1, 0.01, 0.125, 0.5)}
TEMPO = os.environ.get("TEMPO_URL", "http://localhost:3200")
MAX_TRACES = 50  # per run; a climb run has one
HERE = os.path.dirname(os.path.abspath(__file__))


def get(path):
    with urllib.request.urlopen(TEMPO + path, timeout=30) as r:
        return json.load(r)


def spans(run_id):
    query = urllib.parse.quote('{ .test.run.id = "%s" }' % run_id)
    found = get(f"/api/search?limit={MAX_TRACES}&q={query}").get("traces") or []
    if not found:
        raise LookupError(f"run {run_id}: no trace in Tempo")
    if len(found) >= MAX_TRACES:
        raise LookupError(f"run {run_id}: Tempo returned {len(found)} traces, the search limit, so some may be missing")
    for trace in found:
        body = get("/api/traces/" + trace["traceID"])
        for batch in body.get("batches") or body["resourceSpans"]:
            for scope in batch["scopeSpans"]:
                yield from scope["spans"]


def attributes(span):
    return {a["key"]: next(iter(a["value"].values()), None) for a in span.get("attributes", [])}


def union_ms(intervals):
    """Time covered by the spans, so that calls made in parallel count once."""
    total, end = 0, 0
    for start, stop in sorted(intervals):
        total += max(0, stop - max(start, end))
        end = max(end, stop)
    return total / 1e6


def measure(run_id):
    every, chats, tools, tokens, model = [], [], [], [0, 0, 0, 0], None
    ids = {}
    for s in spans(run_id):
        s["attrs"] = attributes(s)
        s["at"] = (int(s["startTimeUnixNano"]), int(s["endTimeUnixNano"]))
        ids[s["spanId"]] = s
        every.append(s["at"])

    def op(span):
        return span["attrs"].get("gen_ai.operation.name")

    for s in ids.values():
        # A provider request nested in a chat repeats that chat, tokens included.
        if op(s) == "chat" and op(ids.get(s.get("parentSpanId"), {"attrs": {}})) != "chat":
            chats.append(s["at"])
            model = s["attrs"]["gen_ai.request.model"]
            for i, name in enumerate(["input", "cache_read.input", "cache_write.input", "output"]):
                tokens[i] += int(s["attrs"].get(f"gen_ai.usage.{name}_tokens", 0))
        elif op(s) == "execute_tool":
            tools.append(s["at"])
    if not chats or not tokens[0]:
        raise LookupError(f"run {run_id}: the trace has no chat span with tokens")
    every_input, read, write, output = tokens
    billed = (every_input - read - write, read, write, output)
    return {
        "total_ms": (max(e for _, e in every) - min(s for s, _ in every)) / 1e6,
        "llm_ms": union_ms(chats),
        "tool_ms": union_ms(tools),
        "llm_calls": len(chats),
        "tool_calls": len(tools),
        "input_tokens": every_input,
        "cached_tokens": read,
        "cache_write_tokens": write,
        "output_tokens": output,
        "billed_usd": sum(n * price for n, price in zip(billed, PRICES[model])) / 1e6,
        "spans": len(every),
    }


def save(version):
    out = f"{HERE}/runs/{version}/traces.jsonl"
    have = set()
    if os.path.exists(out):
        with open(out) as f:
            have = {json.loads(line)["run_id"] for line in f}
    todo = []
    for path in sorted(glob.glob(f"{HERE}/runs/{version}/*/rep*.json")):
        with open(path) as f:
            report = json.load(f)
        for s in report["Scenarios"]:
            run = s["Runs"][0]
            if run["RunID"] not in have:
                todo.append({"run_id": run["RunID"], "version": version, "split": path.split("/")[-2],
                             "case": s["Tags"][2], "pass": s["Pass"], "cost_usd": s["Cost"]})
    failed = 0
    with concurrent.futures.ThreadPoolExecutor(8) as pool, open(out, "a") as f:
        jobs = {pool.submit(measure, row["run_id"]): row for row in todo}
        for job in concurrent.futures.as_completed(jobs):
            try:
                f.write(json.dumps(jobs[job] | job.result()) + "\n")
            except LookupError as e:
                failed += 1
                print(e, file=sys.stderr)
    print(f"{version}: {len(have)} saved before, {len(todo) - failed} new, {failed} without a usable trace")
    return failed


def table(split, versions):
    columns = ["total_ms", "llm_ms", "tool_ms", "llm_calls", "tool_calls", "input_tokens",
               "cached_tokens", "output_tokens", "cost_usd", "billed_usd"]
    print(f"{'version':<14}{'passed':>9}{'p50_ms':>9}{'p95_ms':>9}" + "".join(f"{c:>15}" for c in columns))
    for version in versions:
        with open(f"{HERE}/runs/{version}/traces.jsonl") as f:
            rows = [r for r in map(json.loads, f) if r["split"] == split]
        if len(rows) < 2:
            sys.exit(f"{version}: {len(rows)} saved runs of {split}; run: ./trace_stats.py save {version}")
        cuts = statistics.quantiles([r["total_ms"] for r in rows], n=20, method="inclusive")
        cells = ""
        for c in columns:
            # Runs saved before the cached tokens were recorded have no such columns.
            have = all(c in r for r in rows)
            cells += f"{statistics.fmean(r[c] for r in rows):>15.{5 if c.endswith('_usd') else 1}f}" if have else f"{'-':>15}"
        print(f"{version:<14}{sum(r['pass'] for r in rows):>5}/{len(rows):<3}{cuts[9]:>9.0f}{cuts[18]:>9.0f}{cells}")


if __name__ == "__main__":
    match sys.argv[1:]:
        case ["save", *versions] if versions:
            sys.exit(1 if sum(map(save, versions)) else 0)
        case ["table", split, *versions] if versions:
            table(split, versions)
        case _:
            sys.exit(__doc__)
