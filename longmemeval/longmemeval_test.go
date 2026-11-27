package longmemeval

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Coder8124/logos-bench/eval"
)

func question(id, typ string) Question {
	return Question{
		ID: id, Type: typ, Question: "Which city did I move to?", Answer: json.RawMessage(`"Lisbon"`),
		Date:       "2023/06/01 (Thu) 10:00",
		Dates:      []string{"2023/05/01 (Mon) 09:00", "2023/05/02 (Tue) 09:00", "2023/05/03 (Wed) 09:00"},
		SessionIDs: []string{"noise_1", "answer_abc_1", "noise_2"},
		Sessions: [][]Turn{
			{{"user", "Recommend a podcast."}},
			{{"user", "I just moved to Lisbon."}, {"assistant", "Welcome to Portugal!"}},
			{{"user", "How do I descale a kettle?"}},
		},
		Evidence: []string{"answer_abc_1"},
	}
}

// Each type must get the prompt evaluate_qa.py gives it; a preference
// question graded as a plain fact would fail answers the paper counts right.
func TestJudgePromptFollowsTheOfficialChoice(t *testing.T) {
	cases := []struct{ id, typ, want string }{
		{"q1", "single-session-user", "Correct Answer: Lisbon"},
		{"q2", "multi-session", "only contains a subset"},
		{"q3", "knowledge-update", "along with an updated answer"},
		{"q4", "single-session-preference", "Rubric: Lisbon"},
		{"q5", "temporal-reasoning", "off-by-one"},
		{"q6_abs", "multi-session", "Explanation: Lisbon"},
	}
	for _, c := range cases {
		p, err := JudgePrompt(question(c.id, c.typ), "You moved to Lisbon.")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p, c.want) || !strings.HasSuffix(strings.TrimSpace(p), "yes or no only.") {
			t.Errorf("%s (%s): prompt lacks %q:\n%s", c.id, c.typ, c.want, p)
		}
	}
	if _, err := JudgePrompt(question("q7", "something-new"), "x"); err == nil {
		t.Error("an unknown type was judged instead of refused")
	}
}

func TestVerdictIsTheOfficialSubstringRule(t *testing.T) {
	for reply, want := range map[string]bool{"yes": true, "Yes.": true, " YES": true, "no": false, "No, it is not.": false, "": false} {
		if Verdict(reply) != want {
			t.Errorf("Verdict(%q) = %v", reply, !want)
		}
	}
}

func TestANumericAnswerIsFormattedAsPythonWould(t *testing.T) {
	q := question("q", "multi-session")
	q.Answer = json.RawMessage(`3`)
	if got := q.AnswerText(); got != "3" {
		t.Errorf("got %q", got)
	}
}

// Evidence sessions are named answer_…; a reader that saw the name would know
// where the answer was.
func TestPagesNeverCarrySessionIDs(t *testing.T) {
	q := question("q", "single-session-user")
	for i, s := range q.Sessions {
		page := Title(i, q.Dates[i]) + "\n" + Render(q.Dates[i], s)
		if strings.Contains(page, "answer_") || strings.Contains(page, q.SessionIDs[i]) {
			t.Errorf("session %d page names its id:\n%s", i, page)
		}
		if !strings.Contains(page, q.Dates[i]) {
			t.Errorf("session %d page lost its date", i)
		}
	}
}

// fake is a store that returns the pages whose text mentions any word of the
// question, cited the way logos cites them.
type fake struct {
	docs   []eval.Event
	resets int
}

func (f *fake) Name() string             { return "fake" }
func (f *fake) Close() error             { return nil }
func (f *fake) Reset() error             { f.docs = nil; f.resets++; return nil }
func (f *fake) Write(e eval.Event) error { f.docs = append(f.docs, e); return nil }
func (f *fake) Read(q eval.Query) (eval.Response, error) {
	var b strings.Builder
	for _, d := range f.docs {
		if strings.Contains(d.Text, "moved") {
			b.WriteString("### " + d.Title + "  `" + path(d.Title) + "`\n" + d.Text)
		}
	}
	return eval.Response{Text: b.String()}, nil
}

func path(title string) string { return "topics/" + strings.ReplaceAll(title, " ", "-") }

func TestRetrievalTracesCitationsBackToSessions(t *testing.T) {
	f := &fake{}
	r := retrieveOne(f, path, question("q", "single-session-user"), 100)
	if r.Err != "" {
		t.Fatal(r.Err)
	}
	if len(f.docs) != 3 || f.resets != 1 {
		t.Fatalf("wrote %d pages after %d resets", len(f.docs), f.resets)
	}
	if f.docs[1].TS <= f.docs[0].TS {
		t.Error("session dates did not reach the store")
	}
	if strings.Join(r.Sessions, ",") != "answer_abc_1" || !r.RecallAll || !r.RecallAny {
		t.Errorf("cited %v, recall all %v any %v", r.Sessions, r.RecallAll, r.RecallAny)
	}

	abs := retrieveOne(f, path, question("q_abs", "single-session-user"), 100)
	if abs.RecallAll || abs.RecallAny {
		t.Error("recall is counted for an abstention question")
	}
}

func TestCitedKeepsTheContextsOrder(t *testing.T) {
	ctx := "### b `topics/b`\n...\n### a `topics/a`\n"
	got := Cited(ctx, map[string]string{"topics/a": "A", "topics/b": "B", "topics/c": "C"})
	if strings.Join(got, ",") != "B,A" {
		t.Errorf("got %v", got)
	}
	// One path that prefixes another must not be cited by the longer one.
	got = Cited("`topics/chat-session-11`", map[string]string{"topics/chat-session-1": "one", "topics/chat-session-11": "eleven"})
	if strings.Join(got, ",") != "eleven" {
		t.Errorf("got %v", got)
	}
}

func TestWilsonMatchesKnownValues(t *testing.T) {
	lo, hi := Wilson(50, 100)
	if math.Abs(lo-0.4038) > 1e-3 || math.Abs(hi-0.5962) > 1e-3 {
		t.Errorf("50/100: %.4f–%.4f", lo, hi)
	}
	if lo, hi := Wilson(0, 10); lo != 0 || hi < 0.27 || hi > 0.28 {
		t.Errorf("0/10: %.4f–%.4f", lo, hi)
	}
}

// A stopped run must resume: finished records kept, a failed one retried, a
// line cut off mid-write ignored.
func TestLogResumes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	id := func(a Answered) string { return a.ID }
	failed := func(a Answered) bool { return a.Err != "" }
	l, err := OpenLog(p, id, failed)
	if err != nil {
		t.Fatal(err)
	}
	l.Add("a", Answered{ID: "a", Hypothesis: "x"}, false)
	l.Add("b", Answered{ID: "b", Err: "timeout"}, true)
	l.Close()
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"question_id":"c","hypo`)
	f.Close()

	l, err = OpenLog(p, id, failed)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, ok := l.Done["a"]; !ok || len(l.Done) != 1 {
		t.Errorf("done after reopening: %v", l.Done)
	}
}

func TestLoadSkipsTypes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.json")
	data, _ := json.Marshal([]Question{question("1", "temporal-reasoning"), question("2", "multi-session")})
	os.WriteFile(p, data, 0o644)
	qs, err := Load(p, []string{"temporal-reasoning"})
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 1 || qs[0].ID != "2" {
		t.Errorf("kept %v", qs)
	}
}
