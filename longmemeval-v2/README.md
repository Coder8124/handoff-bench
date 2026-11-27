# LongMemEval-V2 through the logos CLI

LongMemEval-V2 (Wu et al., 2026) asks whether a memory system can accumulate
environment-specific experience: static state, dynamic state, workflows,
gotchas and false premises, over histories of web-agent trajectories. This
directory drives logos through the official harness, the same way
`longmemeval/` drives it through LongMemEval-S.

The harness is untouched. `run.py` materialises the runtime questions and
haystack, writes a `logos` memory config, and calls `evaluation.harness.main()`.
`logos_memory.py` implements the harness's two-verb `Memory` interface:

- **insert** writes one trajectory into the vault as a page: goal, outcome,
  every state's URL, action, thought and accessibility tree.
- **query** runs `logos index` once, then `logos context <question>` and hands
  the returned text to the reader.

Nothing imports logos: the product is driven through the `logos` binary on
`$PATH`, pinned by `adapters/logoscli.go`.

## Why the trees are sampled

A raw small-tier haystack is 66–80 MB of accessibility trees on each domain,
about 20M tokens. Handing that to `logos context` as 100 pages makes one query
take minutes: 0.5.8's contradiction pass compares every value-bearing line in
every retrieved note, pairwise, and a page dump has thousands of them. With
`--tree-lines 0` (the literal history) a single query here did not finish in
ten minutes.

So the adapter keeps the agent's own record verbatim — goal, outcome, URL,
action, thought for every state — and samples each accessibility tree down to
the lines that carry visible text: 20 per state by default, evenly across the
tree, with bracketed object ids removed. The cap is in the adapter, not in
logos, and it is reported with the number. It is the main fidelity cost of
this run; raise `--tree-lines` if time allows.

Measured on the enterprise small haystack: 5.5 MB sampled, index ~27 s,
`logos context` ~6 s per question once warm (~42 s for the first, while the
embedding model loads). At 40 lines a query took 146 s, so the default is 20.

## Setup

```sh
# 1. the upstream harness (Python 3.11+)
git clone --depth 1 https://github.com/xiaowu0162/LongMemEval-V2 .lme-v2/repo
python3 -m venv .lme-v2/.venv
. .lme-v2/.venv/bin/activate
pip install -e .lme-v2/repo
pip install torch transformers pillow        # token counting, optional torch

# 2. the data (7 GB, mostly screenshots; text-only runs need ~1.3 GB)
mkdir -p .lme-v2/data/haystacks
curl -L -o .lme-v2/data/questions.jsonl https://huggingface.co/datasets/xiaowu0162/longmemeval-v2/resolve/main/questions.jsonl
curl -L -o .lme-v2/data/trajectories.jsonl https://huggingface.co/datasets/xiaowu0162/longmemeval-v2/resolve/main/trajectories.jsonl
curl -L -o .lme-v2/data/haystacks/lme_v2_small.json https://huggingface.co/datasets/xiaowu0162/longmemeval-v2/resolve/main/haystacks/lme_v2_small.json
```

Question screenshots are not downloaded and not used: this backend reads text
only. The accessibility tree is the page as a terminal agent sees it, but a
question that says "in the screenshot…" loses its image.

## Run

```sh
# a smoke test: two questions, small tier, one domain
. .lme-v2/.venv/bin/activate
python longmemeval-v2/run.py --domain enterprise --tier small --limit 2

# the full small tier
python longmemeval-v2/run.py --domain enterprise --tier small
python longmemeval-v2/run.py --domain web --tier small
```

Defaults: reader `qwen3.5-9b-64k:latest` on Ollama, judge `qwen3.5:9b`,
context budget 40k tokens, 48k maximum after the harness truncates. The
official reader is Qwen3.5-9B; the official judge is GPT-5.2. A local judge is
**not** the published protocol — treat the score as a local, comparable
number, not an official leaderboard entry.

Output lands in `runs/longmemeval-v2/<domain>/<tier>/`: the harness's
`results.jsonl`, the per-question prompts and memory context, and a summary.
The vault is kept at `runs/longmemeval-v2/<domain>/<tier>/vault` so a rerun
reuses the index; pass `--vault` to point somewhere else.

## What is and is not measured

- **Measured:** the context logos hands a reader, and whether that reader can
  answer with it. The reader, judge, question text, truncation and scoring
  are the benchmark's.
- **Not measured:** images. Neither trajectory screenshots nor question
  screenshots are read.
- **Comparability:** Small tier is 100 trajectories and ~290k tokens per
  domain, so one vault is cheap (about 30s to index here). Medium is five
  times larger and should be expected to take proportionally longer.
