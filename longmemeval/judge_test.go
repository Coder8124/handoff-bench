package longmemeval

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Coder8124/logos-bench/provider"
)

// silentThinker stands in for a model like flint that reasons before it
// answers whatever `think` says: under a token cap it is cut off mid-thought
// and replies with nothing. answerUncapped is what it says with no cap.
func silentThinker(t *testing.T, answerUncapped string) *provider.Provider {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Options map[string]any `json:"options"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		content := answerUncapped
		if _, capped := body.Options["num_predict"]; capped {
			content = ""
		}
		json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": content}})
	}))
	t.Cleanup(srv.Close)
	return provider.New("Ollama", srv.URL+"/v1", "")
}

func judgeOne(t *testing.T, p *provider.Provider) (*Log[Judged], Judged) {
	t.Helper()
	q := question("q1", "single-session-user")
	path := filepath.Join(t.TempDir(), "judged.jsonl")
	log, err := OpenLog(path, func(j Judged) string { return j.ID }, func(j Judged) bool { return j.Err != "" })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	judge := Model{P: p, Name: "flint", Opts: provider.Opts{MaxTokens: 10}}
	if err := Judge([]Question{q}, map[string]Answered{"q1": {ID: "q1", Hypothesis: "You moved to Lisbon."}},
		judge, 1, log, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var j Judged
	if err := json.Unmarshal(bytes.TrimSpace(raw), &j); err != nil {
		t.Fatalf("want one judged line, got %q: %v", raw, err)
	}
	return log, j
}

// A judge that runs out of tokens before saying yes or no gave no verdict.
// Scored as "no", one overnight run reported 0.0% on all 363 answers.
func TestAJudgeCutOffBeforeItsVerdictIsAskedAgainWithoutTheCap(t *testing.T) {
	log, j := judgeOne(t, silentThinker(t, "yes"))
	if !j.Correct || j.Err != "" {
		t.Errorf("want the uncapped retry's yes, got %+v", j)
	}
	if _, ok := log.Done["q1"]; !ok {
		t.Error("a judged answer was not marked done")
	}
}

func TestAJudgeThatNeverGivesAVerdictIsAnErrorNotAWrongAnswer(t *testing.T) {
	log, j := judgeOne(t, silentThinker(t, ""))
	if j.Err == "" {
		t.Errorf("an empty verdict was recorded as a judgement: %+v", j)
	}
	if _, ok := log.Done["q1"]; ok {
		t.Error("an unjudged answer was marked done, so a rerun would never judge it")
	}
}
