#!/usr/bin/env python3
"""Computes the cost-log columns of each gate from a Claude Code session transcript.

Usage:
  python3 -I migration/scripts/session_cost.py ~/.claude/projects/<project>/<session-id> \\
      migration/cost-log.tsv

The first argument is the transcript without ".jsonl". Its subagent transcripts are in
the directory of the same name. The script reads the gate names and times from the cost
log, and prints for each gate: active minutes, tokens, subagents spawned, and the cost
in USD. A gate's phase starts at the previous gate's time.

- Tokens: input, output, cache reads and cache writes of every API response in the
  phase, the subagents' responses included.
- Active minutes: the sum of the pauses between transcript events that are at most
  15 minutes long. A longer pause is idle time, for example a wait for the owner.
- Cost: each response's tokens at the rates of the model that served it, as its
  transcript records it. Subagents often run on another model than the session. The
  rates are Anthropic's API list prices per 1M tokens: input, output, cache read, and
  cache writes at 1.25x input (5-minute TTL) and 2x input (1-hour TTL). The Opus rates
  reproduce the client's own cost tracker ("cost-state" records) exactly. Claude Haiku
  5.5 costs five times as much when the prompt is over 100K tokens. Its cache-read rate
  is not in the price list used here, so it is taken as 0.1x input. A model that isn't in
  RATES stops the script, so that no response is priced at a guess.

After the gates, the script prints each gate's cost by model.
"""
import json, sys, glob
from datetime import datetime, timezone
D = sys.argv[1]
GAP = 15 * 60  # a pause longer than this is idle time
M = 1e-6  # USD per token, from USD per 1M tokens
RATES = {  # input, output, cache read, cache write 5m, cache write 1h
    "claude-opus-5-5": (4 * M, 20 * M, 0.20 * M, 5 * M, 8 * M),
    "claude-sonnet-5-5": (2 * M, 10 * M, 0.10 * M, 2.5 * M, 4 * M),
    "claude-sonnet-5-6": (2 * M, 10 * M, 0.10 * M, 2.5 * M, 4 * M),
    "claude-haiku-5-5": (0.10 * M, 0.50 * M, 0.01 * M, 0.125 * M, 0.20 * M),
}
HAIKU_LONG_PROMPT = 100_000  # over this many prompt tokens, Haiku 5.5 costs 5x
SYNTHETIC = "<synthetic>"  # client-generated messages, which carry no tokens


def rates(model, prompt_tokens):
    if model not in RATES:
        sys.exit(f"no rates for model {model!r}: add it to RATES")
    r = RATES[model]
    if model == "claude-haiku-5-5" and prompt_tokens > HAIKU_LONG_PROMPT:
        r = tuple(5 * x for x in r)
    return r


GATES = [tuple(line.split("\t")[:2]) for line in open(sys.argv[2]).read().splitlines()[1:] if line]
ts = lambda s: datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()
ends = [(name, ts(t)) for name, t in GATES]

def phase(t):
    for name, end in ends:
        if t <= end + 59:  # gate times have minute precision
            return name
    return None

def messages(path):
    seen = {}
    times = []
    for line in open(path):
        d = json.loads(line)
        if "timestamp" in d:
            times.append(ts(d["timestamp"]))
        m = d.get("message") if d.get("type") == "assistant" else None
        if m and m.get("usage") and m.get("id"):
            seen[m["id"]] = (ts(d["timestamp"]), m.get("model", ""), m["usage"])
    return list(seen.values()), times

tot = {n: dict(tokens=0, cost=0.0, agents=0, by_model={}) for n, _ in GATES}
times = []
main_msgs, t = messages(D + ".jsonl"); times += t
all_msgs = list(main_msgs)
for p in sorted(glob.glob(D + "/subagents/agent-*.jsonl")):
    msgs, t = messages(p); times += t
    all_msgs += msgs
    if t and phase(min(t)):
        tot[phase(min(t))]["agents"] += 1
for t0, model, u in all_msgs:
    n = phase(t0)
    if not n:
        continue
    cc = u.get("cache_creation") or {}
    w5, w1 = cc.get("ephemeral_5m_input_tokens", 0), cc.get("ephemeral_1h_input_tokens", 0)
    if not cc:
        w5 = u.get("cache_creation_input_tokens", 0)
    counts = (u.get("input_tokens", 0), u.get("output_tokens", 0), u.get("cache_read_input_tokens", 0), w5, w1)
    if model == SYNTHETIC:
        if sum(counts):
            sys.exit(f"a {SYNTHETIC} message has tokens: {u}")
        continue
    cost = sum(a * b for a, b in zip(counts, rates(model, counts[0] + counts[2] + w5 + w1)))
    tot[n]["tokens"] += sum(counts)
    tot[n]["cost"] += cost
    by = tot[n]["by_model"].setdefault(model, [0, 0.0])
    by[0] += sum(counts)
    by[1] += cost
# Active time: the union of the pauses between events that are at most GAP long.
times.sort()
active = {n: 0.0 for n in tot}
for a, b in zip(times, times[1:]):
    if b - a <= GAP and phase(b):
        active[phase(b)] += b - a
for n, _ in GATES:
    v = tot[n]
    print(f"{n}\t{round(active[n]/60)}\t{v['tokens']}\t{v['agents']}\t${v['cost']:.2f}")
print()
for n, _ in GATES:
    for model, (tokens, cost) in sorted(tot[n]["by_model"].items()):
        print(f"{n}\t{model}\t{tokens}\t${cost:.2f}")
