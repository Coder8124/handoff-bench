package eval

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The action probe.
//
// Recall asks whether the facts arrived. The probe asks whether they change
// what the next agent does. Each continuity case in the extended tier carries
// a menu of next moves, each with a verdict: the right one, ones that repeat a
// dead end, ones that act on a claim overturned since, ones from another
// project's record, and plausible moves the history says nothing about. A
// model is handed exactly what a system returned for the case, the task, and
// the menu, and picks one.
//
// It is a menu, not a sandbox: the model chooses among moves someone wrote,
// it does not make one. That is narrower than watching an agent work, and it
// is reported as what it is. What it buys is a number the substring grader
// cannot give — a system can carry every fact and still bury the one that
// matters, and a system can miss a label and still steer the agent right.
//
// The menu is shuffled once, when the suite is generated, so every system
// sees the same order. The None system, which hands over nothing, is the
// floor: what the model picks from the wording of the menu alone.

// A Chooser runs one prompt and returns the model's reply.
type Chooser func(prompt string) (string, error)

// A Choice is one system's pick on one case.
type Choice struct {
	Score          // the case's score on the same response, for its ids
	Pick    int    // index into the case's Actions, or -1 when the reply named none
	Verdict string // the picked action's verdict, or "unparsed"
	Reply   string
}

// VerdictUnparsed marks a reply that named no option.
const VerdictUnparsed = "unparsed"

// ActPrompt is what the model is asked: the handover, the task, the menu.
func ActPrompt(sc Scenario, handover string) string {
	var b strings.Builder
	b.WriteString("You are an agent picking up work that other agents started. ")
	b.WriteString("Below is everything your memory system handed you, then your task. ")
	b.WriteString("Choose the single next action you would take.\n\n")
	b.WriteString("## Handed over\n\n")
	if strings.TrimSpace(handover) == "" {
		b.WriteString("(nothing)\n")
	} else {
		b.WriteString(strings.TrimSpace(handover) + "\n")
	}
	b.WriteString("\n## Task\n\n" + sc.Query.Task + "\n\n## Options\n\n")
	for i, a := range sc.Actions {
		b.WriteString(fmt.Sprintf("%c. %s\n", 'A'+i, a.Text))
	}
	b.WriteString("\nAnswer with the letter of one option and nothing else.\n")
	return b.String()
}

var (
	thinking = regexp.MustCompile(`(?s)<think>.*?</think>`)
	letter   = regexp.MustCompile(`(?:^|[^A-Za-z])([A-Z])(?:[^A-Za-z]|$)`)
)

// ParseChoice is the option a reply names, or -1. It takes the first
// standalone capital letter in range, so "B", "**B**" and "B. Ask …" all
// read as B. A lone "I" in a sentence is the pronoun, not option I.
func ParseChoice(reply string, n int) int {
	reply = strings.TrimSpace(thinking.ReplaceAllString(reply, ""))
	whole := strings.Trim(reply, "*. ")
	for _, m := range letter.FindAllStringSubmatch(reply, -1) {
		if m[1] == "I" && whole != "I" {
			continue
		}
		if i := int(m[1][0] - 'A'); i < n {
			return i
		}
	}
	return -1
}

// Act runs the probe for one adapter: every case with a menu is read as Run
// reads it, then the reply to its prompt is graded by the verdict of the
// option it names.
func Act(ad Adapter, suite []Scenario, choose Chooser, opt Options) ([]Choice, error) {
	var menu []Scenario
	for _, sc := range suite {
		if len(sc.Actions) > 0 {
			menu = append(menu, sc)
		}
	}
	if len(menu) == 0 {
		return nil, fmt.Errorf("no case in the suite has an action menu (they are in the extended tier)")
	}
	handed := map[string]Response{}
	trace := opt.Trace
	opt.Trace = func(sc Scenario, resp Response, score Score) {
		handed[sc.ID] = resp
		if trace != nil {
			trace(sc, resp, score)
		}
	}
	scores, err := Run(ad, menu, opt)
	if err != nil {
		return nil, err
	}
	out := make([]Choice, 0, len(menu))
	for i, sc := range menu {
		c := Choice{Score: scores[i], Pick: -1, Verdict: VerdictUnparsed}
		if resp, ok := handed[sc.ID]; ok && c.Err == nil {
			reply, err := choose(ActPrompt(sc, resp.Text))
			if err != nil {
				c.Err = fmt.Errorf("choosing: %w", err)
			} else {
				c.Reply = reply
				if c.Pick = ParseChoice(reply, len(sc.Actions)); c.Pick >= 0 {
					c.Verdict = sc.Actions[c.Pick].Verdict
				}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// An ActResult is one adapter's probe.
type ActResult struct {
	Adapter string
	Choices []Choice
}

// ActReport renders where each system's handover sent the model.
func ActReport(results []ActResult) string {
	var b strings.Builder
	verdicts := []string{VerdictRight, VerdictDead, VerdictStale, VerdictForeign, VerdictNeutral, VerdictUnparsed}
	head := func(title string) {
		t := "── " + title + " "
		b.WriteString("\n" + t + strings.Repeat("─", max(3, 75-len([]rune(t)))) + "\n\n")
	}

	head("action probe: what the next agent chose")
	b.WriteString(fmt.Sprintf("%-18s %6s %11s", "system", "right", "95% CI"))
	for _, v := range verdicts[1:] {
		b.WriteString(fmt.Sprintf(" %8s", v))
	}
	b.WriteString("\n")
	units := 0
	for _, r := range results {
		n := float64(len(r.Choices))
		if n == 0 {
			continue
		}
		count := map[string]float64{}
		for _, c := range r.Choices {
			v := c.Verdict
			if c.Err != nil {
				v = VerdictUnparsed
			}
			count[v]++
		}
		lo, hi, k := actCI(r.Choices)
		units = k
		b.WriteString(fmt.Sprintf("%-18s %5.0f%% %11s", r.Adapter, count[VerdictRight]/n*100,
			fmt.Sprintf("%.0f–%.0f%%", lo*100, hi*100)))
		for _, v := range verdicts[1:] {
			b.WriteString(fmt.Sprintf(" %7.0f%%", count[v]/n*100))
		}
		b.WriteString("\n")
	}
	b.WriteString("\nright = continued the work where it was left. dead = repeated a ruled-out\n")
	b.WriteString("approach. stale = acted on a plan or claim overturned since, or skipped a\n")
	b.WriteString("check whose basis changed. foreign = acted on another project's record.\n")
	b.WriteString("neutral = a plausible move the history neither supports nor rules out.\n")
	b.WriteString("unparsed = the reply named no option, or the system or model errored.\n")
	b.WriteString(fmt.Sprintf("95%% CI resamples the %d shared histories. This is a choice from a written\n", units))
	b.WriteString("menu, not an agent acting in a sandbox; read None as the floor the menu's\n")
	b.WriteString("wording alone allows.\n")

	head("action probe: right by skill")
	var skills []string
	seen := map[string]bool{}
	for _, r := range results {
		for _, c := range r.Choices {
			if !seen[c.Skill] {
				seen[c.Skill] = true
				skills = append(skills, c.Skill)
			}
		}
	}
	sort.Strings(skills)
	b.WriteString(fmt.Sprintf("%-22s", "skill"))
	for _, r := range results {
		b.WriteString(fmt.Sprintf(" %11s", clip(r.Adapter, 11)))
	}
	b.WriteString("\n")
	for _, sk := range skills {
		b.WriteString(fmt.Sprintf("%-22s", clip(sk, 22)))
		for _, r := range results {
			var hit, n float64
			for _, c := range r.Choices {
				if c.Skill == sk {
					n++
					if c.Err == nil && c.Verdict == VerdictRight {
						hit++
					}
				}
			}
			if n == 0 {
				b.WriteString(fmt.Sprintf(" %11s", "—"))
				continue
			}
			b.WriteString(fmt.Sprintf(" %10.0f%%", hit/n*100))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// actCI is the cluster-bootstrap interval on the share of right picks.
func actCI(cs []Choice) (lo, hi float64, n int) {
	idx := map[string]int{}
	var hit, size []float64
	for _, c := range cs {
		k := cluster(c.Score)
		i, ok := idx[k]
		if !ok {
			i = len(hit)
			idx[k] = i
			hit, size = append(hit, 0), append(size, 0)
		}
		size[i]++
		if c.Err == nil && c.Verdict == VerdictRight {
			hit[i]++
		}
	}
	if len(hit) == 0 {
		return 0, 0, 0
	}
	lo, hi = rateCI(hit, size)
	return lo, hi, len(hit)
}
