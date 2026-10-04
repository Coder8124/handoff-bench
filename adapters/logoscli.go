package adapters

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Coder8124/logos-bench/eval"
)

// pinnedLogosVersion is the only version this adapter is tested against. A
// benchmark that silently ran against whatever `logos` happens to be on
// $PATH would drift out from under its own numbers; this repo would rather
// fail loudly at Reset than publish a score nobody can reproduce.
const pinnedLogosVersion = "0.5.0"

// LogosCLI drives the product the way a real agent does: the `logos` binary
// on $PATH, never an imported package. That boundary is the whole reason this
// repo exists apart from github.com/Coder8124/logos — Go's internal/ rule
// makes importing logos's own packages from here impossible, and even if it
// didn't, calling the CLI is the only way to be sure this benchmark measures
// what a user actually gets.
//
// KindFact and KindMessage have no CLI primitive of their own (`remember` is
// MCP-only); both are filed as `logos note`, which is the nearest thing the
// CLI exposes. That is an approximation, not a bug — see the README's
// fairness notes — and it means this adapter's numbers are a lower bound on
// what the MCP-driven product can do, not an exact measurement of it.
type LogosCLI struct {
	root string // LOGOS_VAULT for this run — a scratch vault, never the user's
	repo string // the scenario's code, outside the vault, as a project's repo is

	dirty bool
	paths map[string]int
}

// NewLogosCLI checks the pinned version before anything else runs, so a
// mismatch is a loud error at startup rather than a quietly wrong table.
func NewLogosCLI() (*LogosCLI, error) {
	out, err := exec.Command("logos", "version").Output()
	if err != nil {
		return nil, fmt.Errorf("logos version: %w (is the logos binary on $PATH?)", err)
	}
	if v := strings.TrimSpace(string(out)); !strings.Contains(v, pinnedLogosVersion) {
		return nil, fmt.Errorf("this benchmark is pinned to logos %s, found %q — install that version before trusting these numbers", pinnedLogosVersion, v)
	}
	b := &LogosCLI{}
	return b, b.Reset()
}

func (b *LogosCLI) Name() string { return "logos" }

func (b *LogosCLI) Reset() error {
	if b.root != "" {
		os.RemoveAll(b.root)
	}
	if b.repo != "" {
		os.RemoveAll(b.repo)
		b.repo = ""
	}
	root, err := os.MkdirTemp("", "logos-bench-")
	if err != nil {
		return err
	}
	b.root = root
	b.paths = map[string]int{}
	b.dirty = false
	return nil
}

func (b *LogosCLI) Close() error {
	if b.repo != "" {
		os.RemoveAll(b.repo)
	}
	if b.root != "" {
		return os.RemoveAll(b.root)
	}
	return nil
}

func (b *LogosCLI) cmd(args ...string) *exec.Cmd {
	cmd := exec.Command("logos", args...)
	cmd.Env = append(os.Environ(), "LOGOS_VAULT="+b.root)
	return cmd
}

func (b *LogosCLI) Write(ev eval.Event) error {
	switch ev.Kind {
	case eval.KindDoc:
		return b.writeDoc(ev)
	case eval.KindNote, eval.KindFact, eval.KindMessage:
		out, err := b.cmd("note", ev.Project, ev.Text).CombinedOutput()
		if err != nil {
			return fmt.Errorf("logos note: %w: %s", err, out)
		}
		b.dirty = true
		return nil
	case eval.KindCheckpoint:
		return b.checkpoint(ev)
	case eval.KindCommit:
		return b.commit(ev)
	}
	return fmt.Errorf("unknown event kind %q", ev.Kind)
}

func (b *LogosCLI) checkpoint(ev eval.Event) error {
	args := []string{"checkpoint", ev.Project, "--state", ev.Text}
	if ev.Task != "" {
		args = append(args, "--task", ev.Task)
	}
	for _, d := range ev.Decisions {
		args = append(args, "--decided", d)
	}
	for _, f := range ev.Failed {
		args = append(args, "--failed", f)
	}
	for _, q := range ev.Questions {
		args = append(args, "--question", q)
	}
	if ev.Next != "" {
		args = append(args, "--next", ev.Next)
	}
	cmd := b.cmd(args...)
	if b.repo != "" {
		cmd.Dir = b.repo
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("logos checkpoint: %w: %s", err, out)
	}
	b.dirty = true
	return nil
}

// writeDoc lays a document into the vault the way a person would: the
// project's own page under projects/, everything else under topics/. Plain
// filesystem — there is no CLI verb for "add a reference document", and this
// needs none of logos's own packages to do correctly.
func (b *LogosCLI) writeDoc(ev eval.Event) error {
	slug := slugify(ev.Title)
	dir := "topics"
	if ev.Project != "" && slug == slugify(ev.Project) {
		dir = "projects"
	}
	rel := filepath.Join(dir, slug)
	if n := b.paths[rel]; n > 0 {
		rel = fmt.Sprintf("%s-%d", rel, n+1)
	}
	b.paths[filepath.Join(dir, slug)]++

	kind := "topic"
	if dir == "projects" {
		kind = "project"
	}
	body := fmt.Sprintf("---\ntype: %s\ntitle: %s\nfirst_seen: %s\n---\n%s\n",
		kind, ev.Title, time.Unix(ev.TS, 0).UTC().Format("2006-01-02"), ev.Text)

	path := filepath.Join(b.root, rel+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b.dirty = true
	return writeAtomic(path, []byte(body))
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// commit changes one file in the scenario's scratch repository, dated when
// the event happened so the history reads in the scenario's order. Plain
// git, no logos involved.
func (b *LogosCLI) commit(ev eval.Event) error {
	if b.repo == "" {
		repo, err := os.MkdirTemp("", "logos-bench-repo-")
		if err != nil {
			return err
		}
		b.repo = repo
		if err := b.git(ev.TS, "init", "-q"); err != nil {
			return err
		}
	}
	path := filepath.Join(b.repo, filepath.FromSlash(ev.Title))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(ev.Text+"\n"), 0o644); err != nil {
		return err
	}
	if err := b.git(ev.TS, "add", "--", ev.Title); err != nil {
		return err
	}
	return b.git(ev.TS, "commit", "-q", "-m", ev.Text)
}

func (b *LogosCLI) git(ts int64, args ...string) error {
	args = append([]string{"-c", "user.name=eval", "-c", "user.email=eval@localhost", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Dir = b.repo
	date := fmt.Sprintf("@%d +0000", ts)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

func (b *LogosCLI) Read(q eval.Query) (eval.Response, error) {
	if b.dirty {
		if out, err := b.cmd("index").CombinedOutput(); err != nil {
			return eval.Response{}, fmt.Errorf("logos index: %w: %s", err, out)
		}
		b.dirty = false
	}
	args := []string{"context", q.Task, "--project", q.Project}
	if q.Budget > 0 {
		args = append(args, "--budget", strconv.Itoa(q.Budget))
	}
	cmd := b.cmd(args...)
	if b.repo != "" {
		cmd.Dir = b.repo
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return eval.Response{Err: err}, nil
	}
	return eval.Response{Text: string(out)}, nil
}

// DropDerived is `rm -rf .logos` followed by `logos index` — the vault-is-truth
// claim, executed from outside the product exactly as a user would run it.
func (b *LogosCLI) DropDerived() error {
	if err := os.RemoveAll(filepath.Join(b.root, ".logos")); err != nil {
		return err
	}
	out, err := b.cmd("index").CombinedOutput()
	if err != nil {
		return fmt.Errorf("logos index: %w: %s", err, out)
	}
	return nil
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var out []rune
	dash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = append(out, r)
			dash = false
		default:
			if !dash && len(out) > 0 {
				out = append(out, '-')
				dash = true
			}
		}
	}
	return strings.Trim(string(out), "-")
}
