package longmemeval

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Coder8124/logos-bench/eval"
	"github.com/Coder8124/logos-bench/provider"
)

// Progress is told about each question as it finishes.
type Progress func(stage string, done, total int, id string, took time.Duration)

// work runs fn over every question not already done, n at a time.
func work(qs []Question, done func(string) bool, n int, stage string, progress Progress,
	fn func(worker int, q Question) error) error {
	var todo []Question
	for _, q := range qs {
		if !done(q.ID) {
			todo = append(todo, q)
		}
	}
	if n < 1 {
		n = 1
	}
	jobs := make(chan Question)
	var (
		wg       sync.WaitGroup
		finished atomic.Int64
		mu       sync.Mutex
		first    error
	)
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for q := range jobs {
				start := time.Now()
				if err := fn(w, q); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
				}
				if progress != nil {
					progress(stage, int(finished.Add(1)), len(todo), q.ID, time.Since(start))
				}
			}
		}(w)
	}
	for _, q := range todo {
		mu.Lock()
		stop := first != nil
		mu.Unlock()
		if stop {
			break
		}
		jobs <- q
	}
	close(jobs)
	wg.Wait()
	return first
}

// Retrieve gives each question a fresh store holding its haystack and records
// what the store hands back for the question. stores[i] serves worker i, so
// each worker has a vault of its own; docPath is where the store files a
// document of a given title, which is how the context's citations are traced
// back to sessions.
func Retrieve(qs []Question, stores []eval.Adapter, docPath func(title string) string, budget int,
	version string, log *Log[Retrieved], progress Progress) error {
	return work(qs, func(id string) bool { _, ok := log.Done[id]; return ok }, len(stores), "retrieve", progress,
		func(w int, q Question) error {
			rec := retrieveOne(stores[w], docPath, q, budget)
			rec.Logos = version
			return log.Add(q.ID, rec, rec.Err != "")
		})
}

func retrieveOne(store eval.Adapter, docPath func(string) string, q Question, budget int) Retrieved {
	rec := Retrieved{ID: q.ID, Type: q.Type, Budget: budget, Evidence: q.Evidence, Pages: len(q.Sessions)}
	fail := func(err error) Retrieved { rec.Err = err.Error(); return rec }
	if len(q.Dates) != len(q.Sessions) || len(q.SessionIDs) != len(q.Sessions) {
		return fail(fmt.Errorf("%d sessions, %d dates, %d ids", len(q.Sessions), len(q.Dates), len(q.SessionIDs)))
	}
	if err := store.Reset(); err != nil {
		return fail(err)
	}
	start := time.Now()
	paths := map[string]string{}
	for i, turns := range q.Sessions {
		ts, err := SessionTime(q.Dates[i])
		if err != nil {
			return fail(err)
		}
		title := Title(i, q.Dates[i])
		paths[docPath(title)] = q.SessionIDs[i]
		ev := eval.Event{TS: ts.Unix(), Actor: "user", Kind: eval.KindDoc, Title: title, Text: Render(q.Dates[i], turns)}
		if err := store.Write(ev); err != nil {
			return fail(err)
		}
	}
	rec.WriteSecs = time.Since(start).Seconds()

	start = time.Now()
	resp, err := store.Read(eval.Query{Task: q.Question, Budget: budget})
	if err == nil {
		err = resp.Err
	}
	rec.ReadSecs = time.Since(start).Seconds()
	if err != nil {
		return fail(err)
	}
	rec.Context = resp.Text
	rec.Sessions = Cited(resp.Text, paths)
	if !q.Abstention() {
		got := map[string]bool{}
		for _, s := range rec.Sessions {
			got[s] = true
		}
		rec.RecallAll = len(q.Evidence) > 0
		for _, e := range q.Evidence {
			if got[e] {
				rec.RecallAny = true
			} else {
				rec.RecallAll = false
			}
		}
	}
	return rec
}

// Model is one LLM endpoint and model, for the reader or the judge.
type Model struct {
	P    *provider.Provider
	Name string
	Opts provider.Opts
}

func (m Model) String() string { return m.Name + " @ " + m.P.BaseURL }

// Answer has the reader answer each question from its retrieved context.
func Answer(qs []Question, retrieved map[string]Retrieved, reader Model, parallel int,
	log *Log[Answered], progress Progress) error {
	have := func(id string) bool {
		if _, ok := log.Done[id]; ok {
			return true
		}
		_, ok := retrieved[id]
		return !ok // nothing retrieved yet: not this stage's to do
	}
	return work(qs, have, parallel, "answer", progress, func(_ int, q Question) error {
		r := retrieved[q.ID]
		prompt := fmt.Sprintf(ReaderPrompt, r.Context, q.Date, q.Question)
		start := time.Now()
		text, use, err := reader.P.Complete(reader.Name, prompt, reader.Opts)
		rec := Answered{ID: q.ID, Hypothesis: strings.TrimSpace(text), Reader: reader.String(),
			PromptToks: use.PromptTokens, Secs: time.Since(start).Seconds()}
		if err == nil && rec.Hypothesis == "" {
			err = fmt.Errorf("empty answer")
		}
		if err == nil && reader.Opts.NumCtx > 0 && use.PromptTokens >= reader.Opts.NumCtx {
			err = fmt.Errorf("prompt filled the %d-token window and was truncated; raise --num-ctx", reader.Opts.NumCtx)
		}
		if err != nil {
			rec.Err = err.Error()
		}
		return log.Add(q.ID, rec, err != nil)
	})
}

// Judge grades each answer with the official prompt for its type.
func Judge(qs []Question, answered map[string]Answered, judge Model, parallel int,
	log *Log[Judged], progress Progress) error {
	have := func(id string) bool {
		if _, ok := log.Done[id]; ok {
			return true
		}
		_, ok := answered[id]
		return !ok
	}
	return work(qs, have, parallel, "judge", progress, func(_ int, q Question) error {
		prompt, err := JudgePrompt(q, answered[q.ID].Hypothesis)
		if err != nil {
			return err
		}
		reply, _, err := judge.P.Complete(judge.Name, prompt, judge.Opts)
		// The official cap of 10 tokens assumes a judge that says yes or no
		// at once. A model that reasons first whatever `think` says (flint)
		// is cut off mid-thought and replies with nothing, so it is asked
		// again uncapped rather than scored on silence.
		if err == nil && strings.TrimSpace(reply) == "" && judge.Opts.MaxTokens > 0 {
			o := judge.Opts
			o.MaxTokens = 0
			reply, _, err = judge.P.Complete(judge.Name, prompt, o)
		}
		rec := Judged{ID: q.ID, Type: q.Type, Judge: judge.String(), Reply: strings.TrimSpace(reply), Correct: Verdict(reply)}
		if err == nil && rec.Reply == "" {
			// Silence is no verdict. Scored as "no", it reported 0.0% on
			// every answer of a run; as an error, a rerun judges it again.
			err = fmt.Errorf("judge %s gave no verdict", judge.Name)
		}
		if err != nil {
			rec.Err = err.Error()
		}
		return log.Add(q.ID, rec, err != nil)
	})
}
