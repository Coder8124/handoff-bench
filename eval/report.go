package eval

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Coder8124/logos-bench/text"
)

// A Result is one adapter's full run.
type Result struct {
	Adapter string
	Scores  []Score
}

// Report renders the comparison.
//
// Fidelity leads because it is the number that cannot be gamed by returning
// more: it rises only when the required facts arrive and the wrong ones stay
// out. Density sits beside it for the opposite reason — a system can buy recall
// with tokens, and the column shows the price.
func Report(results []Result, verbose bool) string {
	var b strings.Builder

	// With variants in the run, every table down to the predictions is still
	// the suite as written, so its numbers stay comparable with runs that had
	// none; the variants get their own section after it.
	all, varied := results, hasVariants(results)
	if varied {
		results = asWritten(results)
		b.WriteString("\n(the tables down to the predictions are the scenarios as written; variants follow)\n")
	}

	tiers := distinct(results, func(s Score) string { return s.Tier })
	if len(tiers) == 1 {
		b.WriteString(tables(results, ""))
	} else {
		// Core first: it is the number every earlier run reported.
		sort.Slice(tiers, func(i, j int) bool { return tiers[i] == TierCore })
		for _, t := range tiers {
			sub := byTier(results, t)
			b.WriteString(tables(sub, fmt.Sprintf(" · %s (%d)", t, len(sub[0].Scores))))
		}
	}

	b.WriteString(depth(results))

	// ---- the predictions we got wrong ------------------------------------
	b.WriteString(surprises(results))

	if varied {
		b.WriteString(stability(all))
	}
	if verbose {
		b.WriteString(detail(all))
	}
	return b.String()
}

// tables renders the overall, family and skill tables for one slice of the
// run, and the comparison against the system under test.
func tables(results []Result, label string) string {
	var b strings.Builder
	head := func(title string) {
		t := "── " + title + label + " "
		b.WriteString("\n" + t + strings.Repeat("─", max(3, 75-len([]rune(t)))) + "\n\n")
	}

	head("overall")
	b.WriteString(fmt.Sprintf("%-18s %7s %13s %8s %8s %8s %8s %8s %8s\n",
		"system", "pass", "95% CI", "fidelity", "recall", "leak", "signal", "tokens", "dens/1k"))
	clustersN := 0
	for _, r := range results {
		a := Roll(r.Scores, func(Score) string { return "all" })
		if len(a) == 0 {
			continue
		}
		o := a[0]
		lo, hi, n := PassCI(r.Scores)
		clustersN = n
		b.WriteString(fmt.Sprintf("%-18s %6.1f%% %13s %7.1f%% %7.1f%% %7.1f%% %7.1f%% %8d %8.1f\n",
			r.Adapter, o.PassRate*100, fmt.Sprintf("%.0f–%.0f%%", lo*100, hi*100),
			o.Fidelity*100, o.Recall*100, o.Leakage*100, o.Signal*100, o.Tokens, o.Density))
	}
	b.WriteString("\npass = met every bar the scenario set, including its signal labels.\n")
	b.WriteString("fidelity = recall × (1 − leakage). leak and signal are averaged only over\n")
	b.WriteString("the cases that test them. tokens is the mean response size; dens/1k is\n")
	b.WriteString("required facts carried per 1000 tokens — the cost of that recall.\n")
	b.WriteString(fmt.Sprintf("95%% CI resamples the %d independent units (a shared history, or a case\n", clustersN))
	b.WriteString("with its variants), not questions, because questions about one history fail together.\n")
	if clustersN < 10 {
		b.WriteString("fewer than ten units: the interval is rough — raise --groups to tighten it.\n")
	}

	if len(results) > 1 {
		head("against " + results[0].Adapter)
		b.WriteString(fmt.Sprintf("%-18s %8s %15s %7s %8s %8s\n", "system", "Δpass", "95% CI", "only it", "only ref", "p"))
		for _, r := range results[1:] {
			c := Compare(results[0].Scores, r.Scores)
			b.WriteString(fmt.Sprintf("%-18s %+7.1f%% %15s %7d %8d %8.3g\n", r.Adapter, c.Delta*100,
				fmt.Sprintf("%+.0f to %+.0f%%", c.Lo*100, c.Hi*100), c.OnlyB, c.OnlyA, c.P))
		}
		b.WriteString("\nΔpass is that system minus " + results[0].Adapter + " (ref) on the same questions; an interval\n")
		b.WriteString("that spans zero is not a difference. p is McNemar's exact test on the questions\n")
		b.WriteString("only one of them passed — it assumes independence, so read it beside the interval.\n")
	}

	// ---- by family -------------------------------------------------------
	families := distinct(results, func(s Score) string { return s.Family })
	head("pass rate by family")
	b.WriteString(fmt.Sprintf("%-18s", "system"))
	for _, f := range families {
		b.WriteString(fmt.Sprintf(" %14s", f))
	}
	b.WriteString("\n")
	for _, r := range results {
		byFam := map[string]Aggregate{}
		for _, a := range Roll(r.Scores, func(s Score) string { return s.Family }) {
			byFam[a.Group] = a
		}
		b.WriteString(fmt.Sprintf("%-18s", r.Adapter))
		for _, f := range families {
			if a, ok := byFam[f]; ok {
				b.WriteString(fmt.Sprintf(" %13.0f%%", a.PassRate*100))
			} else {
				b.WriteString(fmt.Sprintf(" %14s", "—"))
			}
		}
		b.WriteString("\n")
	}

	// ---- by skill --------------------------------------------------------
	head("pass rate by skill")
	skills := distinct(results, func(s Score) string { return s.Skill })
	b.WriteString(fmt.Sprintf("%-22s %4s", "skill", "n"))
	for _, r := range results {
		b.WriteString(fmt.Sprintf(" %11s", clip(r.Adapter, 11)))
	}
	b.WriteString("\n")
	for _, sk := range skills {
		n := 0
		if len(results) > 0 {
			for _, s := range results[0].Scores {
				if s.Skill == sk {
					n++
				}
			}
		}
		b.WriteString(fmt.Sprintf("%-22s %4d", clip(sk, 22), n))
		for _, r := range results {
			var hit, n float64
			for _, s := range r.Scores {
				if s.Skill == sk {
					if s.Pass() {
						hit++
					}
					n++
				}
			}
			if n == 0 {
				b.WriteString(fmt.Sprintf(" %11s", "—"))
				continue
			}
			b.WriteString(fmt.Sprintf(" %10.0f%%", hit/n*100))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// byTier keeps one tier's scores.
func byTier(results []Result, tier string) []Result {
	out := make([]Result, 0, len(results))
	for _, r := range results {
		kept := Result{Adapter: r.Adapter}
		for _, s := range r.Scores {
			if s.Tier == tier {
				kept.Scores = append(kept.Scores, s)
			}
		}
		out = append(out, kept)
	}
	return out
}

// surprises compares each scenario's recorded expectation against what the
// first-listed system actually did.
//
// This is the part of the report that keeps the suite honest over time. A case
// labelled a weakness that starts passing is progress; a case labelled a
// strength that starts failing is a regression the averages would otherwise
// absorb. Either way the label is now wrong and somebody has to look.
func surprises(results []Result) string {
	if len(results) == 0 {
		return ""
	}
	// The labels are logos's expected outcomes; against any other system
	// they predict nothing.
	subject := results[0]
	if subject.Adapter != "logos" {
		return ""
	}

	// Hand-written cases are named one by one. Generated ones are summarised
	// per skill: a hundred lines saying the same template failed is one
	// finding, and it is the skill that is wrong, not the case.
	var better, worse []string
	type tally struct{ better, worse, n int }
	gen := map[string]*tally{}
	var genSkills []string
	for _, s := range subject.Scores {
		if s.Tier == TierExtended {
			t := gen[s.Skill]
			if t == nil {
				t = &tally{}
				gen[s.Skill] = t
				genSkills = append(genSkills, s.Skill)
			}
			t.n++
			switch {
			case s.Known == KnownWeakness && s.Pass():
				t.better++
			case s.Known == KnownStrength && !s.Pass():
				t.worse++
			}
			continue
		}
		switch {
		case s.Known == KnownWeakness && s.Pass():
			better = append(better, fmt.Sprintf("  %-34s marked a weakness, %s", s.Scenario, why(s)))
		case s.Known == KnownStrength && !s.Pass():
			worse = append(worse, fmt.Sprintf("  %-34s marked a strength, %s", s.Scenario, why(s)))
		}
	}
	sort.Strings(genSkills)
	for _, sk := range genSkills {
		t := gen[sk]
		if t.worse > 0 {
			worse = append(worse, fmt.Sprintf("  %-34s %d of %d generated cases (a strength)", "extended · "+sk, t.worse, t.n))
		}
		if t.better > 0 {
			better = append(better, fmt.Sprintf("  %-34s %d of %d generated cases (a weakness)", "extended · "+sk, t.better, t.n))
		}
	}
	if len(better) == 0 && len(worse) == 0 {
		return "\n── predictions ───────────────────────────────────────────────────────────\n\n" +
			fmt.Sprintf("  every case in the suite behaved as %s's labels predicted.\n", subject.Adapter)
	}

	var b strings.Builder
	b.WriteString("\n── predictions that were wrong ───────────────────────────────────────────\n\n")
	if len(worse) > 0 {
		b.WriteString("expected to pass, did not:\n")
		b.WriteString(strings.Join(worse, "\n") + "\n")
	}
	if len(better) > 0 {
		if len(worse) > 0 {
			b.WriteString("\n")
		}
		b.WriteString("expected to fail, passed:\n")
		b.WriteString(strings.Join(better, "\n") + "\n")
	}
	return b.String()
}

// why says which bar a scenario cleared or missed, so the line is actionable
// without reopening the suite.
func why(s Score) string {
	parts := []string{fmt.Sprintf("fidelity %.0f%%", s.Fidelity()*100)}
	if s.SignalTotal > 0 {
		parts = append(parts, fmt.Sprintf("signal %.0f%%", s.Signal()*100))
	}
	if s.Err != nil {
		parts = append(parts, "error")
	}
	return strings.Join(parts, ", ")
}

func detail(results []Result) string {
	var b strings.Builder
	b.WriteString("\n── per scenario ──────────────────────────────────────────────────────────\n")
	for _, r := range results {
		b.WriteString("\n" + r.Adapter + "\n")
		for _, s := range r.Scores {
			flag := " "
			if s.Over() {
				flag = "!"
			}
			b.WriteString(fmt.Sprintf("  %s %-34s fid %3.0f%%  %d/%d carried  %5d tok\n",
				flag, s.Scenario, s.Fidelity()*100, s.CarryHit, s.CarryTotal, s.Tokens))
			if s.Axis != "" {
				b.WriteString("      " + s.Axis + ": " + s.Variant + "\n")
			}
			if len(s.Missed) > 0 {
				b.WriteString("      missed:  " + strings.Join(s.Missed, "; ") + "\n")
			}
			if len(s.Leaked) > 0 {
				b.WriteString("      leaked:  " + strings.Join(s.Leaked, "; ") + "\n")
			}
			if len(s.Unsignalled) > 0 {
				b.WriteString("      no signal: " + strings.Join(s.Unsignalled, "; ") + "\n")
			}
			if s.Err != nil {
				b.WriteString("      error:   " + s.Err.Error() + "\n")
			}
		}
	}
	return b.String()
}

func distinct(results []Result, key func(Score) string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range results {
		for _, s := range r.Scores {
			if k := key(s); !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}

func clip(s string, n int) string {
	return text.Ellipsize(s, n)
}

// Composition summarises what the suite contains, so a reader can see the
// balance of strengths to weaknesses before reading any score.
func Composition(suite []Scenario) string {
	byFamily := map[string]int{}
	byKnown := map[Known]int{}
	byTier := map[string]int{}
	for _, s := range suite {
		byFamily[s.Family]++
		byKnown[s.Known]++
		if s.Tier == "" {
			byTier[TierCore]++
		} else {
			byTier[s.Tier]++
		}
	}
	fams := make([]string, 0, len(byFamily))
	for f := range byFamily {
		fams = append(fams, f)
	}
	sort.Strings(fams)

	var parts []string
	for _, f := range fams {
		parts = append(parts, fmt.Sprintf("%s %d", f, byFamily[f]))
	}
	tiers := ""
	if byTier[TierExtended] > 0 {
		tiers = fmt.Sprintf(" · %d core, %d extended", byTier[TierCore], byTier[TierExtended])
	}
	return fmt.Sprintf("%d scenarios (%s)%s · %d expected strengths, %d known weaknesses",
		len(suite), strings.Join(parts, ", "), tiers, byKnown[KnownStrength], byKnown[KnownWeakness])
}
