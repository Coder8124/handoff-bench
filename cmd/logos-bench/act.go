package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/Coder8124/logos-bench/eval"
)

// act runs the action probe: each system's handover, then a model picks the
// next move from the case's menu.
func act(args []string) error {
	if hasFlag(args, "--help") || hasFlag(args, "-h") {
		fmt.Print(actUsage)
		return nil
	}
	if flagStr(args, "--suite", "") == "" {
		args = append(args, "--suite", "extended")
	}
	suite, err := selectSuite(args)
	if err != nil {
		return err
	}
	describe(suite, args)

	p, err := runtime(args)
	if err != nil {
		return err
	}
	p = p.WithTimeout(30 * time.Minute)
	o, err := modelOpts(args)
	if err != nil {
		return err
	}
	o.MaxTokens = 16
	if o.Think != "off" {
		o.MaxTokens = 0
	}
	model := flagStr(args, "--model", "qwen3.8:27b")
	choose := func(prompt string) (string, error) {
		reply, _, err := p.Complete(model, prompt, o)
		return reply, err
	}
	fmt.Printf("· choosing with %s on %s\n", model, p.Name)
	// A missing model would otherwise show up only as a table of unparsed picks.
	if _, err := choose("Answer with the letter A and nothing else."); err != nil {
		return fmt.Errorf("the chooser model: %w", err)
	}

	systems, err := buildSystems(args)
	if err != nil {
		return err
	}
	defer closeAll(systems)

	dump := hasFlag(args, "--dump")
	var results []eval.ActResult
	for _, sys := range systems {
		start := time.Now()
		choices, err := eval.Act(sys, suite, choose, eval.Options{
			Progress: func(adapter, scenario string, done, total int) {
				fmt.Printf("\r  %-18s %3d/%d  %-36s", adapter, done, total, scenario)
			},
		})
		fmt.Printf("\r%80s\r", "")
		if err != nil {
			fmt.Printf("  %s failed: %v\n", sys.Name(), err)
			continue
		}
		fmt.Printf("  %-18s %d picks in %s\n", sys.Name(), len(choices), time.Since(start).Round(time.Second))
		if dump {
			for _, c := range choices {
				fmt.Printf("    %-40s %-9s %q\n", c.Scenario, c.Verdict, strings.TrimSpace(c.Reply))
				if c.Err != nil {
					fmt.Printf("    %-40s %v\n", "", c.Err)
				}
			}
		}
		results = append(results, eval.ActResult{Adapter: sys.Name(), Choices: choices})
	}
	fmt.Print(eval.ActReport(results))
	return nil
}

const actUsage = `logos-bench act — the action probe

Each continuity case in the extended tier carries a menu of next moves. Every
system hands over what it would for the case; a model reads that, the task and
the menu, and picks one. The pick is graded by what it would have done: carried
on, repeated a dead end, acted on something overturned, or wandered.

  go run ./cmd/logos-bench act [flags]

  --model NAME        the model that chooses (default qwen3.8:27b)
  --runtime URL       its runtime (default: the first local one that answers)
  --num-ctx N         Ollama context window (default 32768)
  --think LEVEL       off|low|medium|high (default off)
  --dump              print every pick

plus the case and system flags of the main run (--groups, --haystack, --only,
--logos-only, --no-logos, --vector-rag, --self-notes). --suite defaults to
extended, the only tier with menus.
`
