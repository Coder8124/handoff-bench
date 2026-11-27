// Package longmemeval runs LongMemEval (Wu et al., ICLR 2025) against logos
// through its CLI, the way the rest of this repo measures it.
//
// logos ships its own `logos bench memory`, but that harness embeds each
// session directly and ranks by cosine similarity — it never runs `logos
// index` or `logos context`, so its numbers describe an embedding model, not
// the product. Here every question gets a fresh vault holding its haystack,
// one page per chat session, and the reader sees exactly what `logos context`
// returns for the question and nothing else.
//
// The reader and judge prompts are LongMemEval's own, copied verbatim from
// src/generation/run_generation.py and src/evaluation/evaluate_qa.py, so a
// number from here differs from a published one only in the models chosen.
// The hypotheses are also written in the official format, so they can be
// re-graded with the official script and its gpt-4o judge.
//
// A run is three stages, each resumable from its own JSON-lines file:
// retrieve (logos alone, no LLM), answer (the reader), judge. Retrieval is
// the expensive part to rebuild and the only part that measures logos, so it
// is kept apart: one retrieval can be read by any number of readers.
package longmemeval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Turn is one message of a chat session.
type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Question is one LongMemEval instance with its haystack.
type Question struct {
	ID         string          `json:"question_id"`
	Type       string          `json:"question_type"`
	Question   string          `json:"question"`
	Answer     json.RawMessage `json:"answer"`
	Date       string          `json:"question_date"`
	Dates      []string        `json:"haystack_dates"`
	SessionIDs []string        `json:"haystack_session_ids"`
	Sessions   [][]Turn        `json:"haystack_sessions"`
	Evidence   []string        `json:"answer_session_ids"`
}

// Abstention questions ask about something the history never says; the
// dataset marks them with an _abs suffix on the id.
func (q Question) Abstention() bool { return strings.HasSuffix(q.ID, "_abs") }

// AnswerText is the gold answer as the official script formats it: a string
// as is, a number as Python's str() would print it.
func (q Question) AnswerText() string {
	var s string
	if json.Unmarshal(q.Answer, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(q.Answer))
}

// Category is the row a question is reported under. Abstention questions are
// their own row, as in the paper, whatever type they were drawn from.
func Category(id, typ string) string {
	if strings.HasSuffix(id, "_abs") {
		return "abstention"
	}
	return typ
}

// Load reads the dataset and drops every question whose type is in skip.
func Load(path string, skip []string) ([]Question, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var all []Question
	if err := json.NewDecoder(bufio.NewReaderSize(f, 1<<20)).Decode(&all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	drop := map[string]bool{}
	for _, s := range skip {
		drop[strings.TrimSpace(s)] = true
	}
	out := all[:0]
	for _, q := range all {
		if !drop[q.Type] {
			out = append(out, q)
		}
	}
	return out, nil
}

// SessionTime parses LongMemEval's "2023/05/20 (Sat) 02:21".
func SessionTime(s string) (time.Time, error) {
	return time.Parse("2006/01/02 (Mon) 15:04", s)
}

// Render is one session as the page logos indexes: the date first, then the
// conversation. Session ids never appear — evidence sessions are named
// answer_…, and a reader shown that would be handed the answer's location.
func Render(date string, turns []Turn) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Chat session, %s\n\n", date)
	for _, t := range turns {
		fmt.Fprintf(&b, "**%s:** %s\n\n", t.Role, strings.TrimSpace(t.Content))
	}
	return b.String()
}

// Title is the page title for the i-th session of a haystack. The index keeps
// titles unique, so each session has a path of its own to be cited by.
func Title(i int, date string) string {
	return fmt.Sprintf("Chat session %d, %s", i+1, date)
}

// The prompts below are LongMemEval's, verbatim.

// ReaderPrompt is run_generation.py's chain-of-thought reader over full
// sessions (history_format=nl, cot=true, no user-fact expansion).
const ReaderPrompt = "I will give you several history chats between you and a user. Please answer the question based on the relevant chat history. Answer the question step by step: first extract all the relevant information, and then reason over the information to get the answer.\n\n\nHistory Chats:\n\n%s\n\nCurrent Date: %s\nQuestion: %s\nAnswer (step by step):"

const (
	judgeDefault    = "I will give you a question, a correct answer, and a response from a model. Please answer yes if the response contains the correct answer. Otherwise, answer no. If the response is equivalent to the correct answer or contains all the intermediate steps to get the correct answer, you should also answer yes. If the response only contains a subset of the information required by the answer, answer no. \n\nQuestion: %s\n\nCorrect Answer: %s\n\nModel Response: %s\n\nIs the model response correct? Answer yes or no only."
	judgeTemporal   = "I will give you a question, a correct answer, and a response from a model. Please answer yes if the response contains the correct answer. Otherwise, answer no. If the response is equivalent to the correct answer or contains all the intermediate steps to get the correct answer, you should also answer yes. If the response only contains a subset of the information required by the answer, answer no. In addition, do not penalize off-by-one errors for the number of days. If the question asks for the number of days/weeks/months, etc., and the model makes off-by-one errors (e.g., predicting 19 days when the answer is 18), the model's response is still correct. \n\nQuestion: %s\n\nCorrect Answer: %s\n\nModel Response: %s\n\nIs the model response correct? Answer yes or no only."
	judgeUpdate     = "I will give you a question, a correct answer, and a response from a model. Please answer yes if the response contains the correct answer. Otherwise, answer no. If the response contains some previous information along with an updated answer, the response should be considered as correct as long as the updated answer is the required answer.\n\nQuestion: %s\n\nCorrect Answer: %s\n\nModel Response: %s\n\nIs the model response correct? Answer yes or no only."
	judgePreference = "I will give you a question, a rubric for desired personalized response, and a response from a model. Please answer yes if the response satisfies the desired response. Otherwise, answer no. The model does not need to reflect all the points in the rubric. The response is correct as long as it recalls and utilizes the user's personal information correctly.\n\nQuestion: %s\n\nRubric: %s\n\nModel Response: %s\n\nIs the model response correct? Answer yes or no only."
	judgeAbstention = "I will give you an unanswerable question, an explanation, and a response from a model. Please answer yes if the model correctly identifies the question as unanswerable. The model could say that the information is incomplete, or some other information is given but the asked information is not.\n\nQuestion: %s\n\nExplanation: %s\n\nModel Response: %s\n\nDoes the model correctly identify the question as unanswerable? Answer yes or no only."
)

// JudgePrompt is evaluate_qa.py's get_anscheck_prompt.
func JudgePrompt(q Question, response string) (string, error) {
	t := judgeDefault
	switch {
	case q.Abstention():
		t = judgeAbstention
	case q.Type == "temporal-reasoning":
		t = judgeTemporal
	case q.Type == "knowledge-update":
		t = judgeUpdate
	case q.Type == "single-session-preference":
		t = judgePreference
	case q.Type == "single-session-user", q.Type == "single-session-assistant", q.Type == "multi-session":
	default:
		return "", fmt.Errorf("%s: no judge prompt for type %q", q.ID, q.Type)
	}
	return fmt.Sprintf(t, q.Question, q.AnswerText(), response), nil
}

// Verdict is the official rule: the label is whether "yes" appears anywhere
// in the judge's reply.
func Verdict(reply string) bool { return strings.Contains(strings.ToLower(reply), "yes") }

// Retrieved is the retrieve stage's record for one question.
type Retrieved struct {
	ID       string   `json:"question_id"`
	Type     string   `json:"question_type"`
	Budget   int      `json:"budget"`
	Logos    string   `json:"logos"`
	Context  string   `json:"context"`
	Sessions []string `json:"retrieved_sessions"` // cited by the context, in order
	Evidence []string `json:"evidence_sessions"`
	// RecallAll is every evidence session in the context; RecallAny, at
	// least one. Neither is defined for an abstention question.
	RecallAll bool    `json:"recall_all"`
	RecallAny bool    `json:"recall_any"`
	Pages     int     `json:"pages"`
	WriteSecs float64 `json:"write_secs"`
	ReadSecs  float64 `json:"read_secs"` // index + context
	Err       string  `json:"error,omitempty"`
}

// Answered is the answer stage's record.
type Answered struct {
	ID         string  `json:"question_id"`
	Hypothesis string  `json:"hypothesis"`
	Reader     string  `json:"reader"`
	PromptToks int     `json:"prompt_tokens"`
	Secs       float64 `json:"secs"`
	Err        string  `json:"error,omitempty"`
}

// Judged is the judge stage's record.
type Judged struct {
	ID      string `json:"question_id"`
	Type    string `json:"question_type"`
	Judge   string `json:"judge"`
	Reply   string `json:"reply"`
	Correct bool   `json:"correct"`
	Err     string `json:"error,omitempty"`
}

// Cited lists the sessions a context cites, in the order it cites them, by
// matching each page's path in the context's backticked references.
func Cited(context string, paths map[string]string) []string {
	type hit struct {
		at  int
		sid string
	}
	var hits []hit
	for path, sid := range paths {
		if i := strings.Index(context, "`"+path+"`"); i >= 0 {
			hits = append(hits, hit{i, sid})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].at < hits[b].at })
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.sid
	}
	return out
}

// Log is an append-only JSON-lines file of one stage's records: a run that is
// stopped resumes after the last complete line. A record with an error is not
// counted as done, so a rerun retries it.
type Log[T any] struct {
	mu   sync.Mutex
	f    *os.File
	Done map[string]T
}

// OpenLog reads what path already holds and opens it for appending.
func OpenLog[T any](path string, id func(T) string, failed func(T) bool) (*Log[T], error) {
	l := &Log[T]{Done: map[string]T{}}
	if data, err := os.ReadFile(path); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(data)))
		sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
		for sc.Scan() {
			var rec T
			if json.Unmarshal(sc.Bytes(), &rec) != nil {
				continue // a line cut off by an interrupted run
			}
			if !failed(rec) {
				l.Done[id(rec)] = rec
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	l.f = f
	return l, nil
}

// Add appends one record and syncs it, so a crash loses at most the question
// in flight.
func (l *Log[T]) Add(id string, rec T, failed bool) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.f.Write(append(line, '\n')); err != nil {
		return err
	}
	if !failed {
		l.Done[id] = rec
	}
	return l.f.Sync()
}

func (l *Log[T]) Close() error { return l.f.Close() }
