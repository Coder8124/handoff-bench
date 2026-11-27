package eval

import (
	"fmt"
	"strings"
)

// Recall by handoff depth.
//
// The chain case labels each fact with how many handoffs back it was recorded
// (DepthLabel). Pass rate hides the shape that matters here: a system that
// surfaces only the latest checkpoint carries depth 1 every time and nothing
// older, and its recall falls off a cliff at depth 2. A system that keeps the
// whole record holds flat. The table is that curve.

// depthOf reads the depth off a label, or 0 for a label that has none.
func depthOf(label string) int {
	var d int
	if _, err := fmt.Sscanf(label, "depth %d:", &d); err != nil {
		return 0
	}
	return d
}

// depth renders recall per handoff depth, or nothing when no case in the run
// labels depth.
func depth(results []Result) string {
	maxD := 0
	for _, r := range results {
		for _, s := range r.Scores {
			for _, l := range append(append([]string{}, s.Carried...), s.Missed...) {
				maxD = max(maxD, depthOf(l))
			}
		}
	}
	if maxD == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n── recall by handoff depth ───────────────────────────────────────────────\n\n")
	b.WriteString(fmt.Sprintf("%-18s", "system"))
	for d := 1; d <= maxD; d++ {
		b.WriteString(fmt.Sprintf(" %8s", fmt.Sprintf("depth %d", d)))
	}
	b.WriteString("\n")
	for _, r := range results {
		hit, n := make([]int, maxD+1), make([]int, maxD+1)
		for _, s := range r.Scores {
			for _, l := range s.Carried {
				if d := depthOf(l); d > 0 {
					hit[d]++
					n[d]++
				}
			}
			for _, l := range s.Missed {
				if d := depthOf(l); d > 0 {
					n[d]++
				}
			}
		}
		b.WriteString(fmt.Sprintf("%-18s", r.Adapter))
		for d := 1; d <= maxD; d++ {
			if n[d] == 0 {
				b.WriteString(fmt.Sprintf(" %8s", "—"))
				continue
			}
			b.WriteString(fmt.Sprintf(" %7.0f%%", float64(hit[d])/float64(n[d])*100))
		}
		b.WriteString("\n")
	}
	b.WriteString("\ndepth d = a fact recorded d handoffs before the question, in a chain where\n")
	b.WriteString("each checkpoint passes on only its own dead end. Recall that falls with depth\n")
	b.WriteString("is a system that hands over the last checkpoint and not the record behind it.\n")
	return b.String()
}
