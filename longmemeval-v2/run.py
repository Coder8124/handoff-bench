#!/usr/bin/env python3
"""Run LongMemEval-V2 against logos, using the official evaluation harness.

This is a thin driver: it materialises the runtime questions and haystack from
the downloaded dataset, writes a logos memory config, then calls
`evaluation.harness.main()` from the upstream repository.  The harness itself
is untouched, so the reader prompt, the token accounting, the context
truncation and the scoring are the benchmark's own.

Usage (from the logos-bench repository root):

  python longmemeval-v2/run.py --domain enterprise --tier small \
      --reader-model qwen3.5-9b-64k:latest --reader-base-url http://localhost:11434/v1 \
      --judge-model qwen3.5:9b --judge-base-url http://localhost:11434/v1

The upstream checkout is expected at .lme-v2/repo (override with LME2_REPO);
the data root is expected at .lme-v2/data (override with LME2_DATA).
"""

from __future__ import annotations

import argparse
import json
import os
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
REPO = Path(os.environ.get("LME2_REPO", ROOT / ".lme-v2" / "repo")).resolve()
DATA = Path(os.environ.get("LME2_DATA", ROOT / ".lme-v2" / "data")).resolve()

sys.path.insert(0, str(HERE))
sys.path.insert(0, str(REPO))

# Register the backend before the harness imports MEMORY_TYPES.
import logos_memory  # noqa: E402,F401


def load_jsonl(path: Path) -> list[dict]:
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="LongMemEval-V2 through the logos CLI")
    p.add_argument("--domain", choices=["web", "enterprise"], required=True)
    p.add_argument("--tier", choices=["small", "medium"], default="small")
    p.add_argument("--limit", type=int, default=None)
    p.add_argument("--question-ids", nargs="*", default=None)
    p.add_argument("--out", default=str(ROOT / "runs" / "longmemeval-v2"))
    p.add_argument("--batch", type=int, default=0,
                   help="run this many questions per harness process, resuming finished batches")

    p.add_argument("--budget", type=int, default=24000, help="logos context budget in tokens")
    p.add_argument("--vault", default=None, help="vault to reuse (default: under --out)")
    p.add_argument("--logos", default="logos", help="logos binary")
    p.add_argument("--tree-lines", type=int, default=0,
                   help="max novel accessibility-tree lines kept per state (0 keeps all; see README)")
    p.add_argument("--chunk-chars", type=int, default=12000,
                   help="target page size when splitting a trajectory (see README)")
    p.add_argument("--no-dedupe", action="store_true",
                   help="keep lines even when they already appeared earlier in the trajectory")

    p.add_argument("--reader-model", default="qwen3.5-9b-64k:latest")
    p.add_argument("--reader-base-url", default="http://localhost:11434/v1")
    p.add_argument("--reader-api-key-env", default="OLLAMA_API_KEY")
    p.add_argument("--reader-temperature", type=float, default=0.6)
    p.add_argument("--reader-top-p", type=float, default=0.95)
    p.add_argument("--reader-top-k", type=int, default=20)
    p.add_argument("--reader-max-completion-tokens", type=int, default=4096)
    p.add_argument("--memory-context-max-tokens", type=int, default=40000)
    p.add_argument("--reader-concurrency", type=int, default=2)
    p.add_argument("--prompt-build-workers", type=int, default=2)
    p.add_argument("--reader-thinking", action=argparse.BooleanOptionalAction, default=False)

    p.add_argument("--judge-model", default="qwen3.5:9b")
    p.add_argument("--judge-base-url", default="http://localhost:11434/v1")
    p.add_argument("--judge-api-key-env", default="OLLAMA_API_KEY")
    p.add_argument("--judge-max-completion-tokens", type=int, default=2048)
    p.add_argument("--judge-reasoning-effort", choices=["low", "medium", "high"], default="low")
    return p.parse_args()


def run_one(args: argparse.Namespace, questions: list[dict], vault: Path, out: Path) -> None:
    """Run the harness for one set of questions into one output directory."""
    runtime = out / "runtime_inputs"
    runtime.mkdir(parents=True, exist_ok=True)

    qpath = runtime / "questions.json"
    qpath.write_text(json.dumps(questions, indent=1) + "\n", encoding="utf-8")

    haystacks = json.loads((DATA / "haystacks" / f"lme_v2_{args.tier}.json").read_text(encoding="utf-8"))
    mapping = {q["id"]: list(haystacks[q["id"]]) for q in questions}
    hpath = runtime / "haystack.json"
    hpath.write_text(json.dumps(mapping, indent=1) + "\n", encoding="utf-8")

    memcfg = {
        "memory_type": "logos",
        "memory_params": {
            "binary": args.logos,
            "budget": args.budget,
            "project": "longmemeval-v2",
            "vault_dir": str(vault),
            "tree_lines_per_state": args.tree_lines,
            "dedupe_across_states": not args.no_dedupe,
            "chunk_chars": args.chunk_chars,
        },
    }
    mpath = runtime / "memory_config.json"
    mpath.write_text(json.dumps(memcfg, indent=2) + "\n", encoding="utf-8")

    argv = [
        "evaluation.harness",
        "--domain", args.domain,
        "--questions-path", str(qpath),
        "--haystack-path", str(hpath),
        "--trajectories-path", str(DATA / "trajectories.jsonl"),
        "--memory-config-path", str(mpath),
        "--output-dir", str(out),
        "--model", args.reader_model,
        "--base-url", args.reader_base_url,
        "--api-key-env", args.reader_api_key_env,
        "--temperature", str(args.reader_temperature),
        "--top-p", str(args.reader_top_p),
        "--top-k", str(args.reader_top_k),
        "--max-completion-tokens", str(args.reader_max_completion_tokens),
        "--memory-context-max-tokens", str(args.memory_context_max_tokens),
        "--reader-max-concurrent-requests", str(args.reader_concurrency),
        "--prompt-build-max-workers", str(args.prompt_build_workers),
        "--evaluator-model", args.judge_model,
        "--evaluator-base-url", args.judge_base_url,
        "--evaluator-api-key-env", args.judge_api_key_env,
        "--evaluator-reasoning-effort", args.judge_reasoning_effort,
        "--evaluator-max-completion-tokens", str(args.judge_max_completion_tokens),
    ]
    if args.reader_thinking:
        argv.append("--reader-enable-thinking")
    else:
        argv.append("--reader-disable-thinking")

    print(json.dumps({"domain": args.domain, "tier": args.tier, "questions": [q["id"] for q in questions],
                      "vault": str(vault), "out": str(out)}, indent=2), flush=True)
    old = sys.argv
    try:
        sys.argv = argv
        from evaluation.harness import main as harness_main
        harness_main()
    finally:
        sys.argv = old


def main() -> None:
    args = parse_args()
    out = Path(args.out).expanduser().resolve()
    all_questions = load_jsonl(DATA / "questions.jsonl")
    questions = [q for q in all_questions if q.get("domain") == args.domain]
    if args.question_ids:
        wanted = {q for raw in args.question_ids for q in raw.split(",") if q}
        questions = [q for q in questions if q["id"] in wanted]
        missing = wanted - {q["id"] for q in questions}
        if missing:
            raise SystemExit(f"unknown question ids for {args.domain}: {sorted(missing)}")
    if args.limit:
        questions = questions[: args.limit]
    if not questions:
        raise SystemExit("no questions selected")

    vault = Path(args.vault).expanduser().resolve() if args.vault else out / args.domain / args.tier / "vault"
    vault.mkdir(parents=True, exist_ok=True)

    if args.batch <= 0:
        run_one(args, questions, vault, out / args.domain / args.tier)
        return

    # Batches make a day-long run resumable: each finished batch leaves an
    # aggregated_metrics.json, and a rerun skips it. The vault is shared, so
    # every batch after the first reuses the same index.
    batches = [questions[i:i + args.batch] for i in range(0, len(questions), args.batch)]
    for index, batch in enumerate(batches):
        directory = out / args.domain / args.tier / f"batch-{index:03d}"
        if (directory / "aggregated_metrics.json").exists():
            print(f"· batch {index:03d} already finished, skipping", flush=True)
            continue
        directory.mkdir(parents=True, exist_ok=True)
        print(f"· batch {index:03d}: {len(batch)} questions", flush=True)
        run_one(args, batch, vault, directory)


if __name__ == "__main__":
    main()
