// Command logos-bench runs the continuity suite against logos (via its CLI,
// pinned to 0.5.0) and whatever comparison systems are installed. See the
// top-level README for what is measured and why it lives in its own repo.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Coder8124/logos-bench/adapters"
	"github.com/Coder8124/logos-bench/eval"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) >= 1 && args[0] == "list" {
		return listScenarios(flagStr(args[1:], "--only", ""))
	}
	return runBench(args)
}

func runBench(args []string) error {
	var (
		only    = flagStr(args, "--only", "")
		verbose = hasFlag(args, "--verbose")
		bare    = hasFlag(args, "--logos-only")
		dump    = hasFlag(args, "--dump")
	)

	suite := eval.Select(eval.Suite(), only)
	if len(suite) == 0 {
		return fmt.Errorf("no scenarios match %q", only)
	}

	fmt.Printf("· %s\n", eval.Composition(suite))
	if only != "" {
		fmt.Printf("· filtered to %q\n", only)
	}

	logos, err := adapters.NewLogosCLI()
	if err != nil {
		return err
	}
	defer logos.Close()

	systems := []eval.Adapter{logos}
	if !bare {
		systems = append(systems, &adapters.StaticFile{}, &adapters.Recency{}, &adapters.Dump{}, adapters.None{})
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

func listScenarios(only string) error {
	suite := eval.Select(eval.Suite(), only)
	fmt.Printf("· %s\n\n", eval.Composition(suite))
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
