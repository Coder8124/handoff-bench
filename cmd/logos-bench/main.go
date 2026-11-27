// Command logos-bench runs the continuity suite against logos (via its CLI,
// pinned to 0.5.8) and whatever comparison systems are installed. See the
// top-level README for what is measured and why it lives in its own repo.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Coder8124/logos-bench/adapters"
	"github.com/Coder8124/logos-bench/eval"
	"github.com/Coder8124/logos-bench/provider"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) >= 1 {
		switch args[0] {
		case "list":
			return listScenarios(args[1:])
		case "export":
			return export(args[1:])
		case "longmemeval":
			return longMemEval(args[1:])
		case "act":
			return act(args[1:])
		case "mine":
			return mine(args[1:])
		case "help", "-h", "--help":
			fmt.Print(usage)
			return nil
		}
	}
	return runBench(args)
}

const usage = `logos-bench — the continuity suite

  go run ./cmd/logos-bench [flags]          run the suite
  go run ./cmd/logos-bench list [flags]     list the cases
  go run ./cmd/logos-bench export [flags]   write the suite as JSON lines
  go run ./cmd/logos-bench act [flags]      the action probe: a model picks the next move (--help)
  go run ./cmd/logos-bench mine [flags]     candidate cases from a Logos vault's real sessions (--help)
  go run ./cmd/logos-bench longmemeval      LongMemEval-S through the logos CLI (--help)

which cases
  --suite core|extended|all   hand-written, generated, or both (default all)
  --groups N                  generated histories (default 5; 33 cases each)
  --haystack s|m|l            filler per history: ~5k, ~24k or ~115k tokens (default m)
  --seed N                    which generated world (default 1)
  --only TEXT                 keep cases whose id, family or skill contains TEXT
  --variants                  also ask every case in its other wordings
  --seeds N                   and, for ungrouped cases, with N distractor sets

which systems
  --logos-only                logos and nothing else
  --no-logos                  the baselines and comparison systems, without logos
  --vector-rag MODEL          add top-k embedding retrieval using MODEL on the local runtime
  --self-notes MODEL          add an agent that keeps its own HANDOFF.md, rewritten by MODEL
                              at every checkpoint (one model call per checkpoint: slow)

model runtime (for --vector-rag, --self-notes and act)
  --runtime URL               an OpenAI-compatible endpoint (key in LME_API_KEY);
                              default the first local runtime found
  --num-ctx N                 context window to ask for (default 32768)
  --think off|low|medium|high reasoning, where the runtime supports it (default off)

output
  --verbose                   every case, every system
  --dump                      every response as it is graded
  --out FILE                  export: write here instead of stdout
`

// selectSuite builds the cases the flags ask for.
func selectSuite(args []string) ([]eval.Scenario, error) {
	which := flagStr(args, "--suite", "all")
	var suite []eval.Scenario
	if which == "core" || which == "all" {
		suite = append(suite, eval.Suite()...)
	}
	if which == "extended" || which == "all" {
		groups, err := flagInt(args, "--groups", 5)
		if err != nil {
			return nil, err
		}
		seed, err := flagInt(args, "--seed", 1)
		if err != nil {
			return nil, err
		}
		ext, err := eval.Extended(eval.GenOptions{
			Groups: groups, Haystack: flagStr(args, "--haystack", "m"), Seed: int64(seed),
		})
		if err != nil {
			return nil, err
		}
		suite = append(suite, ext...)
	}
	if suite == nil {
		return nil, fmt.Errorf("--suite is core, extended or all, not %q", which)
	}
	only := flagStr(args, "--only", "")
	suite = eval.Select(suite, only)
	if len(suite) == 0 {
		return nil, fmt.Errorf("no scenarios match %q", only)
	}
	if hasFlag(args, "--variants") || hasFlag(args, "--seeds") {
		seeds, err := flagInt(args, "--seeds", 0)
		if err != nil {
			return nil, err
		}
		suite = eval.Expand(suite, seeds)
	}
	return suite, nil
}

func describe(suite []eval.Scenario, args []string) {
	fmt.Printf("· %s\n", eval.Composition(suite))
	if total, largest := eval.SetupTokens(suite); total > 0 {
		fmt.Printf("· %s tokens of history written per system; the largest single history is %s\n",
			thousands(total), thousands(largest))
	}
	if only := flagStr(args, "--only", ""); only != "" {
		fmt.Printf("· filtered to %q\n", only)
	}
}

func runBench(args []string) error {
	var (
		verbose = hasFlag(args, "--verbose")
		dump    = hasFlag(args, "--dump")
	)
	suite, err := selectSuite(args)
	if err != nil {
		return err
	}
	describe(suite, args)

	systems, err := buildSystems(args)
	if err != nil {
		return err
	}
	defer closeAll(systems)

	var results []eval.Result
	for _, sys := range systems {
		opts := eval.Options{
			Progress: func(adapter, scenario string, done, total int) {
				fmt.Printf("\r  %-18s %3d/%d  %-36s", adapter, done, total, scenario)
			},
		}
		if dump {
			opts.Trace = func(sc eval.Scenario, resp eval.Response, score eval.Score) {
				fmt.Printf("\r%80s\r", "")
				fmt.Printf("\n╭─ %s · %s · fidelity %.0f%%\n", sys.Name(), sc.ID, score.Fidelity()*100)
				for _, line := range splitLines(resp.Text) {
					fmt.Printf("│ %s\n", line)
				}
				if resp.Err != nil {
					fmt.Printf("│ ERROR: %v\n", resp.Err)
				}
				fmt.Printf("╰─ missed: %v · leaked: %v · unsignalled: %v\n",
					score.Missed, score.Leaked, score.Unsignalled)
			}
		}
		scores, err := eval.Run(sys, suite, opts)
		fmt.Printf("\r%80s\r", "")
		if err != nil {
			fmt.Fprintf(os.Stderr, "  %s failed: %v\n", sys.Name(), err)
			continue
		}
		results = append(results, eval.Result{Adapter: sys.Name(), Scores: scores})
	}

	fmt.Print(eval.Report(results, verbose))
	return nil
}

// buildSystems is every system the flags ask for. The first is the one every
// comparison in the report is against.
func buildSystems(args []string) ([]eval.Adapter, error) {
	bare, noLogos := hasFlag(args, "--logos-only"), hasFlag(args, "--no-logos")
	if bare && noLogos {
		return nil, fmt.Errorf("--logos-only and --no-logos leave nothing to run")
	}
	var systems []eval.Adapter
	if !noLogos {
		logos, err := adapters.NewLogosCLI()
		if err != nil {
			return nil, err
		}
		systems = append(systems, logos)
	}
	if bare {
		return systems, nil
	}
	systems = append(systems, &adapters.StaticFile{}, &adapters.Recency{}, &adapters.Dump{}, adapters.None{})
	if model := flagStr(args, "--vector-rag", ""); model != "" {
		p, err := runtime(args)
		if err != nil {
			return nil, fmt.Errorf("--vector-rag: %w", err)
		}
		systems = append(systems, adapters.NewVectorRAG(p, model, 8))
	}
	if model := flagStr(args, "--self-notes", ""); model != "" {
		p, err := runtime(args)
		if err != nil {
			return nil, fmt.Errorf("--self-notes: %w", err)
		}
		o, err := modelOpts(args)
		if err != nil {
			return nil, err
		}
		systems = append(systems, adapters.NewSelfNotes(p.WithTimeout(30*time.Minute), model, o))
	}
	for _, ext := range adapters.Discover() {
		systems = append(systems, ext)
	}
	return systems, nil
}

func closeAll(systems []eval.Adapter) {
	for _, s := range systems {
		s.Close()
	}
}

// runtime is the model runtime --runtime names, or the first one that
// answers.
func runtime(args []string) (*provider.Provider, error) {
	if url := flagStr(args, "--runtime", ""); url != "" {
		p := provider.New("runtime", url, os.Getenv("LME_API_KEY"))
		if strings.Contains(url, "localhost:11434") || strings.Contains(url, "127.0.0.1:11434") {
			p.Name = "Ollama"
		}
		return p, nil
	}
	found := provider.Resolve()
	if len(found) == 0 {
		return nil, fmt.Errorf("no model runtime answered (start Ollama, or pass --runtime)")
	}
	return found[0].Provider, nil
}

// modelOpts is --num-ctx and --think, for every model call outside LongMemEval.
func modelOpts(args []string) (provider.Opts, error) {
	numCtx, err := flagInt(args, "--num-ctx", 32768)
	if err != nil {
		return provider.Opts{}, err
	}
	return provider.Opts{Think: flagStr(args, "--think", "off"), NumCtx: numCtx}, nil
}

func listScenarios(args []string) error {
	suite, err := selectSuite(args)
	if err != nil {
		return err
	}
	describe(suite, args)
	fmt.Println()
	for _, s := range suite {
		mark := "+"
		if s.Known == eval.KnownWeakness {
			mark = "−"
		}
		fmt.Printf("%s %-34s %-12s %-18s %s\n", mark, s.ID, s.Family, clipStr(s.Skill, 18), s.Why)
	}
	fmt.Println("\n+ expected strength   − known weakness")
	return nil
}

func export(args []string) error {
	suite, err := selectSuite(args)
	if err != nil {
		return err
	}
	w := os.Stdout
	if path := flagStr(args, "--out", ""); path != "" {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
		describe(suite, args)
	}
	buf := bufio.NewWriter(w)
	if err := eval.Export(buf, suite); err != nil {
		return err
	}
	return buf.Flush()
}

func thousands(n int) string {
	if n >= 10_000 {
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return strconv.Itoa(n)
}

func flagInt(args []string, name string, def int) (int, error) {
	v := flagStr(args, name, "")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s wants a whole number, not %q", name, v)
	}
	return n, nil
}

func clipStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func splitLines(s string) []string {
	if s == "" {
		return []string{"(empty)"}
	}
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func flagStr(args []string, name, def string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return def
}
