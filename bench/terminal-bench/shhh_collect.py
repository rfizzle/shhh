"""One row per trial of a Harbor job that ran shhh.

    python3 bench/terminal-bench/shhh_collect.py .cache/terminal-bench/jobs/<job>
    python3 bench/terminal-bench/shhh_collect.py --json .cache/terminal-bench/jobs/<job>

A row is the task, Harbor's verdict (the verifier's reward; 1.0 is a pass),
the agent's wall time as Harbor timed it, and what shhh's own files say: its
exit status, the rounds its stream reached, tokens in and out, and the cost
as shhh priced it. It reads files only, needs nothing but the standard
library, and is what the adapter calls to fill Harbor's own usage fields.
"""

from __future__ import annotations

import argparse
import json
import sys
from datetime import datetime
from pathlib import Path
from typing import Any

# What the adapter's run leaves in a trial's agent directory.
STREAM = "shhh.jsonl"
STDERR = "shhh.stderr.txt"
EXIT = "shhh.exit"
OBSERVE = "shhh-observe.json"
WALL = "shhh.wall"
FAKE_LOG = "fakeprovider.log"


def summarise(agent_dir: Path) -> dict[str, Any]:
    """What one trial's agent directory says about shhh's run.

    Read from the files the run wrote: the exit status, the event stream
    (rounds, running usage, the close line) and the record export (tokens and
    cost as shhh priced them). A field the files do not hold is absent, not
    zero.
    """
    out: dict[str, Any] = {}
    exit_file = agent_dir / EXIT
    if exit_file.is_file() and exit_file.read_text().strip().isdigit():
        out["exit"] = int(exit_file.read_text().strip())
    wall = agent_dir / WALL
    if wall.is_file():
        out["wall_sec"] = float(wall.read_text().strip())

    stream = agent_dir / STREAM
    if stream.is_file():
        rounds = 0
        for line in stream.read_text().splitlines():
            try:
                event = json.loads(line)
            except json.JSONDecodeError:
                continue
            if not isinstance(event, dict):
                continue
            rounds = max(rounds, int(event.get("round") or 0))
            if event.get("kind") == "usage" and isinstance(event.get("usage"), dict):
                u = event["usage"]
                out["stream_tokens_in"] = u.get("prompt_tokens")
                out["stream_tokens_out"] = u.get("completion_tokens")
                out["stream_tokens_cached"] = u.get("cached_tokens")
            if event.get("kind") == "close":
                for key in ("error", "error_class", "session"):
                    if event.get(key):
                        out[key] = event[key]
                # The close line states the run's cost as the session billed
                # it, request by request, so it is the first answer; the
                # record export below is read only where the stream has none.
                usage = event.get("usage")
                if isinstance(usage, dict) and usage.get("cost") is not None:
                    out["cost_usd"] = round(float(usage["cost"]), 4)
                spend = event.get("spend")
                if isinstance(spend, dict) and spend.get("unpriced"):
                    out["unpriced"] = spend["unpriced"]
        out["rounds"] = rounds

    observe = agent_dir / OBSERVE
    if observe.is_file():
        try:
            sessions = json.loads(observe.read_text()).get("sessions") or []
        except (json.JSONDecodeError, AttributeError):
            sessions = []
        # A child's spend is billed through its parent's ledger, so only the
        # sessions with no parent are summed.
        roots = [s for s in sessions if isinstance(s, dict) and not s.get("parent_id")]
        if roots:
            out["tokens_in"] = sum(int(s.get("tokens_in") or 0) for s in roots)
            out["tokens_out"] = sum(int(s.get("tokens_out") or 0) for s in roots)
            if "cost_usd" not in out:
                out["cost_usd"] = round(sum(float(s.get("est_cost") or 0) for s in roots), 4)
            out["outcome"] = roots[-1].get("outcome")
            out["children"] = len(sessions) - len(roots)
    if "tokens_in" not in out and "stream_tokens_in" in out:
        out["tokens_in"] = out["stream_tokens_in"]
        out["tokens_out"] = out["stream_tokens_out"]
    if "stream_tokens_cached" in out:
        out["tokens_cached"] = out["stream_tokens_cached"]
    return out


def _seconds(span: Any) -> float | None:
    if not isinstance(span, dict) or not span.get("started_at") or not span.get("finished_at"):
        return None
    start = datetime.fromisoformat(span["started_at"].replace("Z", "+00:00"))
    end = datetime.fromisoformat(span["finished_at"].replace("Z", "+00:00"))
    return round((end - start).total_seconds(), 1)


def row(trial_dir: Path) -> dict[str, Any]:
    result = json.loads((trial_dir / "result.json").read_text())
    rewards = (result.get("verifier_result") or {}).get("rewards") or {}
    reward = rewards.get("reward")
    exc = result.get("exception_info") or {}
    shhh = summarise(trial_dir / "agent")
    return {
        "task": result.get("task_name"),
        "trial": result.get("trial_name"),
        "reward": reward,
        "passed": None if reward is None else reward >= 1.0,
        "harbor_exception": exc.get("exception_type"),
        "agent_sec": _seconds(result.get("agent_execution")),
        "verifier_sec": _seconds(result.get("verifier")),
        "shhh_version": (result.get("agent_info") or {}).get("version"),
        "model": ((result.get("agent_info") or {}).get("model_info") or {}).get("name"),
        "exit": shhh.get("exit"),
        "rounds": shhh.get("rounds"),
        "tokens_in": shhh.get("tokens_in"),
        "tokens_out": shhh.get("tokens_out"),
        "tokens_cached": shhh.get("tokens_cached"),
        "cost_usd": shhh.get("cost_usd"),
        "error_class": shhh.get("error_class"),
        "transcript": str(trial_dir / "agent" / STREAM),
    }


COLUMNS = ["task", "passed", "agent_sec", "exit", "rounds", "tokens_in", "tokens_out", "cost_usd", "error_class", "harbor_exception"]


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("job_dir", type=Path)
    parser.add_argument("--json", action="store_true", help="one JSON object per trial")
    args = parser.parse_args(argv)
    trials = sorted(p.parent for p in args.job_dir.glob("*/result.json"))
    rows = [row(t) for t in trials]
    if args.json:
        for r in rows:
            print(json.dumps(r))
        return 0
    print("| " + " | ".join(COLUMNS) + " |")
    print("|" + "---|" * len(COLUMNS))
    for r in rows:
        print("| " + " | ".join("" if r[c] is None else str(r[c]) for c in COLUMNS) + " |")
    costs = [r["cost_usd"] for r in rows if r["cost_usd"] is not None]
    passed = sum(1 for r in rows if r["passed"])
    print(f"\n{passed}/{len(rows)} passed; priced spend ${sum(costs):.2f} over {len(costs)} trial(s) with a price")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
