// Command logos-bench runs the continuity suite against logos (via its CLI,
// pinned to 0.5.0) and whatever comparison systems are installed. See the
// top-level README for what is measured and why it lives in its own repo.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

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

which cases
  --suite core|extended|all   hand-written, generated, or both (default all)
  --groups N                  generated histories (default 5; 27 cases each)
  --haystack s|m|l            filler per history: ~5k, ~24k or ~115k tokens (default m)
  --seed N                    which generated world (default 1)
  --only TEXT                 keep cases whose id, family or skill contains TEXT
  --variants                  also ask every case in its other wordings
  --seeds N                   and, for ungrouped cases, with N distractor sets

which systems
  --logos-only                logos and nothing else
  --no-logos                  the baselines and comparison systems, without logos
  --vector-rag MODEL          add top-k embedding retrieval using MODEL on the local runtime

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
		bare    = hasFlag(args, "--logos-only")
		noLogos = hasFlag(args, "--no-logos")
		dump    = hasFlag(args, "--dump")
	)
	if bare && noLogos {
		return fmt.Errorf("--logos-only and --no-logos leave nothing to run")
	}

	suite, err := selectSuite(args)
	if err != nil {
		return err
	}
	describe(suite, args)

	// The first system is the one every comparison in the report is against.
	var systems []eval.Adapter
	if !noLogos {
		logos, err := adapters.NewLogosCLI()
		if err != nil {
			return err
		}
		defer logos.Close()
		systems = append(systems, logos)
	}
	if !bare {
		systems = append(systems, &adapters.StaticFile{}, &adapters.Recency{}, &adapters.Dump{}, adapters.None{})
		if model := flagStr(args, "--vector-rag", ""); model != "" {
			found := provider.Resolve()
			if len(found) == 0 {
				return fmt.Errorf("--vector-rag: no model runtime answered (start Ollama or LM Studio, or set LOGOS_RUNTIME)")
			}
			systems = append(systems, adapters.NewVectorRAG(found[0].Provider, model, 8))
		}
		for _, ext := range adapters.Discover() {
			systems = append(systems, ext)
		}
	}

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
		sys.Close()
	}

	fmt.Print(eval.Report(results, verbose))
	return nil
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
