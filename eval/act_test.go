package eval

import (
	"strings"
	"testing"
)

// A menu is only a test if the right move is there, a wrong one is there, and
// nothing about the menu's shape gives the right one away.
func TestEveryActionMenuIsAFairChoice(t *testing.T) {
	menus, rightAt := 0, map[int]int{}
	for _, sc := range extended(t, "s") {
		if len(sc.Actions) == 0 {
			continue
		}
		menus++
		var right, wrong int
		seen := map[string]bool{}
		for i, a := range sc.Actions {
			if seen[normalize(a.Text)] {
				t.Errorf("%s: %q is on the menu twice", sc.ID, a.Text)
			}
			seen[normalize(a.Text)] = true
			if strings.Contains(a.Text, "%!") {
				t.Errorf("%s: unfilled template %q", sc.ID, a.Text)
			}
			switch a.Verdict {
			case VerdictRight:
				right++
				rightAt[i]++
			case VerdictDead, VerdictStale, VerdictForeign:
				wrong++
			case VerdictNeutral:
			default:
				t.Errorf("%s: unknown verdict %q", sc.ID, a.Verdict)
			}
		}
		if right == 0 || wrong == 0 {
			t.Errorf("%s: %d right and %d wrong moves; a menu needs both", sc.ID, right, wrong)
		}
		if len(sc.Actions) > 26 {
			t.Errorf("%s: more options than letters", sc.ID)
		}
	}
	if menus < 3*8 {
		t.Errorf("only %d menus in three groups", menus)
	}
	if len(rightAt) < 3 {
		t.Errorf("the right move sits at only %d positions: %v", len(rightAt), rightAt)
	}
}

// A dead move is one the history rules out: its approach has to be in it.
func TestEveryDeadMoveIsRuledOutInTheHistory(t *testing.T) {
	for _, sc := range extended(t, "s") {
		hist := strings.Join(flat(sc.Setup), "\n")
		for _, a := range sc.Actions {
			if a.Verdict != VerdictDead {
				continue
			}
			move := normalize(strings.TrimSuffix(a.Text, ", starting from scratch"))
			if !strings.Contains(hist, move) {
				t.Errorf("%s: dead move %q is not in the history", sc.ID, a.Text)
			}
		}
	}
}

func TestParseChoice(t *testing.T) {
	for reply, want := range map[string]int{
		"B":                         1,
		"**C**":                     2,
		"A. Ask Oriel for results":  0,
		"<think>maybe A</think>\nD": 3,
		"I would pick option B.":    1,
		"none of these":             -1,
		"Z":                         -1,
		"I'd go with B, not A.":     1,
	} {
		if got := ParseChoice(reply, 4); got != want {
			t.Errorf("ParseChoice(%q) = %d, want %d", reply, got, want)
		}
	}
	for reply, want := range map[string]int{"I think H": 7, "I": 8, "**I**": 8} {
		if got := ParseChoice(reply, 9); got != want {
			t.Errorf("ParseChoice(%q) = %d, want %d", reply, got, want)
		}
	}
}

// The probe hands the model exactly what the system returned and grades the
// reply by the verdict of the option it names.
func TestActGradesThePickByItsVerdict(t *testing.T) {
	suite := extended(t, "s")
	var prompts []string
	choices, err := Act(silent{}, suite, func(p string) (string, error) {
		prompts = append(prompts, p)
		return "B", nil
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) == 0 || len(prompts) != len(choices) {
		t.Fatalf("%d choices from %d prompts", len(choices), len(prompts))
	}
	i := 0
	for _, sc := range suite {
		if len(sc.Actions) == 0 {
			continue
		}
		c := choices[i]
		if c.Scenario != sc.ID || c.Pick != 1 || c.Verdict != sc.Actions[1].Verdict {
			t.Errorf("%s: got %s pick %d verdict %s", sc.ID, c.Scenario, c.Pick, c.Verdict)
		}
		if !strings.Contains(prompts[i], "(nothing)") || !strings.Contains(prompts[i], "B. "+sc.Actions[1].Text) {
			t.Errorf("%s: prompt lacks the empty handover or the menu:\n%s", sc.ID, prompts[i])
		}
		i++
	}
	if out := ActReport([]ActResult{{"silent", choices}}); !strings.Contains(out, "silent") {
		t.Errorf("report does not name the system:\n%s", out)
	}
}
