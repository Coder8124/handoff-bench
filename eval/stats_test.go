package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func TestMcNemarIsExact(t *testing.T) {
	for _, c := range []struct {
		b, c int
		want float64
	}{
		{0, 0, 1},
		{5, 5, 1},
		{0, 6, 2.0 / 64},    // 2 × (1/2)^6
		{1, 9, 22.0 / 1024}, // 2 × (1 + 10)/2^10
	} {
		if got := mcnemar(c.b, c.c); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("mcnemar(%d,%d) = %g, want %g", c.b, c.c, got, c.want)
		}
	}
}

func scores(group func(i int) string, pass func(i int) bool, n int) []Score {
	out := make([]Score, n)
	for i := range out {
		out[i] = Score{Scenario: fmt.Sprint("q", i), Group: group(i), CarryTotal: 1}
		if pass(i) {
			out[i].CarryHit = 1
		}
	}
	return out
}

// Questions about one history fail together, so forty questions on four
// histories must give a wider interval than forty on forty.
func TestIntervalsWidenWhenQuestionsShareAHistory(t *testing.T) {
	pass := func(i int) bool { return i%10 < 5 }
	shared := scores(func(i int) string { return fmt.Sprint("g", i/10) }, func(i int) bool { return i < 20 }, 40)
	alone := scores(func(i int) string { return fmt.Sprint("g", i) }, pass, 40)

	slo, shi, sn := PassCI(shared)
	alo, ahi, an := PassCI(alone)
	if sn != 4 || an != 40 {
		t.Fatalf("clusters %d and %d, want 4 and 40", sn, an)
	}
	if !(slo <= 0.5 && 0.5 <= shi && alo <= 0.5 && 0.5 <= ahi) {
		t.Errorf("intervals [%g,%g] and [%g,%g] miss the rate", slo, shi, alo, ahi)
	}
	if shi-slo <= ahi-alo {
		t.Errorf("shared histories gave [%g,%g], no wider than independent [%g,%g]", slo, shi, alo, ahi)
	}
}

func TestCompareCountsWhatOnlyOnePassed(t *testing.T) {
	g := func(i int) string { return fmt.Sprint("g", i) }
	a := scores(g, func(i int) bool { return i < 10 }, 40)
	b := scores(g, func(i int) bool { return i < 30 }, 40)
	c := Compare(a, b)
	if c.OnlyA != 0 || c.OnlyB != 20 || math.Abs(c.Delta-0.5) > 1e-9 {
		t.Errorf("got %+v", c)
	}
	if c.Lo <= 0 || c.P > 0.001 {
		t.Errorf("a 20–0 split should be clear of zero: %+v", c)
	}
	if same := Compare(a, a); same.Delta != 0 || same.P != 1 {
		t.Errorf("a system against itself: %+v", same)
	}
}

// The export is the dataset other people will run; it has to be complete
// and identical across machines and days.
func TestExportIsCompleteAndStable(t *testing.T) {
	suite := append(Suite(), extended(t, "s")...)
	var a, b bytes.Buffer
	if err := Export(&a, suite); err != nil {
		t.Fatal(err)
	}
	benchNow += 3 * day
	defer func() { benchNow -= 3 * day }()
	shifted := append(Suite(), extended(t, "s")...)
	if err := Export(&b, shifted); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("the export depends on the day it was made")
	}

	histories, cases := map[string]int{}, 0
	sc := bufio.NewScanner(&a)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		var line struct {
			Type, History string
			Events        []json.RawMessage
			Evidence      []int
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		switch line.Type {
		case "history":
			histories[line.History] = len(line.Events)
		case "case":
			cases++
			n, ok := histories[line.History]
			if !ok {
				t.Fatalf("a case refers to history %q before it is written", line.History)
			}
			for _, i := range line.Evidence {
				if i < 0 || i >= n {
					t.Fatalf("evidence %d outside a %d-event history", i, n)
				}
			}
		}
	}
	if cases != len(suite) {
		t.Errorf("exported %d cases of %d", cases, len(suite))
	}
}
