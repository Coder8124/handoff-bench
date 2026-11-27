package eval

import (
	"math"
	"math/rand"
	"sort"
)

// Uncertainty.
//
// A pass rate over a few hundred questions is a sample, and two systems a few
// points apart may be tied. The questions are not independent either: every
// question in a generated group is asked of the same history, and every
// variant of a core case of the same case, so a system that misreads one
// history misses several questions together. Treating them as independent
// would make every interval look narrower than it is.
//
// So intervals resample clusters — a history, or a case with its variants —
// not questions, and comparisons pair two systems on the same questions. The
// bootstrap is seeded, so the same scores always print the same interval.

const bootReps = 2000

// cluster is the unit that is independent of every other.
func cluster(s Score) string {
	if s.Group != "" {
		return s.Group
	}
	if s.Base != "" {
		return s.Base
	}
	return s.Scenario
}

func clusters(scores []Score) ([]string, map[string][]Score) {
	by := map[string][]Score{}
	var keys []string
	for _, s := range scores {
		k := cluster(s)
		if _, ok := by[k]; !ok {
			keys = append(keys, k)
		}
		by[k] = append(by[k], s)
	}
	sort.Strings(keys)
	return keys, by
}

// PassCI is a 95% cluster-bootstrap interval on the pass rate, and how many
// clusters it rests on. Fewer than about ten and the interval is rough.
func PassCI(scores []Score) (lo, hi float64, n int) {
	keys, by := clusters(scores)
	if len(keys) == 0 {
		return 0, 0, 0
	}
	pass := make([]float64, len(keys))
	size := make([]float64, len(keys))
	for i, k := range keys {
		for _, s := range by[k] {
			if s.Pass() {
				pass[i]++
			}
			size[i]++
		}
	}
	lo, hi = rateCI(pass, size)
	return lo, hi, len(keys)
}

// rateCI is a 95% bootstrap interval on sum(hit)/sum(size), resampling the
// clusters the two slices index.
func rateCI(hit, size []float64) (lo, hi float64) {
	rng := rand.New(rand.NewSource(1))
	stats := make([]float64, bootReps)
	for r := range stats {
		var p, n float64
		for range hit {
			j := rng.Intn(len(hit))
			p += hit[j]
			n += size[j]
		}
		stats[r] = p / n
	}
	return percentiles(stats)
}

// A Paired comparison of one system against another on the same questions.
type Paired struct {
	Delta, Lo, Hi float64 // pass-rate difference, b minus a, with a 95% interval
	OnlyA, OnlyB  int     // questions only one of the two passed
	P             float64 // exact McNemar p on those, which assumes independence
}

// Compare pairs b against a by scenario id. Questions only one ran are left
// out.
func Compare(a, b []Score) Paired {
	bOf := map[string]Score{}
	for _, s := range b {
		bOf[s.Scenario] = s
	}
	type pair struct{ a, b float64 }
	by := map[string][]pair{}
	var keys []string
	var out Paired
	for _, sa := range a {
		sb, ok := bOf[sa.Scenario]
		if !ok {
			continue
		}
		pa, pb := boolf(sa.Pass()), boolf(sb.Pass())
		switch {
		case pa > pb:
			out.OnlyA++
		case pb > pa:
			out.OnlyB++
		}
		k := cluster(sa)
		if _, seen := by[k]; !seen {
			keys = append(keys, k)
		}
		by[k] = append(by[k], pair{pa, pb})
	}
	if len(keys) == 0 {
		return out
	}
	sort.Strings(keys)
	diff := make([]float64, len(keys))
	size := make([]float64, len(keys))
	var total, n float64
	for i, k := range keys {
		for _, p := range by[k] {
			diff[i] += p.b - p.a
			size[i]++
		}
		total += diff[i]
		n += size[i]
	}
	out.Delta = total / n

	rng := rand.New(rand.NewSource(2))
	stats := make([]float64, bootReps)
	for r := range stats {
		var d, m float64
		for range keys {
			j := rng.Intn(len(keys))
			d += diff[j]
			m += size[j]
		}
		stats[r] = d / m
	}
	out.Lo, out.Hi = percentiles(stats)
	out.P = mcnemar(out.OnlyA, out.OnlyB)
	return out
}

func boolf(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func percentiles(xs []float64) (lo, hi float64) {
	sort.Float64s(xs)
	return xs[int(0.025*float64(len(xs)))], xs[int(0.975*float64(len(xs)))-1]
}

// mcnemar is the exact two-sided test on discordant pairs: under no
// difference, which of the two passed is a fair coin.
func mcnemar(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1
	}
	k := b
	if c < k {
		k = c
	}
	var p float64
	for i := 0; i <= k; i++ {
		p += math.Exp(lchoose(n, i) - float64(n)*math.Ln2)
	}
	return math.Min(1, 2*p)
}

func lchoose(n, k int) float64 {
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}
