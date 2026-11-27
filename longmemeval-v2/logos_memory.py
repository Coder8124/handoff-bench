"""A logos memory backend for LongMemEval-V2.

LongMemEval-V2 (Wu et al., 2026) hands a memory system a haystack of web/enterprise
agent trajectories and asks whether it can return the evidence needed to answer a
later question.  The official harness only requires two verbs, `insert` and
`query`, so a system that speaks a CLI can take part without changes to the
harness.

This backend writes each trajectory into a logos vault as one page, runs
`logos index` once, and answers a question with `logos context`.  It is the
same boundary the rest of logos-bench uses: the product is driven only through
its CLI, so the number describes what a user would install.

Text only.  The trajectory screenshots and the 29 question screenshots are not
read; the accessibility tree carries the page structure in text, which is what
a terminal agent sees.  That is a limitation, not a hidden advantage.
"""

from __future__ import annotations

import hashlib
import os
import re
import shutil
import subprocess
import tempfile
import threading
from pathlib import Path
from typing import Any

from memory_modules.memory import Memory, MemoryContextItem, register_memory, require

_SAFE = re.compile(r"[^A-Za-z0-9_.-]+")
_OBJECT_ID = re.compile(r"\[[A-Za-z0-9_-]+\]\s*")
_QUOTED = re.compile(r"'([^']*)'")


def _slug_trajectory(trajectory: dict[str, Any]) -> str:
    raw = str(trajectory.get("id") or "unknown")
    return _SAFE.sub("-", raw).strip("-") or "unknown"


def compress_tree(
    tree: str,
    max_lines: int,
    seen: set[str] | None = None,
) -> str:
    """Reduce an accessibility tree to the lines that carry visible text.

    Tree lines are mostly structure: a role with an empty name.  What a later
    question can use is the text a person would have seen, so lines with no
    quoted label and no form value are dropped, and bracketed object ids are
    removed — they are opaque handles, not content.

    `seen` is shared across the states of one trajectory.  Successive states
    on the same page repeat the same navigation, column headers and table rows
    almost verbatim; a later state is interesting for what *changed*.  Keeping
    only the lines that have not appeared earlier in the trajectory removes
    that boilerplate without touching novel content — the dropdown a state
    opened, the row it added — which is exactly the evidence a question asks
    for.  Sampling, by contrast, can drop a contiguous run of new menu items,
    and did: the answer to one smoke question lived in the last 18 lines of a
    435-line tree and no uniform sample of 20 or 40 reached it.

    `max_lines` is still an optional hard cap on the novel lines of a single
    state (0 keeps all of them).  Raising it trades index/context time for
    fidelity because `logos context` runs a contradiction scan pairwise over
    value-bearing lines in every retrieved note.  Both the cap and the dedup
    are properties of this adapter, reported with their numbers, not of logos.
    """
    eligible: list[str] = []
    local_seen: set[str] = set()
    for line in tree.splitlines():
        line = _OBJECT_ID.sub("", line).strip()
        if not line:
            continue
        labels = [name for name in _QUOTED.findall(line) if name.strip()]
        if not labels and "value=" not in line:
            continue
        if line in local_seen:
            continue
        local_seen.add(line)
        if seen is not None:
            if line in seen:
                continue
            seen.add(line)
        eligible.append(line)
    if max_lines <= 0 or len(eligible) <= max_lines:
        return "\n".join(eligible)
    # Even sample including both endpoints: a page's last rows are as likely
    # to matter as its first, and the old int(i*step) form never reached the
    # tail at all.
    if max_lines == 1:
        return eligible[-1]
    step = (len(eligible) - 1) / (max_lines - 1)
    return "\n".join(eligible[round(i * step)] for i in range(max_lines))


def render_trajectory(
    trajectory: dict[str, Any],
    tree_lines: int = 0,
    dedupe: bool = True,
    max_chars: int = 12000,
) -> list[tuple[str, str]]:
    """One trajectory as the pages logos indexes.

    The goal, the outcome, every action and thought are kept verbatim — that
    is the agent's own record.  The accessibility tree is reduced by
    `compress_tree`; see its docstring for why and for what that costs.

    A trajectory is split into several pages of roughly `max_chars`, because
    `logos context` budgets whole notes: one 120 KB note filled an entire
    context pack and the note that held the answer was dropped as "left out
    for space".  Smaller pages let retrieval select the states a question
    actually asks about instead of the trajectory as a whole.

    Returns `(title_suffix, body)` pairs; a single-page trajectory has an
    empty suffix.
    """
    tid = _slug_trajectory(trajectory)
    seen: set[str] | None = set() if dedupe else None
    header = [
        "---",
        "type: topic",
        f"title: Trajectory {tid}",
        f"environment: {trajectory.get('environment', '')}",
        "---",
        "",
        f"# Trajectory {tid}",
        "",
        f"Domain: {trajectory.get('domain', '')}",
        f"Environment: {trajectory.get('environment', '')}",
        f"Goal: {trajectory.get('goal', '')}",
        f"Outcome: {trajectory.get('outcome', '')}",
        f"Start URL: {trajectory.get('start_url', '')}",
        "",
    ]

    blocks: list[list[str]] = []
    current: list[str] = []
    size = 0
    last_url = None
    for state in trajectory.get("states", []) or []:
        block: list[str] = [f"## State {state.get('state_index')}"]
        url = state.get("url", "")
        if url and url != last_url:
            block.append(f"URL: {url}")
        last_url = url or last_url
        action = state.get("action")
        if action:
            block.append(f"Action: {action}")
        thought = state.get("thought")
        if thought:
            block.append(f"Thought: {thought}")
        tree = state.get("accessibility_tree")
        if tree:
            compressed = compress_tree(str(tree), tree_lines, seen)
            if compressed:
                block.append("Accessibility tree:")
                block.append(compressed)
        screenshot = state.get("screenshot")
        if screenshot:
            block.append(f"Screenshot: {screenshot}")
        block.append("")
        block_size = sum(len(line) + 1 for line in block)
        if current and size + block_size > max_chars:
            blocks.append(current)
            current, size = [], 0
        current.extend(block)
        size += block_size
    if current:
        blocks.append(current)

    if len(blocks) <= 1:
        return [("", "\n".join(header + (blocks[0] if blocks else [])))]
    pages: list[tuple[str, str]] = []
    for index, block in enumerate(blocks):
        part_header = header + [f"Part: {index + 1} of {len(blocks)}", ""]
        pages.append((f"-p{index:02d}", "\n".join(part_header + block)))
    return pages


@register_memory
class LogosMemory(Memory):
    """A vault per haystack, filled through plain files and read via `logos context`."""

    memory_type = "logos"

    def __init__(self, memory_params: dict[str, object]) -> None:
        super().__init__(memory_params)
        params = self.memory_params
        self.binary = str(params.get("binary") or "logos")
        self.budget = int(params.get("budget") or 40000)
        self.project = str(params.get("project") or "longmemeval-v2")
        self.tree_lines = int(params.get("tree_lines_per_state", 0))
        self.dedupe = bool(params.get("dedupe_across_states", True))
        self.chunk_chars = int(params.get("chunk_chars", 12000))
        self.extra_args = [str(a) for a in (params.get("extra_args") or [])]
        self._lock = threading.Lock()
        self._indexed = False
        self._docs: dict[str, str] = {}  # title -> body hash, to index incrementally

        vault = params.get("vault_dir")
        self._owns_vault = not vault
        self.vault = Path(str(vault)) if vault else Path(tempfile.mkdtemp(prefix="logos-lme2-"))
        (self.vault / "topics").mkdir(parents=True, exist_ok=True)
        self._load_existing_docs()

    # -- vault -----------------------------------------------------------

    def _doc_path(self, title: str) -> Path:
        return self.vault / "topics" / f"{_SAFE.sub('-', title).strip('-')}.md"

    def _load_existing_docs(self) -> None:
        for path in (self.vault / "topics").glob("trajectory-*.md"):
            try:
                self._docs[path.stem] = hashlib.sha256(path.read_bytes()).hexdigest()
            except OSError:
                pass

    def insert(self, trajectory: dict[str, object]) -> None:
        slug = _slug_trajectory(trajectory)
        pages = render_trajectory(trajectory, self.tree_lines, self.dedupe, self.chunk_chars)
        written = set()
        for suffix, body in pages:
            title = f"trajectory-{slug}{suffix}"
            written.add(title)
            digest = hashlib.sha256(body.encode("utf-8")).hexdigest()
            if self._docs.get(title) == digest:
                continue
            path = self._doc_path(title)
            path.write_text(body, encoding="utf-8")
            self._docs[title] = digest
            self._indexed = False
        # A shorter page count on a rebuild must not leave older parts behind.
        for path in (self.vault / "topics").glob(f"trajectory-{slug}-p*.md"):
            if path.stem not in written:
                path.unlink(missing_ok=True)
                self._docs.pop(path.stem, None)
                self._indexed = False

    def _env(self) -> dict[str, str]:
        env = dict(os.environ)
        env["LOGOS_VAULT"] = str(self.vault)
        return env

    def _run(self, args: list[str], timeout: float = 3600.0) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [self.binary, *args],
            env=self._env(),
            capture_output=True,
            text=True,
            timeout=timeout,
        )

    def _ensure_index(self) -> None:
        if self._indexed:
            return
        with self._lock:
            if self._indexed:
                return
            proc = self._run(["index"], timeout=6 * 3600)
            if proc.returncode != 0:
                raise RuntimeError(
                    f"logos index failed ({proc.returncode}): {proc.stderr.strip() or proc.stdout.strip()}"
                )
            self._indexed = True

    # -- read ------------------------------------------------------------

    def query(self, query: str, query_image: str | None = None) -> list[MemoryContextItem]:
        self._ensure_index()
        if query_image:
            # The backend cannot read images. Say so once, rather than silently
            # pretending the screenshot was considered.
            query = f"{query}\n\n[A screenshot accompanies this question; this memory backend is text-only.]"
        args = ["context", query, "--project", self.project, "--budget", str(self.budget), *self.extra_args]
        proc = self._run(args)
        if proc.returncode != 0:
            raise RuntimeError(
                f"logos context failed ({proc.returncode}): {proc.stderr.strip() or proc.stdout.strip()}"
            )
        return _split_context(proc.stdout.strip())

    # -- persistence -----------------------------------------------------

    def _save_backend(self, output_dir: Path) -> None:
        # The vault is the state. Record where it is; copying a multi-hundred-
        # megabyte vault into every output directory buys nothing.
        (output_dir / "vault_path.txt").write_text(str(self.vault) + "\n", encoding="utf-8")

    def _load_backend(self, input_dir: Path) -> None:
        pointer = input_dir / "vault_path.txt"
        require(pointer.exists(), f"Missing vault pointer: {pointer}")
        vault = Path(pointer.read_text(encoding="utf-8").strip())
        require((vault / "topics").is_dir(), f"Vault has no topics/: {vault}")
        if self._owns_vault and self.vault != vault and self.vault.exists():
            shutil.rmtree(self.vault, ignore_errors=True)
        self.vault = vault
        self._owns_vault = False
        self._docs.clear()
        self._load_existing_docs()
        self._indexed = False

    def close(self) -> None:
        if self._owns_vault and self.vault.exists():
            shutil.rmtree(self.vault, ignore_errors=True)


def _split_context(text: str, target_chars: int = 8000) -> list[MemoryContextItem]:
    """Cut one context pack into several text items.

    The harness truncates a memory context by dropping whole items from the
    end.  One giant item therefore means all-or-nothing: a pack a few hundred
    tokens over the limit became zero tokens of context, which is how the
    first smoke run answered from nothing.  Paragraph-sized items let the
    harness keep the head of the pack, which is where the highest-ranked notes
    are.

    The boundaries follow blank lines, so no note is cut mid-line.
    """
    if not text:
        return []
    items: list[MemoryContextItem] = []
    chunk: list[str] = []
    size = 0
    for para in text.split("\n\n"):
        if chunk and size + len(para) + 2 > target_chars:
            items.append({"type": "text", "value": "\n\n".join(chunk)})
            chunk, size = [], 0
        chunk.append(para)
        size += len(para) + 2
    if chunk:
        items.append({"type": "text", "value": "\n\n".join(chunk)})
    return items
