package mine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAnArrivalIsHandedEveryEarlierDeadEndAndItsRepeatIsFound(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "20260102-090000-codex.md", `---
project: p
agent: codex
checkpointed: 2026-01-02T09:00:00Z
---
## Task
Ship the parser.

## Didn't work
- route: run the full gate from a linked git worktree | observation: worktree scoping inserts a path segment so checkpointFiles misses sessions | layer: environment
`)
	write(t, dir, "20260101-090000-claude.md", `---
project: p
agent: claude
checkpointed: 2026-01-01T09:00:00Z
---
## Task
Start the parser.

## State
Half done.

## Didn't work
- Regex tokenizing: it cannot nest
  brackets, so it was dropped.
`)
	write(t, dir, "20260103-090000-auto.md", `---
project: p
agent: claude
auto: true
checkpointed: 2026-01-03T09:00:00Z
---
## Task
Whatever ran.
`)
	ss, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 3 || ss[0].Agent != "claude" || ss[1].Agent != "codex" || !ss[2].Auto {
		t.Fatalf("sessions out of order or misparsed: %+v", ss)
	}
	if got := ss[0].Failed; len(got) != 1 || got[0] != "Regex tokenizing: it cannot nest brackets, so it was dropped." {
		t.Errorf("wrapped bullet not joined: %q", got)
	}

	cands := Candidates(ss)
	if len(cands) != 1 || cands[0].At != 1 {
		t.Fatalf("want one candidate, the codex arrival; got %+v", cands)
	}
	if len(cands[0].Repeats) != 0 {
		t.Errorf("unrelated dead ends matched as a repeat: %+v", cands[0].Repeats)
	}

	// A later arrival that records the worktree dead end again is a repeat;
	// one that shares only the structured-field vocabulary is not.
	ss = append(ss, Session{ID: "later", Agent: "claude", Task: "Gate it.", Failed: []string{
		"route: run the full gate inside a linked git worktree | observation: worktree scoping adds a path segment, checkpointFiles misses the sessions | layer: environment",
		"route: render markdown | observation: headings vanished | layer: environment | scope: local | action: change-method",
	}})
	cands = Candidates(ss)
	last := cands[len(cands)-1]
	if len(last.Prior) != 2 || len(last.Repeats) != 1 || !strings.Contains(last.Repeats[0].LaterText, "gate inside") {
		t.Errorf("want two prior dead ends and the worktree repeat; got %+v", last)
	}

	var buf bytes.Buffer
	if err := Write(&buf, ss, cands); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2*len(cands) {
		t.Fatalf("want a history and a case per candidate, got %d lines", len(lines))
	}
	var c minedCase
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &c); err != nil {
		t.Fatal(err)
	}
	if c.Review != "unreviewed" || c.Question != "Gate it." || len(c.Carry) != 2 || len(c.Carry[0].Any) != 0 {
		t.Errorf("case not written as an unreviewed candidate: %+v", c)
	}
}
