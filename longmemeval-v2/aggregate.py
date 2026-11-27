#!/usr/bin/env python3
"""Aggregate LongMemEval-V2 batch outputs into one table.

`run.py --batch N` writes each batch into its own directory, which keeps a
day-long run resumable.  This script stitches those directories back into a
single score, overall and per question type, and reports the things that make
a local run interpretable: how often the reader abstained, how often the
context was truncated, and how much context it actually saw.

Usage:

  python longmemeval-v2/aggregate.py runs/lme2-v2-small --domain enterprise
"""

from __future__ import annotations

import argparse
import json
from collections import defaultdict
from pathlib import Path


def find_files(root: Path, name: str) -> list[Path]:
    direct = root / name
    files = [direct] if direct.exists() else []
    files.extend(sorted(root.glob(f"batch-*/{name}")))
    return files


def load_rows(root: Path) -> list[dict]:
    rows: list[dict] = []
    for path in find_files(root, "per_question.jsonl"):
        for line in path.read_text(encoding="utf-8").splitlines():
            if line.strip():
                rows.append(json.loads(line))
    # A resumed run can leave the same question in two batches; keep the last.
    dedup: dict[str, dict] = {}
    for row in rows:
        dedup[row["question_id"]] = row
    return list(dedup.values())


def metric(rows: list[dict]) -> dict:
    n = len(rows)
    correct = sum(1 for r in rows if r.get("score_bool"))
    unknown = sum(1 for r in rows if r.get("is_unknown"))
    truncated = sum(1 for r in rows if r.get("memory_context_was_truncated"))
    ctx_tokens = sum(int(r.get("memory_context_token_count") or 0) for r in rows)
    return {
        "n": n,
        "correct": correct,
        "accuracy": round(correct / n, 4) if n else 0.0,
        "unknown": unknown,
        "unknown_rate": round(unknown / n, 4) if n else 0.0,
        "truncated": truncated,
        "avg_context_tokens": round(ctx_tokens / n) if n else 0,
    }


def main() -> None:
    p = argparse.ArgumentParser()
    p.add_argument("root", help="run directory, e.g. runs/lme2-v2-small/enterprise/small")
    p.add_argument("--json", action="store_true", help="emit JSON instead of a table")
    args = p.parse_args()

    root = Path(args.root)
    rows = load_rows(root)
    if not rows:
        raise SystemExit(f"no per_question.jsonl rows under {root}")

    by_type: dict[str, list[dict]] = defaultdict(list)
    for row in rows:
        by_type[row.get("question_type") or "unknown"].append(row)

    report = {
        "root": str(root),
        "overall": metric(rows),
        "by_type": {k: metric(v) for k, v in sorted(by_type.items())},
    }

    if args.json:
        print(json.dumps(report, indent=2))
        return

    o = report["overall"]
    print(f"{root}")
    print(f"  overall   n={o['n']:<4} acc={o['accuracy']:.1%}  "
          f"unknown={o['unknown_rate']:.1%}  truncated={o['truncated']}  "
          f"avg_ctx={o['avg_context_tokens']} tokens")
    print()
    print(f"  {'type':<28} {'n':>4} {'acc':>7} {'unk':>7} {'trunc':>6} {'ctx':>7}")
    for name, m in report["by_type"].items():
        print(f"  {name:<28} {m['n']:>4} {m['accuracy']:>6.1%} "
              f"{m['unknown_rate']:>6.1%} {m['truncated']:>6} {m['avg_context_tokens']:>7}")


if __name__ == "__main__":
    main()
