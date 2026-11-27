package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	vault "github.com/Coder8124/logos-bench/mine"
)

// mine turns a Logos vault's real sessions into candidate continuity cases.
func mine(args []string) error {
	if hasFlag(args, "--help") || hasFlag(args, "-h") {
		fmt.Print(mineUsage)
		return nil
	}
	dir := flagStr(args, "--vault", filepath.Join(os.Getenv("HOME"), "logos"))
	out := flagStr(args, "--out", "data/mined.jsonl")
	projects := []string{flagStr(args, "--project", "")}
	if projects[0] == "" {
		dirs, err := filepath.Glob(filepath.Join(dir, "sessions", "*"))
		if err != nil {
			return err
		}
		projects = projects[:0]
		for _, d := range dirs {
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				projects = append(projects, filepath.Base(d))
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()

	type row struct {
		project                       string
		sessions, cands, repeats, hit int
	}
	var rows []row
	for _, p := range projects {
		ss, err := vault.Load(filepath.Join(dir, "sessions", p))
		if err != nil {
			return err
		}
		cands := vault.Candidates(ss)
		// Real repeats first: they are failures that happened.
		sort.SliceStable(cands, func(i, j int) bool { return len(cands[i].Repeats) > len(cands[j].Repeats) })
		if err := vault.Write(f, ss, cands); err != nil {
			return err
		}
		r := row{project: p, sessions: len(ss), cands: len(cands)}
		for _, c := range cands {
			r.repeats += len(c.Repeats)
			if len(c.Repeats) > 0 {
				r.hit++
			}
		}
		rows = append(rows, r)
	}
	fmt.Printf("%-24s %9s %11s %18s %8s\n", "project", "sessions", "candidates", "arrivals repeating", "repeats")
	for _, r := range rows {
		if r.sessions == 0 {
			continue
		}
		fmt.Printf("%-24s %9d %11d %18d %8d\n", r.project, r.sessions, r.cands, r.hit, r.repeats)
	}
	fmt.Printf("\nwrote %s — unreviewed, and private: it quotes the vault verbatim.\n", out)
	return nil
}

const mineUsage = `logos-bench mine — candidate continuity cases from a Logos vault's real sessions

Each session that arrives with a task, after earlier sessions recorded dead
ends, becomes a candidate: the history is every session before it, the question
is its task, and the gold is the dead ends it should have been handed. A
"repeat" is a dead end the arriving session recorded itself that an earlier
one had already ruled out — a continuity failure that actually happened.

Candidates are not cases. Carry facts have labels and no match terms, and
every case is marked unreviewed: choose the terms and cut what the task does
not need before scoring anything against them.

  --vault DIR      the Logos vault (default ~/logos)
  --project NAME   one project (default: every project in the vault)
  --out FILE       JSON lines in the export schema (default data/mined.jsonl,
                   which git ignores — the output quotes your sessions)
`
