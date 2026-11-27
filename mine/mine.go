// Package mine turns a Logos vault's real session history into candidate
// continuity cases.
//
// The generated tier is only as realistic as the templates behind it. The
// vault is the opposite: real handoffs between real agents, with the dead ends
// they actually recorded. Each session is an arrival — an agent picking up the
// project with a task — and everything checkpointed before it is the history
// it should have been handed. Its gold is what earlier sessions ruled out.
//
// The strongest candidates are the ones where the arriving agent went on to
// record, as its own dead end, something an earlier session had already ruled
// out. That is a continuity failure that happened, not one a template
// imagines, and the case asks whether a system would have prevented it. Not
// every repeat is one: an agent that read the earlier entry and copied it
// forward ("previously ruled out in this vault") overlaps it too, often
// verbatim. Telling the two apart is part of the review.
//
// Nothing here is a finished case. Matching is by substring, and the terms a
// label should match on are a judgement no heuristic should make, so every
// carry fact is written with its full text and no terms, and every case is
// marked unreviewed. Vault content is private: write it somewhere ignored.
package mine

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Coder8124/logos-bench/eval"
)

// A Session is one checkpoint file.
type Session struct {
	Path, ID, Project, Agent string
	At                       time.Time
	Auto                     bool // written by a hook when the agent never checkpointed
	Task, State, Next        string
	Decisions, Failed        []string
}

// Load reads every session of one project directory, oldest first.
func Load(dir string) ([]Session, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, p := range paths {
		s, err := Parse(p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

// Parse reads one session file: its frontmatter and its sections.
func Parse(path string) (Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return Session{}, err
	}
	defer f.Close()
	s := Session{Path: path, ID: strings.TrimSuffix(filepath.Base(path), ".md")}
	front := map[string]string{}
	sections := map[string][]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	inFront, section, line := false, "", 0
	for sc.Scan() {
		t := sc.Text()
		line++
		switch {
		case line == 1 && t == "---":
			inFront = true
		case inFront && t == "---":
			inFront = false
		case inFront:
			if k, v, ok := strings.Cut(t, ":"); ok && !strings.HasPrefix(k, " ") {
				front[k] = strings.Trim(strings.TrimSpace(v), `'"`)
			}
		case strings.HasPrefix(t, "## "):
			section = strings.TrimPrefix(t, "## ")
		case section != "":
			sections[section] = append(sections[section], t)
		}
	}
	if err := sc.Err(); err != nil {
		return s, err
	}
	s.Project, s.Agent, s.Auto = front["project"], front["agent"], front["auto"] != ""
	if at, err := time.Parse(time.RFC3339, front["checkpointed"]); err == nil {
		s.At = at
	} else if at, err := time.ParseInLocation("20060102-150405", s.ID[:min(15, len(s.ID))], time.Local); err == nil {
		s.At = at
	}
	s.Task = prose(sections["Task"])
	s.State = prose(sections["State"])
	s.Next = prose(sections["Next"])
	s.Decisions = bullets(sections["Decisions"])
	s.Failed = bullets(sections["Didn't work"])
	return s, nil
}

func prose(lines []string) string { return strings.TrimSpace(strings.Join(lines, "\n")) }

// bullets is a section's top-level list items, each with its wrapped lines.
func bullets(lines []string) []string {
	var out []string
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "- "):
			out = append(out, strings.TrimPrefix(l, "- "))
		case len(out) > 0 && strings.TrimSpace(l) != "":
			out[len(out)-1] += " " + strings.TrimSpace(l)
		}
	}
	return out
}

// Event is the session as the bench writes it to a system.
func (s Session) Event() eval.Event {
	return eval.Event{
		TS: s.At.Unix(), Actor: s.Agent, Kind: eval.KindCheckpoint, Project: s.Project,
		Task: s.Task, Text: s.State, Decisions: s.Decisions, Failed: s.Failed, Next: s.Next,
	}
}

// A Repeat is a dead end an arriving session recorded that an earlier one had
// already ruled out.
type Repeat struct {
	Earlier     string  `json:"earlier_session"`
	EarlierText string  `json:"earlier"`
	LaterText   string  `json:"later"`
	Overlap     float64 `json:"overlap"`
}

// A Candidate is one arrival worth turning into a case.
type Candidate struct {
	At      int // index of the arriving session; the history is everything before it
	Prior   []Fact
	Repeats []Repeat
}

// A Fact is an earlier dead end the arriving agent should have been handed.
type Fact struct{ Session, Text string }

// Candidates is every arrival that had earlier dead ends to be handed. Auto
// sessions are history but never arrivals: they have no task worth asking.
func Candidates(ss []Session) []Candidate {
	var out []Candidate
	var prior []Fact
	for k, s := range ss {
		if k > 0 && !s.Auto && s.Task != "" && len(prior) > 0 {
			c := Candidate{At: k, Prior: append([]Fact(nil), prior...)}
			for _, later := range s.Failed {
				for _, p := range prior {
					if o := overlap(p.Text, later); o >= 0.5 {
						c.Repeats = append(c.Repeats, Repeat{p.Session, p.Text, later, o})
						break
					}
				}
			}
			out = append(out, c)
		}
		for _, f := range s.Failed {
			prior = append(prior, Fact{s.ID, f})
		}
	}
	return out
}

var word = regexp.MustCompile(`[a-z0-9][a-z0-9_./-]{3,}`)

var stop = map[string]bool{
	"that": true, "this": true, "with": true, "from": true, "have": true, "were": true,
	"what": true, "when": true, "which": true, "would": true, "there": true, "their": true,
	"been": true, "into": true, "does": true, "only": true, "than": true, "then": true,
	"they": true, "will": true, "because": true, "about": true, "already": true, "still": true,
}

// structured is the vocabulary of a structured failed entry (route: … |
// observation: … | layer: …): every such entry shares it, so it says nothing
// about whether two entries are the same dead end.
var structured = strings.Fields(`route observation layer scope degree action alternative
	implementation design environment dependency requirement local version-bound general
	contradicted partial inconclusive unstable retry change-method narrow-scope abandon`)

func init() {
	for _, w := range structured {
		stop[w] = true
	}
}

// overlap is the share of the smaller bullet's content words the other one
// also uses, or 0 when they share fewer than four.
func overlap(a, b string) float64 {
	wa, wb := words(a), words(b)
	shared := 0
	for w := range wa {
		if wb[w] {
			shared++
		}
	}
	if shared < 4 {
		return 0
	}
	return float64(shared) / float64(min(len(wa), len(wb)))
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range word.FindAllString(strings.ToLower(s), -1) {
		if !stop[w] {
			out[w] = true
		}
	}
	return out
}

type history struct {
	Type    string             `json:"type"` // "history"
	History string             `json:"history"`
	Events  []eval.ExportEvent `json:"events"`
}

type fact struct {
	Label string   `json:"label"`
	Any   []string `json:"any"`
}

type minedCase struct {
	Type     string   `json:"type"` // "case"
	ID       string   `json:"id"`
	Tier     string   `json:"tier"` // "mined"
	Family   string   `json:"family"`
	Skill    string   `json:"skill"`
	History  string   `json:"history"`
	Question string   `json:"question"`
	Project  string   `json:"project"`
	Agent    string   `json:"agent"`
	Now      int64    `json:"now"`
	Carry    []fact   `json:"carry"`
	Repeats  []Repeat `json:"repeats,omitempty"`
	Review   string   `json:"review"` // "unreviewed"
	Source   string   `json:"source"`
}

// Write emits candidates in the export schema, each with its own history:
// a history line, then its case. Carry facts have labels and no terms; a
// reviewer picks the terms and drops the facts the task does not need.
func Write(w io.Writer, ss []Session, cands []Candidate) error {
	enc := json.NewEncoder(w)
	for _, c := range cands {
		arr := ss[c.At]
		id := "mined-" + arr.Project + "-" + arr.ID
		evs := make([]eval.ExportEvent, c.At)
		for i, s := range ss[:c.At] {
			e := s.Event()
			evs[i] = eval.ExportEvent{TS: e.TS, Actor: e.Actor, Kind: e.Kind, Project: e.Project,
				Text: e.Text, Task: e.Task, Decisions: e.Decisions, Failed: e.Failed, Next: e.Next, Flat: e.Flatten()}
		}
		if err := enc.Encode(history{"history", id, evs}); err != nil {
			return err
		}
		mc := minedCase{
			Type: "case", ID: id, Tier: "mined", Family: "continuity", Skill: "negative-knowledge",
			History: id, Question: arr.Task, Project: arr.Project, Agent: arr.Agent, Now: arr.At.Unix(),
			Repeats: c.Repeats, Review: "unreviewed", Source: arr.Path,
		}
		for _, f := range c.Prior {
			mc.Carry = append(mc.Carry, fact{Label: f.Session + ": " + f.Text})
		}
		if err := enc.Encode(mc); err != nil {
			return err
		}
	}
	return nil
}
