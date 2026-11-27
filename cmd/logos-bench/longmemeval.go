package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Coder8124/logos-bench/adapters"
	"github.com/Coder8124/logos-bench/eval"
	lme "github.com/Coder8124/logos-bench/longmemeval"
	"github.com/Coder8124/logos-bench/provider"
)

const lmeUsage = `logos-bench longmemeval — LongMemEval-S through the logos CLI

  go run ./cmd/logos-bench longmemeval [flags]          run whatever stages are unfinished
  go run ./cmd/logos-bench longmemeval report [flags]   print the table from what has finished

Each stage appends to a JSON-lines file in --out and skips what it already
holds, so an interrupted run picks up where it stopped. Errors are retried on
the next run.

data
  --data FILE        the dataset (default data/longmemeval_s_cleaned.json)
  --skip TYPES       question types to leave out, comma-separated
                     (default temporal-reasoning; "none" keeps them all)
  --limit N          only the first N questions — for timing a run before starting it
  --out DIR          where the stage files go (default runs/longmemeval)

stages
  --stage S          retrieve, answer, judge, or all (default all)
  --budget N         logos context budget in tokens (default 16000)
  --workers N        vaults built at once in retrieve (default 2)

models (answer and judge)
  --reader MODEL     reads the context and answers (default qwen3.8:27b)
  --judge MODEL      grades the answer with the official prompt (default: the reader)
  --runtime URL      OpenAI-compatible base URL (default: the local runtime found);
                     the key, if one is needed, is read from LME_API_KEY
  --num-ctx N        Ollama context window, fixed for the run (default 32768)
  --think LEVEL      Ollama reasoning level: off, low, medium, high (default off)
  --parallel N       answers or verdicts requested at once (default 1)

Files in --out
  retrieved.jsonl    what logos returned per question, with evidence recall
  answered.jsonl     the reader's answers
  hypotheses.jsonl   the answers in the official format, for evaluate_qa.py
  judged.jsonl       the verdicts
`

func longMemEval(args []string) error {
	if hasFlag(args, "--help") || hasFlag(args, "-h") {
		fmt.Print(lmeUsage)
		return nil
	}
	report := len(args) > 0 && args[0] == "report"

	skip := flagStr(args, "--skip", "temporal-reasoning")
	var skipped []string
	if skip != "none" {
		skipped = strings.Split(skip, ",")
	}
	data := flagStr(args, "--data", "data/longmemeval_s_cleaned.json")
	fmt.Printf("· loading %s\n", data)
	qs, err := lme.Load(data, skipped)
	if err != nil {
		return fmt.Errorf("%w\n  get it with: hf download xiaowu0162/longmemeval-cleaned longmemeval_s_cleaned.json --repo-type dataset --local-dir data", err)
	}
	limit, err := flagInt(args, "--limit", 0)
	if err != nil {
		return err
	}
	if limit > 0 && limit < len(qs) {
		qs = qs[:limit]
	}
	fmt.Printf("· %d questions (leaving out: %s)\n", len(qs), skip)

	out := flagStr(args, "--out", "runs/longmemeval")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	ret, err := lme.OpenLog(filepath.Join(out, "retrieved.jsonl"),
		func(r lme.Retrieved) string { return r.ID }, func(r lme.Retrieved) bool { return r.Err != "" })
	if err != nil {
		return err
	}
	defer ret.Close()
	ans, err := lme.OpenLog(filepath.Join(out, "answered.jsonl"),
		func(a lme.Answered) string { return a.ID }, func(a lme.Answered) bool { return a.Err != "" })
	if err != nil {
		return err
	}
	defer ans.Close()
	jud, err := lme.OpenLog(filepath.Join(out, "judged.jsonl"),
		func(j lme.Judged) string { return j.ID }, func(j lme.Judged) bool { return j.Err != "" })
	if err != nil {
		return err
	}
	defer jud.Close()

	if !report {
		if err := lmeStages(args, qs, out, ret, ans, jud); err != nil {
			fmt.Print(lme.Report(qs, ret.Done, ans.Done, jud.Done))
			return err
		}
	}
	fmt.Print(lme.Report(qs, ret.Done, ans.Done, jud.Done))
	return nil
}

func lmeStages(args []string, qs []lme.Question, out string,
	ret *lme.Log[lme.Retrieved], ans *lme.Log[lme.Answered], jud *lme.Log[lme.Judged]) error {
	stage := flagStr(args, "--stage", "all")
	if stage != "all" && stage != "retrieve" && stage != "answer" && stage != "judge" {
		return fmt.Errorf("--stage is retrieve, answer, judge or all, not %q", stage)
	}
	progress := progressPrinter()

	if stage == "all" || stage == "retrieve" {
		budget, err := flagInt(args, "--budget", 16000)
		if err != nil {
			return err
		}
		workers, err := flagInt(args, "--workers", 2)
		if err != nil {
			return err
		}
		if workers < 1 {
			workers = 1
		}
		version, _ := exec.Command("logos", "version").Output()
		stores := make([]eval.Adapter, workers)
		for i := range stores {
			s, err := adapters.NewLogosCLI()
			if err != nil {
				return err
			}
			defer s.Close()
			stores[i] = s
		}
		fmt.Printf("· retrieve: %d left, budget %d, %d at a time\n", len(qs)-len(ret.Done), budget, workers)
		err = lme.Retrieve(qs, stores, adapters.DocPath, budget, strings.TrimSpace(string(version)), ret, progress)
		fmt.Println()
		if err != nil {
			return err
		}
	}

	if stage == "all" || stage == "answer" || stage == "judge" {
		reader, judge, parallel, err := lmeModels(args)
		if err != nil {
			return err
		}
		if stage != "judge" {
			fmt.Printf("· answer: %d left, reader %s\n", countLeft(qs, ret.Done, ans.Done), reader)
			err := lme.Answer(qs, ret.Done, reader, parallel, ans, progress)
			fmt.Println()
			if err != nil {
				return err
			}
			if err := writeHypotheses(filepath.Join(out, "hypotheses.jsonl"), qs, ans.Done); err != nil {
				return err
			}
		}
		if stage != "answer" {
			fmt.Printf("· judge: %d left, judge %s\n", countLeft(qs, ans.Done, jud.Done), judge)
			err := lme.Judge(qs, ans.Done, judge, parallel, jud, progress)
			fmt.Println()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func countLeft[A, B any](qs []lme.Question, ready map[string]A, done map[string]B) int {
	n := 0
	for _, q := range qs {
		_, r := ready[q.ID]
		_, d := done[q.ID]
		if r && !d {
			n++
		}
	}
	return n
}

func lmeModels(args []string) (reader, judge lme.Model, parallel int, err error) {
	p, err := runtime(args)
	if err != nil {
		return reader, judge, 0, err
	}
	// A 27B model reading 20k tokens on a laptop takes minutes.
	p = p.WithTimeout(30 * time.Minute)

	numCtx, err := flagInt(args, "--num-ctx", 32768)
	if err != nil {
		return reader, judge, 0, err
	}
	parallel, err = flagInt(args, "--parallel", 1)
	if err != nil {
		return reader, judge, 0, err
	}
	think := flagStr(args, "--think", "off")
	readerName := flagStr(args, "--reader", "qwen3.8:27b")
	reader = lme.Model{P: p, Name: readerName, Opts: provider.Opts{Think: think, NumCtx: numCtx}}
	// The official judge is asked for yes or no with max_tokens 10.
	judge = lme.Model{P: p, Name: flagStr(args, "--judge", readerName),
		Opts: provider.Opts{Think: think, NumCtx: numCtx, MaxTokens: 10}}
	return reader, judge, parallel, nil
}

// writeHypotheses rewrites the official-format file from every answer so far,
// in dataset order.
func writeHypotheses(path string, qs []lme.Question, done map[string]lme.Answered) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, q := range qs {
		if a, ok := done[q.ID]; ok {
			if err := enc.Encode(map[string]string{"question_id": q.ID, "hypothesis": a.Hypothesis}); err != nil {
				f.Close()
				return err
			}
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// progressPrinter prints one line per finished question, with a running
// estimate of what is left. A line each rather than a redrawn bar, so a run
// left going overnight leaves a readable log.
func progressPrinter() lme.Progress {
	var mu sync.Mutex
	starts := map[string]time.Time{}
	return func(stage string, done, all int, id string, took time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		// Wall-clock rate, so questions run side by side are not counted twice.
		if _, ok := starts[stage]; !ok {
			starts[stage] = time.Now().Add(-took)
		}
		elapsed := time.Since(starts[stage])
		left := time.Duration(int64(elapsed) / int64(done) * int64(all-done))
		fmt.Printf("  %-8s %4d/%-4d %-22s %6.1fs   ~%s left\n", stage, done, all, id, took.Seconds(),
			left.Round(time.Minute))
	}
}
