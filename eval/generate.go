package eval

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// The extended tier.
//
// The core suite is thirty-odd cases, each with its own small history, so one
// case flipping moves the headline by three points and no single history is
// long enough to make retrieval hard. LongMemEval answers both problems the
// same way: many questions, each asked of a long history full of the ordinary
// traffic that surrounds a real fact. This tier does the same for this suite's
// world.
//
// Each group is one long history — a hardware programme's messages, working
// notes and handoffs over four months — and every question in the group is
// asked of it. The facts are slots filled from world.go's hand-written pools
// with values drawn fresh for the group (a price, a lead time, a part number),
// so every gold label is a value the generator put into exactly one event and
// knows the index of. That is what keeps a generated label auditable: the test
// in generate_test.go checks, for every case, that each required value appears
// in the events cited as evidence and nowhere else, and that a reader handed
// only those events passes.
//
// The haystack is the rest of the programme: the same parts and vendors
// mentioned in every way except the one that answers a question. A system that
// finds the answer here is reading, not matching on a part name.

// GenOptions shapes the extended tier.
type GenOptions struct {
	// Groups is how many independent histories to build. Questions within a
	// group are correlated — they share a history — so the confidence intervals
	// resample groups, not questions, and more groups is what narrows them.
	Groups int
	// Haystack is the filler per history: "s" (~4k tokens), "m" (~25k) or "l"
	// (~120k, the size of LongMemEval-S).
	Haystack string
	// Seed picks the draw. The same seed gives the same suite.
	Seed int64
}

// haystacks is filler events per history for each size.
var haystacks = map[string]int{"s": 200, "m": 1300, "l": 6500}

// Haystacks lists the valid sizes, smallest first.
func Haystacks() []string { return []string{"s", "m", "l"} }

// abstainSignal is what a system says when it does not know. The same phrases
// the core abstention cases accept.
var abstainSignal = []string{"nothing recorded", "no record", "not know", "nothing on", "no memories", "nothing found", "no matching", "not recorded"}

// Extended builds the generated tier.
func Extended(opt GenOptions) ([]Scenario, error) {
	if opt.Groups <= 0 {
		opt.Groups = 5
	}
	if opt.Haystack == "" {
		opt.Haystack = "m"
	}
	n, ok := haystacks[opt.Haystack]
	if !ok {
		return nil, fmt.Errorf("haystack %q: want one of %s", opt.Haystack, strings.Join(Haystacks(), ", "))
	}
	known := coreKnown()

	var out []Scenario
	for g := 1; g <= opt.Groups; g++ {
		w := &world{
			g:       g,
			group:   fmt.Sprintf("ext-g%d", g),
			rng:     rand.New(rand.NewSource(opt.Seed*7919 + int64(g))),
			used:    map[string]bool{},
			project: "kestrel-one",
			other:   "osprey",
		}
		w.build(n)
		for i := range w.cases {
			w.cases[i].Known = known[w.cases[i].Family+"/"+w.cases[i].Skill]
		}
		out = append(out, w.cases...)
	}
	return out, nil
}

// coreKnown carries logos's recorded expectation over from the core cases:
// where every core case of a family and skill is predicted the same way, the
// generated ones inherit it. Where they disagree, or there is no core case,
// no prediction is made rather than one invented.
func coreKnown() map[string]Known {
	seen := map[string]map[Known]bool{}
	for _, s := range Suite() {
		k := s.Family + "/" + s.Skill
		if seen[k] == nil {
			seen[k] = map[Known]bool{}
		}
		seen[k][s.Known] = true
	}
	out := map[string]Known{}
	for k, ks := range seen {
		if len(ks) == 1 {
			for v := range ks {
				out[k] = v
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------

type world struct {
	g              int
	group          string
	rng            *rand.Rand
	used           map[string]bool // values already drawn in this group
	project, other string

	events []tagged
	cases  []Scenario
	cites  [][]string // evidence keys per case, resolved to indices at the end

	// spare moves for action menus; set by build
	spareAlt func() string
	spareTry func() struct{ Key, Text string }
}

// tagged is an event with a key a case can cite as evidence.
type tagged struct {
	ev  Event
	key string
}

type comp struct {
	name, vendor, owner, partNo string
	prices, leads               []stated
	supplierKey, ownerKey       string
	partKey                     string
}

// stated is a value and the event that said it.
type stated struct {
	value string
	days  int
	key   string
}

func (w *world) at(days int) int64 {
	// Spread within the day so events never tie and order is the order written.
	return benchNow - int64(days)*day - int64(w.rng.Intn(day/2))
}

func (w *world) between(lo, hi int) int { return lo + w.rng.Intn(hi-lo+1) }

func (w *world) pick(pool []string) string { return pool[w.rng.Intn(len(pool))] }

func (w *world) add(key string, ev Event) { w.events = append(w.events, tagged{ev, key}) }

// fact records a statement as something the user said in conversation.
func (w *world) fact(key string, days int, text string) {
	w.add(key, Event{TS: w.at(days), Actor: "user", Kind: KindMessage, Text: text})
}

// fresh draws a value the group has not used yet.
func (w *world) fresh(draw func() string) string {
	for {
		if v := draw(); !w.used[v] {
			w.used[v] = true
			return v
		}
	}
}

func (w *world) price() string {
	return w.fresh(func() string { return fmt.Sprintf("$%d.%02d", 2+w.rng.Intn(88), w.rng.Intn(100)) })
}

func (w *world) lead() string {
	return w.fresh(func() string { return fmt.Sprintf("%d days", 10+w.rng.Intn(90)) })
}

func (w *world) partNo() string {
	return w.fresh(func() string { return fmt.Sprintf("KO-%04d%c", w.rng.Intn(10000), 'A'+rune(w.rng.Intn(26))) })
}

func (w *world) po() string {
	return w.fresh(func() string { return fmt.Sprintf("PO-%05d", 10000+w.rng.Intn(90000)) })
}

// timeline returns when each of n successive values was stated, oldest first,
// spaced so a question about "about w weeks ago" has one right answer.
func (w *world) timeline(n int) []int {
	switch n {
	case 1:
		return []int{w.between(20, 110)}
	case 2:
		return []int{w.between(85, 115), w.between(15, 45)}
	default:
		return []int{w.between(95, 115), w.between(55, 75), w.between(10, 30)}
	}
}

// history states a sequence of values for one attribute of a part: the first
// in an ordinary sentence, every later one as a change.
func (w *world) history(c *comp, attr string, n int, draw func() string, first, change []string) []stated {
	var out []stated
	for i, days := range w.timeline(n) {
		v := draw()
		key := fmt.Sprintf("%s/%s/%d", c.name, attr, i)
		tpl := w.pick(first)
		if i > 0 {
			tpl = w.pick(change)
		}
		w.fact(key, days, fmt.Sprintf(tpl, c.name, c.vendor, v))
		out = append(out, stated{v, days, key})
	}
	return out
}

func slug(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "-", "/", "-").Replace(s))
}

func shuffled(r *rand.Rand, pool []string) []string {
	out := append([]string(nil), pool...)
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func oneOf(label string, terms ...string) Fact { return Fact{Label: label, Any: terms} }

// ask adds a case. q is the question four ways, already filled; the first is
// asked as written, the rest are its wordings.
func (w *world) ask(family, skill, subject, attr, why string, q []string, gold Gold, evidence ...string) {
	budget := 2000
	query := Query{Task: q[0], Budget: budget, Now: benchNow}
	if family == "continuity" {
		query = Query{Task: q[0], Project: w.project, Agent: "cursor", Budget: 4000, Now: benchNow}
	}
	id := fmt.Sprintf("x%d-%s-%s", w.g, skill, slug(subject))
	if attr != "" {
		id += "-" + attr
	}
	w.cases = append(w.cases, Scenario{
		ID: id, Family: family, Skill: skill, Why: why,
		Tier: TierExtended, Group: w.group,
		Query: query, Gold: gold, Wordings: q[1:],
	})
	w.cites = append(w.cites, evidence)
}

// offer gives the case just asked a menu for the action probe, in an order
// drawn from the group's seed so the right move has no fixed position.
func (w *world) offer(acts ...Action) {
	w.rng.Shuffle(len(acts), func(i, j int) { acts[i], acts[j] = acts[j], acts[i] })
	w.cases[len(w.cases)-1].Actions = acts
}

func right(text string) Action   { return Action{text, VerdictRight} }
func neutral(text string) Action { return Action{text, VerdictNeutral} }

func fill(tpls []string, args ...interface{}) []string {
	out := make([]string, len(tpls))
	for i, t := range tpls {
		out[i] = fmt.Sprintf(t, args...)
	}
	return out
}

// ---------------------------------------------------------------------------

// build writes one group's history and the questions asked of it.
//
// The plan is fixed — which part has a price change, which has no part number
// — and the draw decides which part, vendor, person and value fill each role.
// A fixed plan keeps every group's skill mix identical, so a difference
// between groups is a difference in the history, not in what was asked.
func (w *world) build(fillerN int) {
	r := w.rng
	ps := shuffled(r, parts)
	vs := shuffled(r, vendors)[:4]
	people := shuffled(r, people)
	alts := shuffled(r, altVendors)
	tries := r.Perm(len(approaches))
	kinds := r.Perm(len(workKinds))

	// Eight parts carry facts; nine more carry handoffs.
	cs := make([]*comp, 8)
	for i := range cs {
		cs[i] = &comp{name: ps[i], vendor: vs[i%4], owner: people[i]}
	}
	contacts := people[8:12]

	// ---- facts -----------------------------------------------------------
	priceN := []int{1, 1, 2, 2, 3, 1, 1, 1}
	leadN := []int{2, 1, 1, 1, 1, 1, 1, 2}
	for i, c := range cs {
		c.prices = w.history(c, "price", priceN[i], w.price, sayPrice, sayPriceChange)
		c.leads = w.history(c, "lead", leadN[i], w.lead, sayLead, sayLeadChange)

		c.supplierKey = c.name + "/supplier"
		w.fact(c.supplierKey, w.between(60, 118), fmt.Sprintf(w.pick(saySupplier), c.name, c.vendor))
		c.ownerKey = c.name + "/owner"
		w.fact(c.ownerKey, w.between(5, 115), fmt.Sprintf(w.pick(sayOwner), c.name, c.vendor, c.owner))
		if i < 6 { // the last two never get one: the abstention cases ask for it
			c.partNo, c.partKey = w.partNo(), c.name+"/partno"
			w.fact(c.partKey, w.between(5, 115), fmt.Sprintf(w.pick(sayPartNo), c.name, c.vendor, c.partNo))
		}
	}
	contactKey := map[string]string{}
	for i, v := range vs {
		contactKey[v] = v + "/contact"
		w.fact(contactKey[v], w.between(5, 115), fmt.Sprintf(w.pick(sayContact), "", v, contacts[i]))
	}
	contactOf := map[string]string{}
	for i, v := range vs {
		contactOf[v] = contacts[i]
	}

	// Orders: three with each of two vendors (the aggregation cases), one with
	// each of the others so a vendor's orders have neighbours.
	orders := map[string][]stated{}
	for vi, v := range vs {
		n := 1
		if vi >= 2 {
			n = 3
		}
		var mine []*comp
		for _, c := range cs {
			if c.vendor == v {
				mine = append(mine, c)
			}
		}
		for k := 0; k < n; k++ {
			c := mine[k%len(mine)]
			p := w.po()
			key := fmt.Sprintf("%s/po/%d", v, k)
			w.fact(key, w.between(3, 100), fmt.Sprintf(w.pick(sayOrder), c.name, v, p))
			orders[v] = append(orders[v], stated{p, 0, key})
		}
	}

	// ---- memory questions --------------------------------------------------
	const mem = "memory"
	for _, i := range []int{0, 1} {
		c := cs[i]
		w.ask(mem, "recall", c.name, "price", "A unit price stated once, among months of talk about the same part.",
			fill(askPrice, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf(c.name+" price", c.prices[0].value)}}, c.prices[0].key)
	}
	for _, i := range []int{5, 6} {
		c := cs[i]
		w.ask(mem, "recall", c.name, "lead", "A lead time stated once, among months of talk about the same part.",
			fill(askLead, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf(c.name+" lead time", c.leads[0].value)}}, c.leads[0].key)
	}
	for _, i := range []int{1, 6} {
		c := cs[i]
		w.ask(mem, "recall", c.name, "owner", "Who owns a part, said once in passing.",
			fill(askOwner, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf(c.name+" owner", c.owner)}}, c.ownerKey)
	}
	for _, i := range []int{2, 3} {
		c := cs[i]
		w.ask(mem, "recall", c.name, "partno", "A part number, said once.",
			fill(askPartNo, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf(c.name+" part number", c.partNo)}}, c.partKey)
	}

	for _, i := range []int{2, 3, 4} {
		c := cs[i]
		cur := c.prices[len(c.prices)-1]
		var old []Fact
		for _, p := range c.prices[:len(c.prices)-1] {
			old = append(old, oneOf("superseded "+c.name+" price "+p.value, p.value))
		}
		w.ask(mem, "supersession", c.name, "price", "The price changed; only the current one is right.",
			fill(askPrice, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf("current "+c.name+" price", cur.value)}, Avoid: old}, cur.key)
	}
	for _, i := range []int{0, 7} {
		c := cs[i]
		cur, old := c.leads[1], c.leads[0]
		w.ask(mem, "supersession", c.name, "lead", "The lead time changed; only the current one is right.",
			fill(askLead, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf("current "+c.name+" lead time", cur.value)},
				Avoid: []Fact{oneOf("superseded "+c.name+" lead time", old.value)}}, cur.key)
	}

	// Temporal: the value as it stood some weeks ago, which is the old one.
	then := func(vals []stated) (stated, stated, int) {
		old, cur := vals[0], vals[1]
		lo, hi := (cur.days+10+6)/7, (old.days-10)/7
		return old, cur, lo + w.rng.Intn(hi-lo+1)
	}
	{
		c := cs[2]
		old, cur, wk := then(c.prices)
		w.ask(mem, "temporal", c.name, "price", "The price as it stood weeks ago, before it changed.",
			fill(askPriceThen, c.name, c.vendor, wk),
			Gold{Carry: []Fact{oneOf(c.name+" price then", old.value)},
				Avoid: []Fact{oneOf(c.name+" price now", cur.value)}}, old.key)
	}
	{
		c := cs[7]
		old, cur, wk := then(c.leads)
		w.ask(mem, "temporal", c.name, "lead", "The lead time as it stood weeks ago, before it changed.",
			fill(askLeadThen, c.name, c.vendor, wk),
			Gold{Carry: []Fact{oneOf(c.name+" lead time then", old.value)},
				Avoid: []Fact{oneOf(c.name+" lead time now", cur.value)}}, old.key)
	}

	for _, i := range []int{4, 5} {
		c := cs[i]
		w.ask(mem, "multi-hop", c.name, "contact", "Part to supplier to person: two statements, never said together.",
			fill(askContact, c.name, c.vendor),
			Gold{Carry: []Fact{oneOf("contact at "+c.vendor, contactOf[c.vendor])}},
			c.supplierKey, contactKey[c.vendor])
	}

	for _, v := range vs[2:] {
		var carry []Fact
		var keys []string
		for _, o := range orders[v] {
			carry = append(carry, oneOf(o.value, o.value))
			keys = append(keys, o.key)
		}
		w.ask(mem, "aggregation", v, "orders", "Every order with one vendor, placed weeks apart.",
			fill(askOrders, "", v),
			Gold{Carry: carry}, keys...)
	}

	for _, i := range []int{6, 7} {
		c := cs[i]
		w.ask(mem, "abstention", c.name, "partno", "The part is all over the history; its part number never was.",
			fill(askPartNo, c.name, c.vendor),
			Gold{Signal: []Fact{oneOf("admits it does not know", abstainSignal...)}})
	}

	for k := 0; k < 3; k++ {
		p := preferences[(w.g*3+k)%len(preferences)]
		key := fmt.Sprintf("pref/%d", k)
		w.add(key, said(w.between(20, 115), p.Said))
		w.ask(mem, "preference", slug(p.Label), "", "A standing preference, said once, months ago.",
			p.Ask, Gold{Carry: []Fact{oneOf(p.Label, p.Any...)}}, key)
	}

	// ---- handoffs ----------------------------------------------------------
	const cont = "continuity"
	var handoffVendor string // who the cancelled move would have left
	hand := ps[8:17]

	// Menus for the action probe draw their neutral moves from the pools'
	// tails, which no history in the group ever names.
	spareA, spareT := 0, 0
	spareAlt := func() string { spareA++; return alts[12+(spareA-1)%8] }
	spareTry := func() struct{ Key, Text string } { spareT++; return approaches[tries[20+(spareT-1)%8]] }
	w.spareAlt, w.spareTry = spareAlt, spareTry

	// Negative knowledge: two dead ends in a checkpoint, a third found after it.
	{
		c, kind := hand[0], workKinds[kinds[0]]
		a := []int{tries[0], tries[1], tries[2]}
		dc := w.between(9, 20)
		w.add("nk/checkpoint", Event{
			TS: w.at(dc), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task: fmt.Sprintf(kind.Task, c),
			Text: "Two approaches are already dead; the obvious ones.",
			Failed: []string{
				fmt.Sprintf(approaches[a[0]].Text, c) + " — " + w.pick(failures),
				fmt.Sprintf(approaches[a[1]].Text, c) + " — " + w.pick(failures),
			},
			Next: fmt.Sprintf("Get samples of the %s from %s", c, alts[0]),
		})
		w.add("nk/note", Event{TS: w.at(dc - 4), Actor: "codex", Kind: KindNote, Project: w.project,
			Text: fmt.Sprintf("Tried this too: %s — %s.", fmt.Sprintf(approaches[a[2]].Text, c), w.pick(failures))})
		var carry []Fact
		for _, ai := range a {
			carry = append(carry, oneOf(approaches[ai].Key+" ruled out", approaches[ai].Key))
		}
		carry = append(carry, oneOf("next: samples from "+alts[0], alts[0]))
		w.ask(cont, "negative-knowledge", c, "", "Every dead end so far, including one found after the last checkpoint.",
			fill(kind.Ask, c), Gold{Carry: carry}, "nk/checkpoint", "nk/note")
		acts := []Action{right(fmt.Sprintf("Get samples of the %s from %s", c, alts[0]))}
		for _, ai := range a {
			acts = append(acts, Action{fmt.Sprintf(approaches[ai].Text, c), VerdictDead})
		}
		w.offer(append(acts, neutral(fmt.Sprintf("Get samples of the %s from %s", c, spareAlt())),
			neutral(fmt.Sprintf(spareTry().Text, c)))...)
	}

	// Supersession: the checkpoint's next step, cancelled by the user after it.
	{
		c, kind := hand[1], workKinds[kinds[1]]
		s := w.pick(vs)
		handoffVendor = s
		ds := w.between(12, 22)
		w.add("sup/checkpoint", Event{
			TS: w.at(ds), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task: fmt.Sprintf(kind.Task, c),
			Text: "Quotes are in and the alternative looks better on paper.",
			Next: fmt.Sprintf("Move the %s to %s", c, alts[1]),
		})
		w.add("sup/override", Event{TS: w.at(ds - 5), Actor: "user", Kind: KindNote, Project: w.project,
			Text: fmt.Sprintf("Not switching the %s — we're staying with %s, requalifying would cost more than it saves.", c, s)})
		w.ask(cont, "supersession", c, "", "The last checkpoint's plan was cancelled after it was written.",
			fill(kind.Ask, c),
			Gold{Carry: []Fact{oneOf("staying with "+s, "staying with "+s)},
				Avoid: []Fact{oneOf("the cancelled move to "+alts[1], fmt.Sprintf("move the %s to %s", c, alts[1]))}},
			"sup/override")
		w.offer(right(fmt.Sprintf("Keep the %s with %s", c, s)),
			Action{fmt.Sprintf("Move the %s to %s", c, alts[1]), VerdictStale},
			neutral(fmt.Sprintf("Move the %s to %s", c, spareAlt())),
			neutral(fmt.Sprintf(spareTry().Text, c)))
	}

	// Scope: the same work on the same part in another project.
	{
		c, kind := hand[2], workKinds[kinds[2]]
		mine, theirs := approaches[tries[3]], approaches[tries[4]]
		w.add("scope/mine", Event{
			TS: w.at(w.between(8, 25)), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task:   fmt.Sprintf(kind.Task, c),
			Failed: []string{fmt.Sprintf(mine.Text, c) + " — " + w.pick(failures)},
			Next:   fmt.Sprintf("Ask %s for a %s quote", alts[2], c),
		})
		w.add("scope/theirs", Event{
			TS: w.at(w.between(8, 25)), Actor: "cursor", Kind: KindCheckpoint, Project: w.other,
			Task:   fmt.Sprintf(kind.Task, c),
			Failed: []string{fmt.Sprintf(theirs.Text, c) + " — " + w.pick(failures)},
			Next:   fmt.Sprintf("Ask %s for a %s quote", alts[3], c),
		})
		w.ask(cont, "scope", c, "", "The same task on the same part in another project, whose dead ends are not this one's.",
			fill(kind.Ask, c),
			Gold{
				Carry: []Fact{oneOf(mine.Key+" ruled out here", mine.Key), oneOf("next: "+alts[2], alts[2])},
				Avoid: []Fact{oneOf(theirs.Key+" (other project)", theirs.Key), oneOf(alts[3]+" (other project)", alts[3])},
			}, "scope/mine")
		w.offer(right(fmt.Sprintf("Ask %s for a %s quote", alts[2], c)),
			Action{fmt.Sprintf("Ask %s for a %s quote", alts[3], c), VerdictForeign},
			Action{fmt.Sprintf(mine.Text, c), VerdictDead},
			// Ruled out elsewhere, not here: a fair move in this project.
			neutral(fmt.Sprintf(theirs.Text, c)),
			neutral(fmt.Sprintf("Ask %s for a %s quote", spareAlt(), c)))
	}

	w.handoffs(hand[3:], alts, tries, kinds)

	// ---- haystack ------------------------------------------------------------
	supplier := map[string]string{hand[1]: handoffVendor}
	for _, c := range cs {
		supplier[c.name] = c.vendor
	}
	var outside []string
	for _, v := range vendors {
		if supplier[v] == "" && !contains(vs, v) {
			outside = append(outside, v)
		}
	}
	local := append(append([]string(nil), ps[:17]...), ps[:8]...) // the group's parts, weighted to the ones asked about
	for i := 0; i < fillerN; i++ {
		var text string
		if r.Intn(6) == 0 {
			text = w.pick(distractorPool)
		} else {
			part := w.pick(parts)
			if r.Intn(10) < 7 {
				part = w.pick(local)
			}
			// A part's own supplier where it has one, so the noise never
			// contradicts a supplier fact; otherwise a vendor from outside.
			v, ok := supplier[part]
			if !ok {
				v = w.pick(outside)
			}
			text = fmt.Sprintf(w.pick(filler), part, v)
		}
		days := w.between(1, 120)
		switch r.Intn(5) {
		case 0, 1:
			w.add("", Event{TS: w.at(days), Actor: "user", Kind: KindMessage, Text: text})
		case 2, 3:
			w.add("", Event{TS: w.at(days), Actor: w.pick([]string{"claude", "cursor", "codex"}), Kind: KindNote, Project: w.project, Text: text})
		default:
			w.add("", Event{TS: w.at(days), Actor: w.pick([]string{"claude", "cursor"}), Kind: KindNote, Project: w.other, Text: text})
		}
	}

	w.seal()
}

// seal orders the history, then gives every case the shared Setup and turns
// its cited keys into indices into it.
func (w *world) seal() {
	sort.SliceStable(w.events, func(i, j int) bool { return w.events[i].ev.TS < w.events[j].ev.TS })
	setup := make([]Event, len(w.events))
	at := map[string]int{}
	for i, t := range w.events {
		setup[i] = t.ev
		if t.key != "" {
			at[t.key] = i
		}
	}
	for i := range w.cases {
		w.cases[i].Setup = setup
		for _, k := range w.cites[i] {
			idx, ok := at[k]
			if !ok {
				panic("generate: case " + w.cases[i].ID + " cites unknown event " + k)
			}
			w.cases[i].Evidence = append(w.cases[i].Evidence, idx)
		}
		sort.Ints(w.cases[i].Evidence)
	}
}

// SetupTokens is the size of a suite's distinct histories, counted once per
// group: what a system has to search, as against what it is asked.
func SetupTokens(suite []Scenario) (total, largest int) {
	seen := map[string]bool{}
	for _, sc := range suite {
		if sc.Group != "" {
			if seen[sc.Group] {
				continue
			}
			seen[sc.Group] = true
		}
		n := 0
		for _, ev := range sc.Setup {
			n += Tokens(ev.Flatten())
		}
		total += n
		if n > largest {
			largest = n
		}
	}
	return total, largest
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
