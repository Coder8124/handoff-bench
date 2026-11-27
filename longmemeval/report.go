package longmemeval

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Wilson is the 95% Wilson score interval for k of n. Each LongMemEval
// question has a haystack of its own, so questions are independent and a
// binomial interval is the honest one — unlike the generated tier, which
// shares histories and needs a cluster bootstrap.
func Wilson(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 0
	}
	const z = 1.959964
	p, nf := float64(k)/float64(n), float64(n)
	d := 1 + z*z/nf
	c := (p + z*z/(2*nf)) / d
	h := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / d
	return c - h, c + h
}

// order is the paper's row order; anything else follows alphabetically.
var order = []string{"single-session-user", "single-session-assistant", "single-session-preference",
	"multi-session", "knowledge-update", "temporal-reasoning", "abstention"}

type row struct {
	n, correct, judged   int
	recN, recAll, recAny int
	retrieved, ctxChars  int
}

// Report renders a table from whatever stages have finished: retrieval
// recall needs only the retrieve stage, accuracy needs the judge.
func Report(qs []Question, ret map[string]Retrieved, ans map[string]Answered, jud map[string]Judged) string {
	rows := map[string]*row{}
	var all row
	var secs []float64
	reader, judge, logos := "", "", ""
	for _, q := range qs {
		cat := Category(q.ID, q.Type)
		r := rows[cat]
		if r == nil {
			r = &row{}
			rows[cat] = r
		}
		for _, x := range []*row{r, &all} {
			x.n++
		}
		if rt, ok := ret[q.ID]; ok {
			logos = rt.Logos
			secs = append(secs, rt.WriteSecs+rt.ReadSecs)
			for _, x := range []*row{r, &all} {
				x.retrieved++
				x.ctxChars += len(rt.Context)
				if !q.Abstention() {
					x.recN++
					if rt.RecallAll {
						x.recAll++
					}
					if rt.RecallAny {
						x.recAny++
					}
				}
			}
		}
		if a, ok := ans[q.ID]; ok {
			reader = a.Reader
		}
		if j, ok := jud[q.ID]; ok {
			judge = j.Judge
			for _, x := range []*row{r, &all} {
				x.judged++
				if j.Correct {
					x.correct++
				}
			}
		}
	}

	var cats []string
	seen := map[string]bool{}
	for _, c := range order {
		if rows[c] != nil {
			cats, seen[c] = append(cats, c), true
		}
	}
	var rest []string
	for c := range rows {
		if !seen[c] {
			rest = append(rest, c)
		}
	}
	sort.Strings(rest)
	cats = append(cats, rest...)

	pct := func(k, n int) string {
		if n == 0 {
			return "—"
		}
		return fmt.Sprintf("%.1f%%", 100*float64(k)/float64(n))
	}
	ci := func(k, n int) string {
		if n == 0 {
			return ""
		}
		lo, hi := Wilson(k, n)
		return fmt.Sprintf("%.0f–%.0f", 100*lo, 100*hi)
	}

	var b strings.Builder
	b.WriteString("\n── LongMemEval-S, through the logos CLI ──────────────────────────────────\n\n")
	if logos != "" {
		fmt.Fprintf(&b, "  logos   %s\n", logos)
	}
	if reader != "" {
		fmt.Fprintf(&b, "  reader  %s\n", reader)
	}
	if judge != "" {
		fmt.Fprintf(&b, "  judge   %s\n", judge)
	}
	fmt.Fprintf(&b, "\n%-26s %4s  %8s %8s  %10s %10s  %8s\n", "question type", "n", "accuracy", "95% CI", "recall-all", "recall-any", "ctx tok")
	line := func(name string, r *row) {
		tok := "—"
		if r.retrieved > 0 {
			// About four characters to a token of English.
			tok = fmt.Sprintf("%.1fk", float64(r.ctxChars)/4/float64(r.retrieved)/1000)
		}
		acc := pct(r.correct, r.judged)
		if r.judged > 0 && r.judged < r.n {
			acc += "*"
		}
		fmt.Fprintf(&b, "%-26s %4d  %8s %8s  %10s %10s  %8s\n", name, r.n, acc, ci(r.correct, r.judged),
			pct(r.recAll, r.recN), pct(r.recAny, r.recN), tok)
	}
	var sum float64
	var counted int
	for _, c := range cats {
		line(c, rows[c])
		if rows[c].judged > 0 {
			sum += float64(rows[c].correct) / float64(rows[c].judged)
			counted++
		}
	}
	b.WriteString(strings.Repeat("─", 84) + "\n")
	line("overall", &all)
	if counted > 0 {
		fmt.Fprintf(&b, "%-26s %4s  %7.1f%%\n", "task-averaged", "", 100*sum/float64(counted))
	}

	b.WriteString("\nrecall-all  every evidence session is in what logos returned; recall-any  at least one.\n")
	b.WriteString("            Both measure logos alone — no reader, no judge — and leave out abstention.\n")
	if all.judged < all.n {
		fmt.Fprintf(&b, "* judged %d of %d so far.\n", all.judged, all.n)
	}
	if len(secs) > 0 {
		sort.Float64s(secs)
		fmt.Fprintf(&b, "retrieval   median %.1fs per question (write the haystack, index, context)\n", secs[len(secs)/2])
	}
	return b.String()
}
