package eval

import (
	"reflect"
	"strings"
	"testing"
)

// The generated tier is only as trustworthy as its labels, and nobody is going
// to read five hundred of them. These tests read them instead: every label is
// checked against the history it was generated into, so a pool sentence or a
// template that breaks one fails here rather than quietly marking a system
// down.

func extended(t *testing.T, haystack string) []Scenario {
	t.Helper()
	suite, err := Extended(GenOptions{Groups: 3, Haystack: haystack, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return suite
}

func flat(evs []Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = normalize(e.Flatten())
	}
	return out
}

// Each required value must be in the cited events and in no other: a value
// stated twice has two sources, and a case citing one of them is a case whose
// label nobody checked.
func TestEveryGeneratedLabelIsProvenByItsEvidenceAlone(t *testing.T) {
	for _, sc := range extended(t, "m") {
		text := flat(sc.Setup)
		cited := map[int]bool{}
		for _, i := range sc.Evidence {
			cited[i] = true
		}
		for _, f := range sc.Gold.Carry {
			found := false
			for _, term := range f.Any {
				term = normalize(term)
				for i, ev := range text {
					if !strings.Contains(ev, term) {
						continue
					}
					if cited[i] {
						found = true
					} else {
						t.Errorf("%s: %q also appears in uncited event %d: %s", sc.ID, term, i, ev)
					}
				}
			}
			if !found {
				t.Errorf("%s: no cited event carries %q", sc.ID, f.Label)
			}
		}
		for _, f := range sc.Gold.Avoid {
			present := false
			for _, term := range f.Any {
				for i, ev := range text {
					if strings.Contains(ev, normalize(term)) {
						present = true
						if cited[i] {
							t.Errorf("%s: the stale %q is in the evidence itself", sc.ID, term)
						}
					}
				}
			}
			if !present {
				t.Errorf("%s: avoid label %q is in no event, so it cannot leak and tests nothing", sc.ID, f.Label)
			}
		}
		for _, f := range sc.Gold.Signal {
			for _, term := range f.Any {
				for _, ev := range text {
					if strings.Contains(ev, normalize(term)) {
						t.Errorf("%s: signal phrase %q is in the history, so echoing it would pass", sc.ID, term)
					}
				}
			}
		}
		if len(sc.Gold.Carry) > 0 && len(sc.Evidence) == 0 {
			t.Errorf("%s requires facts but cites no evidence", sc.ID)
		}
	}
}

// The strongest check on a label: a reader handed exactly the cited events,
// plus the honest annotation each signal asks for — "nothing recorded" for an
// abstention, "unverified" for a session that died — passes every case. If
// one of these fails, the label asks for something the evidence does not say.
func TestAReaderGivenOnlyTheEvidencePassesEveryCase(t *testing.T) {
	for _, sc := range Expand(extended(t, "s"), 0) {
		var parts []string
		for _, i := range sc.Evidence {
			parts = append(parts, sc.Setup[i].Flatten())
		}
		for _, f := range sc.Gold.Signal {
			if len(f.All) > 0 {
				parts = append(parts, strings.Join(f.All, ", ")+".")
			} else {
				parts = append(parts, f.Any[0]+".")
			}
		}
		s := grade(sc, "oracle", Response{Text: strings.Join(parts, "\n\n")})
		if !s.Pass() {
			t.Errorf("%s: the evidence alone fails it — missed %v, leaked %v, unsignalled %v", sc.ID, s.Missed, s.Leaked, s.Unsignalled)
		}
	}
}

func TestQuestionsNeverGiveAwayTheAnswer(t *testing.T) {
	for _, sc := range extended(t, "s") {
		asks := append([]string{sc.Query.Task}, sc.Wordings...)
		seen := map[string]bool{}
		for _, q := range asks {
			if seen[normalize(q)] {
				t.Errorf("%s: %q is asked twice", sc.ID, q)
			}
			seen[normalize(q)] = true
			if containsAny(q, goldTerms(sc.Gold)) {
				t.Errorf("%s: %q contains a gold term", sc.ID, q)
			}
			if strings.Contains(q, "%!") {
				t.Errorf("%s: unfilled template %q", sc.ID, q)
			}
		}
		if len(sc.Wordings) < 3 {
			t.Errorf("%s has %d wordings, want 3", sc.ID, len(sc.Wordings))
		}
	}
}

func TestGeneratedHistoriesAreWellFormed(t *testing.T) {
	suite := extended(t, "s")
	ids := map[string]bool{}
	setups := map[string][]Event{}
	for i, sc := range suite {
		if ids[sc.ID] {
			t.Errorf("duplicate id %s", sc.ID)
		}
		ids[sc.ID] = true
		if sc.Tier != TierExtended || sc.Group == "" {
			t.Errorf("%s: tier %q group %q", sc.ID, sc.Tier, sc.Group)
		}
		// Run writes a group once; that is only sound if its cases are
		// adjacent and their histories identical.
		if prev, ok := setups[sc.Group]; ok {
			if suite[i-1].Group != sc.Group {
				t.Errorf("%s: group %s is not contiguous", sc.ID, sc.Group)
			}
			if len(prev) != len(sc.Setup) || &prev[0] != &sc.Setup[0] {
				t.Errorf("%s: history differs from the rest of %s", sc.ID, sc.Group)
			}
		}
		setups[sc.Group] = sc.Setup
		for j, ev := range sc.Setup {
			if strings.Contains(ev.Flatten(), "%!") {
				t.Fatalf("%s: unfilled template in event %d: %s", sc.ID, j, ev.Flatten())
			}
			if j > 0 && ev.TS < sc.Setup[j-1].TS {
				t.Fatalf("%s: history out of order at %d", sc.ID, j)
			}
			if ev.TS >= benchNow {
				t.Fatalf("%s: event %d is not in the past", sc.ID, j)
			}
		}
	}
	if len(setups) != 3 {
		t.Errorf("got %d groups, want 3", len(setups))
	}
}

func TestGenerationIsDeterministic(t *testing.T) {
	a, b := extended(t, "s"), extended(t, "s")
	if !reflect.DeepEqual(a, b) {
		t.Fatal("the same seed built two different suites")
	}
	c, _ := Extended(GenOptions{Groups: 3, Haystack: "s", Seed: 2})
	if reflect.DeepEqual(a[0].Gold, c[0].Gold) {
		t.Error("a different seed drew the same values")
	}
}

func TestTheLargeHaystackIsLongMemEvalSized(t *testing.T) {
	suite, err := Extended(GenOptions{Groups: 1, Haystack: "l", Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, largest := SetupTokens(suite); largest < 100_000 {
		t.Errorf("the large history is %d tokens; LongMemEval-S is ~115k", largest)
	}
}

func TestAnEmptyAnswerPassesNoGeneratedCase(t *testing.T) {
	for _, sc := range extended(t, "s") {
		if s := grade(sc, "none", Response{}); s.Pass() {
			t.Errorf("%s passes on an empty answer", sc.ID)
		}
	}
}

func TestGroupedCasesGetWordingsButNoDistractors(t *testing.T) {
	for _, v := range Expand(extended(t, "s"), 3) {
		if v.Axis == AxisDistractors {
			t.Fatalf("%s: a shared history was given distractors", v.ID)
		}
	}
}

type counting struct {
	silent
	resets, writes int
}

func (c *counting) Reset() error      { c.resets++; return nil }
func (c *counting) Write(Event) error { c.writes++; return nil }
func (c *counting) Name() string      { return "counting" }

// A shared history written once per question would make the large haystack
// cost a hundred times what it should; written zero times, every case would
// be scored against an empty store.
func TestRunWritesEachSharedHistoryOnce(t *testing.T) {
	suite := Expand(extended(t, "s"), 0)
	c := &counting{}
	if _, err := Run(c, suite, Options{}); err != nil {
		t.Fatal(err)
	}
	want := 0
	seen := map[string]bool{}
	for _, sc := range suite {
		if !seen[sc.Group] {
			seen[sc.Group] = true
			want += len(sc.Setup)
		}
	}
	if c.resets != 3 || c.writes != want {
		t.Errorf("resets %d writes %d, want 3 and %d", c.resets, c.writes, want)
	}
}

// The depth table exists to separate a system that hands over the last
// checkpoint from one that hands over the record. A reader that sees only the
// newest checkpoint must show the cliff; one that sees every cited event must
// not.
func TestTheDepthTableSeparatesTheLastCheckpointFromTheRecord(t *testing.T) {
	var last, all Result
	last.Adapter, all.Adapter = "last", "all"
	for _, sc := range extended(t, "s") {
		if sc.Skill != "multi-hop-handoff" {
			continue
		}
		var parts []string
		for _, i := range sc.Evidence {
			parts = append(parts, sc.Setup[i].Flatten())
		}
		newest := sc.Setup[sc.Evidence[len(sc.Evidence)-1]].Flatten()
		last.Scores = append(last.Scores, grade(sc, "last", Response{Text: newest}))
		all.Scores = append(all.Scores, grade(sc, "all", Response{Text: strings.Join(parts, "\n\n")}))
	}
	if len(last.Scores) == 0 {
		t.Fatal("no chain cases generated")
	}
	out := depth([]Result{all, last})
	for _, want := range []string{
		"all                    100%     100%     100%     100%     100%",
		"last                   100%       0%       0%       0%       0%",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("depth table lacks %q:\n%s", want, out)
		}
	}
}
