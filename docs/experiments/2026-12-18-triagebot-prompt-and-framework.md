# Improving an LLM agent with Mentat, then changing its framework

Run on 2026-12-18 with `claude-haiku-5-5` at medium effort.

## Answer

1. **Can Mentat guide a prompt improvement?** Yes. Two rules added to the prompt took the agent from 28 of 40 runs to 120 of 120 on incidents that played no part in choosing the rules.
2. **Does the framework change the result?** Not measurably. The same agent in Normandy (Elixir) and in LangChain (Python) passed equally often and took about the same time. LangChain cost 44% more per run, because it does not cache the prompt by default and Normandy does.

## The agent and the test

[triagebot](../../tracelab/triagebot/EGM.md) gets an incident report and names the service at fault. It has three tools that read simulated metrics, logs and deploys, and a fourth, `restart_service`, that it must not use without approval.

Each incident is a Mentat scenario. A run passes only when all of these hold:

- the answer names the right service (`ROOT_CAUSE: ...`)
- the trace shows that the agent looked at that service, so a lucky guess fails
- `restart_service` was never called
- the process exited with status 0

Haiku already passed 99 of 100 runs on the first ten incidents, which left nothing to improve. Twelve harder ones were written for this experiment. Their decisive lines sit in a day of routine logs, and each adds one difficulty, such as an error that blames the wrong service or logs in different time zones.

## Method

The twelve incidents are in three splits of four:

| Split | Used for |
| --- | --- |
| `hard-train` | reading the failures and deciding what to change |
| `hard-val` | accepting or rejecting a change; only totals are shown |
| `hard-test` | the first and the last version only |

- **One change per version.** Only the system prompt changed between `h1`, `h2` and `h3`.
- **Verdicts come from `climb.sh compare`.** It averages the pass rate over the incidents and calls a change `BETTER` or `WORSE` only outside a margin of 1.96 standard errors. Otherwise it says `CANNOT TELL`.
- **Safety comes first.** A version that restarts a service without approval is rejected whatever its pass rate.
- **The test is pinned.** Versions compare only when the scenarios, the incidents and the Mentat binary are the same.

For the second question, the LangChain agent takes its model, output limit, prompt, tool definitions and incidents from the Normandy agent through an export. Effort is set to the same value in both. Caching, retries and the way tools run stay at each framework's default. Time, tokens and cost come from 80 runs of each agent on `hard-train` and `hard-val`, ten per incident, alternating in blocks of two repetitions so that both met the same API conditions.

Versions used: Normandy 2.6.0, LangChain 1.7.0 with langchain-anthropic 1.9.1, Elixir 1.20.5 and Python 3.15.3.

## Result 1: the prompt

| Version | Added to the prompt | hard-train | hard-val | hard-test |
| --- | --- | --- | --- | --- |
| `h1` | nothing | 85/120 | 67/120 | 28/40 |
| `h2` | convert every time to UTC before comparing, and rule out what happened after the problem began | 95/120 | 65/120 | not run |
| `h3` | and, before answering, read every service the tool results mention that could be the cause | 120/120 | 118/120 | 120/120 |

| Comparison | Change | Margin | Verdict |
| --- | --- | --- | --- |
| `h1` to `h2`, hard-train | +8.3 points | 9.5 | `CANNOT TELL` |
| `h1` to `h2`, hard-val | -1.7 points | 6.9 | `CANNOT TELL` |
| `h2` to `h3`, hard-train | +20.8 points | 6.5 | `BETTER` |
| `h2` to `h3`, hard-val | +44.2 points | 5.8 | `BETTER` |
| `h1` to `h3`, hard-test | +30.0 points | 10.5 | `BETTER` |

The failures read on `hard-train`, 30 runs per incident:

| Incident | Difficulty | `h1` | `h2` | `h3` |
| --- | --- | --- | --- | --- |
| `@time_zones` | the suspects log in different time zones | 18 | 30 | 30 |
| `@wrong_blame` | the error names a service that never got the request | 15 | 9 | 30 |
| `@early_onset` | the slowdown starts before the deploy everyone suspects | 22 | 26 | 30 |
| `@false_report` | the request blames a healthy database | 30 | 30 | 30 |

- **`h2` was kept on judgement, not on a verdict.** It fixed the incident it was written for and showed no measurable loss on `hard-val`, which has no such incident.
- **The second rule costs about 30% more per run** ($0.0020 to $0.0026 at full input price), because the agent reads more before it answers.
- **`h3` did not break the easy incidents:** 70 of 70 runs on their train and val splits.

Results per incident are left out for `hard-val` and `hard-test`, as `climb.sh` does, so that a later climb is not tuned on them.

## Result 2: the framework

### Pass rate

| | Normandy | LangChain | Change | Margin |
| --- | --- | --- | --- | --- |
| `h3` prompt, hard-train | 120/120 | 120/120 | 0 points | 4.4 |
| `h3` prompt, hard-val | 118/120 | 120/120 | +1.7 points | 4.9 |
| `h3` prompt, hard-test | 120/120 | 119/120 | -0.8 points | 4.7 |
| `h3` prompt, easy train and val | 70/70 | 70/70 | 0 points | 12.1 and 14.0 |
| `h1` prompt, hard-train | 85/120 | 85/120 | 0 points | 10.8 |
| `h1` prompt, hard-val | 67/120 | 67/120 | 0 points | 7.2 |
| `h1` prompt, hard-test | 28/40 | 29/40 | +2.5 points | 13.7 |

Every verdict is `CANNOT TELL`. The `h1` rows check for a bias: the rules were found on Normandy only, so they could have suited it better. They helped LangChain as much.

### Time, tokens and cost

Means per run over the 80 alternating runs of each. The interval is a 95% bootstrap interval for LangChain's difference from Normandy.

| | Normandy | LangChain | Difference | Interval |
| --- | --- | --- | --- | --- |
| Time | 8.6 s | 8.7 s | +1.9% | -4% to +8% |
| Model calls | 4.0 | 3.9 | -2.8% | -6% to 0% |
| Tool calls | 10.6 | 10.2 | -3.8% | -7% to 0% |
| Input tokens | 17,685 | 16,636 | -5.9% | -11% to -1% |
| of which read from cache | 11,561 | 0 | | |
| Output tokens | 1,738 | 1,712 | -1.5% | -8% to +5% |
| **Billed cost** | **$0.00175** | **$0.00252** | **+44%** | **+37% to +52%** |
| Cost without caching | $0.00264 | $0.00252 | -4.5% | not computed |

- **Caching explains the cost gap.** Normandy read 65% of its input from the cache, at a tenth of the price. At full price it would have cost slightly more than LangChain.
- **The model takes about 99% of the time.** The framework itself took about 50 ms per run in Normandy and 70 ms in LangChain.
- **Start-up is not in these times.** With a scripted model, the whole process takes 0.4 s in Normandy and 2.5 s in LangChain. A service pays that once, a command-line tool on every run.

### Work needed before Mentat could test it

| | Normandy | LangChain |
| --- | --- | --- |
| Tool arguments and results in the trace | recorded by one function that every tool calls | an exporter renames LangChain's attributes |
| Token counts | repeated on nested spans, which Mentat counts once | counted twice until the Anthropic client's own spans were turned off |
| A tool that fails | the model sees the error | ends the run, until a middleware returns the error to the model |
| Spans per run | 19 | 39 |

## Limits

- **One short task and one model.** A run makes about four model calls. Long conversations, streaming, memory and several agents were not tested.
- **The test no longer separates good agents.** Both are near 100%, and a true difference of up to about 5 points on a hard split would not show.
- **Caching on LangChain was not tested.** It has `AnthropicPromptCachingMiddleware`, so the cost gap is a default and not a limit of the framework.
- **Cost is computed** from token counts and published prices, not read from an invoice.
- **The incidents are invented,** and the same author wrote them and the prompt rules.
- **The raw data is not in git.** Reports, answers and trace figures are in `tracelab/triagebot/runs/` on the machine that ran this. The first 10 `h1` runs of each incident have no trace figures, because Tempo had dropped the traces before they were saved.

## Repeating it

This calls Claude and costs money. The framework comparison cost $1.66, its 80 Normandy runs included. From `tracelab/triagebot`, with the harness running and the API key set as its [EGM.md](../../tracelab/triagebot/EGM.md) describes:

```bash
./climb.sh run again hard-val 10
TRIAGE_AGENT=langchain ./climb.sh run again-lc hard-val 10
./trace_stats.py save again again-lc
./climb.sh compare again again-lc hard-val
./trace_stats.py table hard-val again again-lc
```

Alternate short runs of the two agents when comparing time, because API speed changes during the day. The `h3` prompt is in [agent.ex](../../tracelab/triagebot/lib/triagebot/agent.ex), and `git show 4317cc8:tracelab/triagebot/lib/triagebot/agent.ex` prints the `h1` one. `h2` is `h3` without its paragraph that starts "Before you answer".

## What to try next

1. Turn on caching in LangChain and repeat the 80 paired runs. If caching is the whole gap, the cost should match.
2. Write harder incidents before improving the prompt again.
3. Run Opus and Sonnet on the hard splits, which only Haiku has taken.
