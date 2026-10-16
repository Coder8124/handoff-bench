# The continuity benchmark

A benchmark for what survives when one agent stops and another starts.

Recall benchmarks — LongMemEval and its relatives — measure whether a store can
surface the session holding an answer. That is the easy half. It says nothing
about the case this project exists for: an agent stops mid-task, a *different*
agent arrives, and nobody re-explains anything. Nothing scores that, so nothing
optimises for it.

The suite lives in [`eval`](eval); the systems it drives are in
[`adapters`](adapters), with the bridges to memory systems not written in Go in
[`adapters/py`](adapters/py). logos itself is driven only through its CLI,
pinned to 0.5.0, so the bench measures what a user would install and nothing
internal.

## Running it

```sh
go run ./cmd/logos-bench list                 # what is measured, and what we expect to fail
go run ./cmd/logos-bench                      # core + extended, every system installed here
go run ./cmd/logos-bench --suite core         # the 33 hand-written cases only
go run ./cmd/logos-bench --haystack l         # LongMemEval-S-sized histories (~115k tokens each)
go run ./cmd/logos-bench --variants           # also ask every case in its other wordings
go run ./cmd/logos-bench --no-logos           # baselines and comparison systems only
go run ./cmd/logos-bench --verbose            # per case, with what was missed
go run ./cmd/logos-bench --dump               # every raw response, for auditing labels
go run ./cmd/logos-bench export --out suite.jsonl   # the dataset, for any harness
```

`go run ./cmd/logos-bench help` lists every flag. `--only <id|family|skill>`
narrows any of them; `--vector-rag <model>` adds the embedding baseline using a
model on the local runtime (Ollama, LM Studio, or `LOGOS_RUNTIME`).

## Two tiers

**core** is 33 hand-written cases, each about one failure mode seen in real
use, each with its own small history. They are the regression suite: every
label was written and checked by hand, and the core numbers stay comparable
with every earlier run. But one case is three points of pass rate, so core
alone cannot tell a real improvement from noise.

**extended** is built from hand-written pools — parts, vendors, people,
approaches, statement and question templates — into *groups*: one long shared
history per group, and 27 questions asked of it. That is the LongMemEval
shape: many questions, each answered from a few events buried in a long
history of unrelated traffic.

| | groups | questions | with `--variants` | history per group |
|---|---|---|---|---|
| `--haystack s` | 5 | 135 | 540 | ~5k tokens |
| `--haystack m` (default) | 5 | 135 | 540 | ~24k tokens |
| `--haystack l` | 5 | 135 | 540 | ~115k tokens |

`--groups N` scales it linearly; `--seed N` draws a different world. Each group
asks, of its own history:

| skill | per group | what it takes |
|---|---|---|
| recall | 8 | a price, lead time, owner or part number stated once |
| supersession | 6 | the current value of something revised one to three times — the old values must not appear |
| temporal | 2 | the value as it stood N weeks ago |
| multi-hop | 2 | the contact at the supplier of a part (part → vendor → person) |
| aggregation | 2 | every open order with one vendor |
| abstention | 2 | a part number never recorded — the answer must say so |
| preference | 3 | a standing instruction from the user |
| negative-knowledge, supersession, scope | 1 each | continuity handoffs: approaches ruled out, a plan overridden, another project's checkpoint |

A generated label is only worth something if it is right, and nobody reads
five hundred of them. So the tests read them
([`eval/generate_test.go`](eval/generate_test.go)): every required value must
appear in the events the case cites as evidence *and in no other event*; a
reader handed only the cited evidence must pass every case; no question may
contain its own answer; a stale value must be present in the history (or it
tests nothing) and absent from the evidence. A template that breaks a label
fails the build rather than quietly marking a system down.

## Uncertainty

Questions about one history are not independent: a system that misreads a
history misses several of its questions together. So every pass rate carries a
95% **cluster bootstrap** interval that resamples histories (or a core case
with its variants), not questions, and the report says how many clusters it
rests on. With five groups the extended interval is rough; `--groups 20` is
the setting for a number you intend to publish.

Every system after the first is compared with it on the same questions: the
paired difference with its own cluster-bootstrap interval, the count of
questions only one of them passed, and McNemar's exact p on those. An interval
that spans zero is not a difference.

## The dataset

`export` writes the suite as JSON lines that need none of this code: each
history once (`{"type":"history", "events":[…]}` with every event both
structured and flattened to prose), then each case (`{"type":"case", …}`) with
its question, other wordings, gold labels and the indices of its evidence
events. Timestamps are rebased so "now" is 2026-01-01 UTC, so the same seed
exports the same bytes on any machine on any day. Grading is the rule below:
normalise, strip the question from the answer, substring-match.

The labels ship with the questions, so an exported seed is a development set.
Numbers meant to be compared across systems should come from a seed that was
never exported.

## What it measures

| Metric | Meaning |
|---|---|
| **pass** | met every bar the scenario set, signal labels included |
| **fidelity** | recall × (1 − leakage) — carrying what is needed while keeping out what is wrong |
| **recall** | share of required facts that arrived |
| **leak** | share of facts that should have been suppressed but were not |
| **signal** | share of meta-properties exhibited: that context is stale, that the store does not know, who found a thing |
| **dens/1k** | required facts per 1000 tokens — the price of that recall |

Fidelity is multiplicative on purpose. A response carrying every required fact
alongside a superseded price is not half right: the agent acts on the stale
number, and the correct facts beside it do not undo that.

Scoring is mechanical — substring matching over normalised text against
gold labels — hand-written in core, generated from hand-written pools and
machine-checked in extended. Every headline number is reproducible with no model
running. The one place the harness asserts rather than measures is the
durability family, and it says so in the report.

Two things the matcher does that are worth knowing:

- **The question is stripped from the answer before matching.** Systems that
  head their output with the task they were given would otherwise satisfy any
  label whose wording overlaps the question. One case scored a clean 100% this
  way before the fix, matching `"after signing"` in an echoed header while
  returning two undated facts in arbitrary order.
- **Surface variants are the scenario author's job.** Write
  `Any: {"71 percent", "71%"}` rather than hoping a cleverer matcher guesses. A
  fuzzy matcher that silently accepts near-misses is how a benchmark starts
  flattering everyone equally.

## The honest half

Part of the core suite is marked `KnownWeakness` — cases logos fails
today. Several were found by an agent picking apart logos's own handoff output
during a live test: stale context presented without its age, circular sourcing
where prose restates a claim the data contradicts, and abstention, which logos's own
LongMemEval harness filters out before scoring.

The report ends with a **predictions that were wrong** section comparing each
label against what actually happened. A case marked a weakness that starts
passing is progress worth noticing; one marked a strength that starts failing is
a regression the averages would otherwise absorb. Either way the label is now
wrong and somebody has to look. Core cases are listed by name; generated ones
are summarised per skill, since a template that fails fails everywhere. The
section only appears when logos is the system under test.

## The systems compared

Baselines are built in and always run:

- **none** — the floor. Whatever it scores, the suite gives away for free.
- **static-file** — a hand-maintained `CLAUDE.md`. Receives documents only,
  because nobody appends every dead end to a rules file. This is the real
  incumbent: a memory system that cannot beat it is not worth installing.
- **recency-window** — the newest events that fit. What conversation compaction
  approximates: no notion of relevance, only of lateness.
- **full-dump** — the entire history, newest first, to the budget. The ceiling,
  and the reason density is a headline column.
- **vector-rag** — top-k cosine, no lexical arm, no graph, no checkpoint. What
  most "memory layers" reduce to once the marketing is removed.

Third-party systems run as subprocesses over a JSON-lines bridge
([`adapters/bridge.go`](adapters/bridge.go)) and are skipped with a printed reason if
not installed — a comparison table with a quietly missing column flatters
whoever is left.

```sh
cd adapters/py
uv venv .venv-mem0       && VIRTUAL_ENV=.venv-mem0 uv pip install "mem0ai[extras]" ollama
uv venv .venv-mempalace  && VIRTUAL_ENV=.venv-mempalace uv pip install mempalace
uv venv .venv-letta      && VIRTUAL_ENV=.venv-letta uv pip install letta asyncpg pgvector psycopg2-binary
```

All are pointed at Ollama, so no API keys are needed and the comparison is
like-for-like: same models, same hardware, no network.

### Letta needs a little more

Letta 0.16 is a server, and since it dropped SQLite it needs PostgreSQL with
pgvector. Nothing here touches an existing database — the cluster is scratch and
can be deleted afterwards.

```sh
brew install pgvector                      # ships for postgresql@17 and @18

PGD=~/.logos-bench-pg
initdb -D "$PGD" -U letta --auth=trust     # use the @17 or @18 initdb
pg_ctl -D "$PGD" -o "-p 5433 -k $PGD" -l "$PGD/server.log" start
psql -h "$PGD" -p 5433 -U letta -d postgres -c "CREATE DATABASE letta OWNER letta;"
psql -h "$PGD" -p 5433 -U letta -d letta    -c "CREATE EXTENSION vector;"

export LETTA_PG_URI="postgresql://letta@127.0.0.1:5433/letta"
export LETTA_DIR=~/.logos-bench-letta
export OLLAMA_BASE_URL="http://localhost:11434"   # without this the model list is empty
.venv-letta/bin/letta server --port 8289
```

`OLLAMA_BASE_URL` is the one that fails quietly. Without it the server starts,
answers `/v1/health/`, and still serves a model list from rows written at a
previous start — so `/v1/models/` looks right while `agents.create` rejects
every handle with `must be one of []`. Set it on every start, not just the
first.

The published wheel carries no Alembic migrations, so the schema has to be
created once from the ORM metadata, and one column needs a default the ORM does
not declare:

```sh
.venv-letta/bin/python -c "
from sqlalchemy import create_engine
import letta.orm
from letta.orm.base import Base
Base.metadata.create_all(create_engine('postgresql+psycopg2://letta@127.0.0.1:5433/letta'))"

psql -h "$PGD" -p 5433 -U letta -d letta \
  -c "CREATE SEQUENCE IF NOT EXISTS messages_sequence_id_seq OWNED BY messages.sequence_id;" \
  -c "ALTER TABLE messages ALTER COLUMN sequence_id SET DEFAULT nextval('messages_sequence_id_seq');"
```

Tear down with `pg_ctl -D ~/.logos-bench-pg stop && rm -rf ~/.logos-bench-pg
~/.logos-bench-letta`.

### Fairness notes

Each adapter is written to make its system look as good as that system can look.
logos uses checkpoints because it has them; a store with only `add()` and
`search()` receives the same information flattened into complete prose rather
than withheld. Where a system loses, it should lose for what it is, not for how
it was driven here.

- **mem0** is run with `infer=False`. Its `add(infer=True)` path runs an LLM
  over every write to extract and reconcile facts — its real design, and its
  real advantage on contradictions — but it is one model call per event, and a
  single scenario writes over two hundred. `infer=False` stores text verbatim
  and embeds it, which for a retrieval benchmark is if anything favourable:
  nothing is lost to extraction. `MEM0_INFER=1` runs it the authentic way.
  `fastembed` is installed so its BM25 arm is available, since logos is scored
  with a lexical arm too.
- **mem0 telemetry is disabled** in the shim. It ships analytics on by default
  and opens a PostHog client at import; a benchmark claiming every system runs
  locally has to mean it.
- **Letta** is scored by default on its **archival memory**
  (`passages.create` / `passages.search`), which is the part of its three-tier
  memory that corresponds to what the other systems do. As with mem0, that
  shortcut is favourable on retrieval and unfavourable on reconciliation.
  `LETTA_AGENT_LOOP=1` runs it the authentic way: every write becomes a real
  agent turn with the base memory tools available, and the model decides what
  belongs in core memory and what gets filed in archival.

  Reads are identical in both modes — archival search, plus core memory when
  the loop has filled it. The benchmark scores *the context a system hands the
  next agent*, so asking the agent a question and grading its reply would
  measure something no other row measures; but discarding core memory would run
  the loop and then throw away its main output.

  In agent-loop mode the model actually runs, so it must be local. The default
  is `ollama/glm-4.7-flash:latest`; override with `LETTA_MODEL`, using a handle
  `client.models.list()` reports, since Letta filters Ollama models by
  tool-calling support and small ones may not appear.

### What authentic mode costs

These timings are for the core suite as it stood at 32 scenarios and **596
write events**, 201 of them in `scale-haystack` alone. The extended tier writes
its histories once per group, but a medium haystack is still ~1,300 events a
group, so authentic mode on extended is a matter of days; run it with
`--suite core` or `--haystack s`. Measured on one machine:

| Mode | Per write | Whole suite |
|---|---|---|
| mem0 `infer=False`, Letta archival | milliseconds | ~3 minutes |
| `MEM0_INFER=1` | ~10 s | ~1.7 hours |
| `LETTA_AGENT_LOOP=1` | ~33 s | ~5.4 hours |

Timed on `supersession-current-value`: Letta's loop took 12m29s for 23 events
and issued **108 chat completions for those 23 writes — about 4.7 model calls
each**, since a turn is reason → call a tool → read the result → often step
again. An earlier note here guessed "roughly a turn each", which was low.

Treat ~7 hours for the pair as a **floor, not an estimate**. Both systems grow
their context as memory accumulates — Letta's context estimate climbed 2,379 →
8,917 tokens across those 23 events — so `scale-haystack`'s 201 events cost
more than 8.7× a 23-event scenario, not the same per write.

```sh
MEM0_INFER=1 LETTA_AGENT_LOOP=1 go run ./cmd/logos-bench --suite core
```

What it buys, measured on the scenario the caveat pointed at: Letta goes from
0% to 50% fidelity, correctly dropping the first superseded price and still
leaking the second. mem0 stays at 0% and fails in a new way — it synthesises
"currently $199, but will increase to $229 … then to $249", reading a history
of revisions as a schedule of increases. The full write-up is
in the logos repository, `docs/continuity-benchmark.md` §6.1.

Note that `infer=True` also wants spaCy (`mem0ai[nlp]`), which the install line
above does not pull; without it that path logs a fallback warning.
- **Letta embeddings must be given a `/v1` endpoint.** It routes every
  embedding through its OpenAI-compatible client and appends `/embeddings` to
  whatever base it is handed, regardless of `embedding_endpoint_type`, and
  Ollama serves that path only under `/v1`. Without it every write returns a
  500 that the server logs as "an unknown error occurred".
- **Dates do not reach logos.** Its CLI notes carry no timestamp, so every
  event is stamped when the bench writes it, and the temporal questions ("as of
  six weeks ago") cannot be answered from what logos stores. The baselines do
  not print dates either. The temporal skill is reported separately so this
  is visible; read it as a test of systems that keep event time, not of logos.
- **MemPalace** is the only third-party system here with a handoff story of its
  own — it ships an `artifact` command for agent handoffs and a `wake-up`
  context command. The benchmark does not use them: `artifact` is an exact-file
  exchange rather than a retrieval surface, and wiring it would score a
  different feature than the one under test.

## Adding a system

Implement `eval.Adapter` in Go, or drop a `<name>_adapter.py` in
`adapters/py/` speaking the bridge protocol: one JSON object per line in, one
per line out, ops `reset` / `write` / `read` / `close`, plus `--probe` exiting
non-zero with a readable reason when the system cannot run. `Discover()` picks
it up automatically.

Systems that distinguish a source of truth from a rebuildable cache should also
implement `eval.Durable`. Not implementing it is itself an answer, and the suite
reports it as one.
