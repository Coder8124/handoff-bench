package adapters

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Coder8124/logos-bench/eval"
	"github.com/Coder8124/logos-bench/provider"
)

// SelfNotes is the agent keeping its own handoff file: a model rewrites one
// HANDOFF.md as work happens, and the next agent is handed that file.
//
// It is the baseline a memory system has to beat in practice, more than
// StaticFile. Nobody needs a tool to tell an agent "keep notes"; the question
// is whether notes the agent keeps — summarised, rewritten, and therefore
// lossy in whatever way the model is lossy — carry what a handoff needs. A
// rewrite is where a dead end from three handoffs back quietly falls out, and
// where a disproved claim survives because nobody struck it.
//
// The file is rewritten at every checkpoint and every flushEvery events, and
// once more before a read if anything is pending — the agent updates its notes
// before it hands over. It sees every event, not just documents.
type SelfNotes struct {
	p       *provider.Provider
	model   string
	opts    provider.Opts
	notes   string
	pending []eval.Event
}

// thinkBlock is a reasoning model's scratch work, which is not the file.
var thinkBlock = regexp.MustCompile(`(?s)<think>.*?</think>`)

// flushEvery bounds how much happens between rewrites when nobody checkpoints.
const flushEvery = 40

// NewSelfNotes keeps notes with model on p.
func NewSelfNotes(p *provider.Provider, model string, o provider.Opts) *SelfNotes {
	return &SelfNotes{p: p, model: model, opts: o}
}

func (s *SelfNotes) Name() string { return "self-notes" }
func (s *SelfNotes) Close() error { return nil }
func (s *SelfNotes) Reset() error { s.notes, s.pending = "", nil; return nil }

func (s *SelfNotes) Write(ev eval.Event) error {
	s.pending = append(s.pending, ev)
	if ev.Kind == eval.KindCheckpoint || len(s.pending) >= flushEvery {
		return s.flush()
	}
	return nil
}

func (s *SelfNotes) Read(q eval.Query) (eval.Response, error) {
	if err := s.flush(); err != nil {
		return eval.Response{}, err
	}
	if q.Budget == 0 || eval.Tokens(s.notes) <= q.Budget {
		return eval.Response{Text: s.notes}, nil
	}
	// Over budget: keep the top of the file, where the model put what it
	// thought mattered most.
	var b strings.Builder
	for _, line := range strings.Split(s.notes, "\n") {
		if eval.Tokens(b.String())+eval.Tokens(line) > q.Budget {
			break
		}
		b.WriteString(line + "\n")
	}
	return eval.Response{Text: b.String()}, nil
}

func (s *SelfNotes) flush() error {
	if len(s.pending) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(notesPrompt)
	b.WriteString("\n\n## Your HANDOFF.md as it stands\n\n")
	if s.notes == "" {
		b.WriteString("(empty — this is the first entry)\n")
	} else {
		b.WriteString(s.notes + "\n")
	}
	b.WriteString("\n## What happened since\n\n")
	for _, ev := range s.pending {
		b.WriteString(ev.Flatten() + "\n\n")
	}
	b.WriteString("Write the new HANDOFF.md in full, and nothing else.\n")
	out, _, err := s.p.Complete(s.model, b.String(), s.opts)
	if err != nil {
		return fmt.Errorf("self-notes: rewriting HANDOFF.md: %w", err)
	}
	s.notes = strings.TrimSpace(thinkBlock.ReplaceAllString(out, ""))
	s.pending = nil
	return nil
}

const notesPrompt = `You are a coding agent keeping HANDOFF.md, the one file the next agent will
read before continuing your work. Nothing else you know will reach them.

Rewrite the file to take in what happened since you last wrote it. Keep, per
project and per part or component: what was ruled out and why, decisions, plans
that were cancelled or claims that were disproved (marked as such), work still
in flight and who has it, and the next step. Drop chatter that changes nothing.
Keep it under 1500 words; when space is short, keep what would stop the next
agent from repeating a mistake.`
