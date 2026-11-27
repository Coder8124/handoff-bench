package eval

import (
	"encoding/json"
	"fmt"
	"io"
)

// Export.
//
// A benchmark nobody else can run is a claim, not a benchmark. Export writes
// the suite as JSON lines in a schema that needs none of this code to read:
// every history once, then every question with its gold labels and the
// events that prove them. Anyone can feed the histories to their own system,
// ask the questions, and grade the answers with the rule in the README —
// and anyone can audit a label by reading the events it cites.
//
// The labels are exported with the questions, so an exported suite is a
// development set. Held-out numbers need a seed that was never exported.
//
// The suite is built relative to the moment it runs. An export is rebased so
// that "now" is ExportEpoch, which makes the same seed export the same bytes
// on every machine and every day — a published file can carry a checksum.

// ExportEpoch is the "now" of every exported question: 2026-01-01 00:00 UTC.
const ExportEpoch int64 = 1767225600

// ExportEvent is one event of a history.
type ExportEvent struct {
	TS        int64    `json:"ts"`
	Actor     string   `json:"actor"`
	Kind      Kind     `json:"kind"`
	Project   string   `json:"project,omitempty"`
	Title     string   `json:"title,omitempty"`
	Text      string   `json:"text,omitempty"`
	Task      string   `json:"task,omitempty"`
	Decisions []string `json:"decisions,omitempty"`
	Failed    []string `json:"failed,omitempty"`
	Questions []string `json:"questions,omitempty"`
	Next      string   `json:"next,omitempty"`
	// Flat is the event as plain prose, for a system with no structured
	// primitives — what every adapter here falls back on.
	Flat string `json:"flat"`
}

// ExportFact is one gold label: any one of Any, and every one of All.
type ExportFact struct {
	Label string   `json:"label"`
	Any   []string `json:"any,omitempty"`
	All   []string `json:"all,omitempty"`
}

type exportHistory struct {
	Type    string        `json:"type"` // "history"
	History string        `json:"history"`
	Events  []ExportEvent `json:"events"`
}

type exportCase struct {
	Type     string       `json:"type"` // "case"
	ID       string       `json:"id"`
	Tier     string       `json:"tier"`
	Family   string       `json:"family"`
	Skill    string       `json:"skill"`
	History  string       `json:"history"`
	Question string       `json:"question"`
	Wordings []string     `json:"wordings,omitempty"`
	Project  string       `json:"project,omitempty"`
	Agent    string       `json:"agent,omitempty"`
	Budget   int          `json:"budget"`
	Now      int64        `json:"now"`
	Carry    []ExportFact `json:"carry,omitempty"`
	Avoid    []ExportFact `json:"avoid,omitempty"`
	Signal   []ExportFact `json:"signal,omitempty"`
	Evidence []int        `json:"evidence,omitempty"`
	// DropDerived asks the system to discard every index it could rebuild
	// between the history and the question.
	DropDerived bool `json:"drop_derived,omitempty"`
	// Actions is the action probe's menu, where the case has one.
	Actions []Action `json:"actions,omitempty"`
}

// Export writes the suite as JSON lines: each history before the first case
// that uses it. A grouped case shares its group's history; any other case has
// a history of its own, named after it.
func Export(w io.Writer, suite []Scenario) error {
	enc := json.NewEncoder(w)
	shift := ExportEpoch - benchNow
	written := map[string]bool{}
	for _, sc := range suite {
		hist := sc.Group
		if hist == "" {
			hist = sc.ID
		}
		if !written[hist] {
			written[hist] = true
			evs := make([]ExportEvent, len(sc.Setup))
			for i, e := range sc.Setup {
				evs[i] = ExportEvent{e.TS + shift, e.Actor, e.Kind, e.Project, e.Title, e.Text,
					e.Task, e.Decisions, e.Failed, e.Questions, e.Next, e.Flatten()}
			}
			if err := enc.Encode(exportHistory{"history", hist, evs}); err != nil {
				return err
			}
		}
		tier := sc.Tier
		if tier == "" {
			tier = TierCore
		}
		c := exportCase{
			Type: "case", ID: sc.ID, Tier: tier, Family: sc.Family, Skill: sc.Skill,
			History: hist, Question: sc.Query.Task, Wordings: sc.Wordings,
			Project: sc.Query.Project, Agent: sc.Query.Agent, Budget: sc.Query.Budget,
			Now: sc.Query.Now, Carry: facts(sc.Gold.Carry), Avoid: facts(sc.Gold.Avoid),
			Signal: facts(sc.Gold.Signal), Evidence: sc.Evidence, DropDerived: sc.DropDerived, Actions: sc.Actions,
		}
		if c.Now == 0 {
			c.Now = benchNow
		}
		c.Now += shift
		if err := enc.Encode(c); err != nil {
			return fmt.Errorf("%s: %w", sc.ID, err)
		}
	}
	return nil
}

func facts(fs []Fact) []ExportFact {
	out := make([]ExportFact, len(fs))
	for i, f := range fs {
		out[i] = ExportFact{f.Label, f.Any, f.All}
	}
	return out
}
