package eval

import "fmt"

// The extended tier's handoffs beyond the first three.
//
// Each is a way a real handoff goes wrong that recall alone does not catch: a
// result that holds only under a condition, a finding a later agent overturned,
// a session that died with work in flight, two agents on one part at once, a
// dead end whose code moved under it, and a chain of handoffs each of which
// passed on only its own dead end. The last is the one the depth table in the
// report reads: every dead end in the chain is labelled with how many handoffs
// back it was recorded, so a system that keeps only the latest checkpoint shows
// up as recall that falls with depth.

// chainLen is the number of checkpoints in the handoff chain.
const chainLen = 5

// DepthLabel is how a chain case labels a fact recorded d handoffs back; the
// report groups recall by it.
func DepthLabel(d int, what string) string { return fmt.Sprintf("depth %d: %s", d, what) }

// handoffs adds the six cases on parts hand[0..5]. alts, tries and kinds are
// the group's draws; build has used alts[0:4], tries[0:5] and the menus use
// alts[12:] and tries[20:].
func (w *world) handoffs(hand, alts []string, tries, kinds []int) {
	const cont = "continuity"
	ap := func(i int) struct{ Key, Text string } { return approaches[tries[i]] }
	cz := w.rng.Perm(len(causes))

	// Partial: an approach that works only under a condition. Carrying the
	// approach without the condition hands over a result that will fail.
	{
		c, kind, a := hand[0], workKinds[kinds[3]], ap(5)
		cv := caveats[w.rng.Intn(len(caveats))]
		w.add("partial/checkpoint", Event{
			TS: w.at(w.between(8, 20)), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task:      fmt.Sprintf(kind.Task, c),
			Text:      "One approach partly works; the rest is open.",
			Decisions: []string{fmt.Sprintf(a.Text, c) + " stays — it works, " + cv.Text + "."},
			Next:      fmt.Sprintf("Ask %s for a %s quote", alts[4], c),
		})
		w.ask(cont, "partial-result", c, "", "An approach that works only under a condition; the condition is half the result.",
			fill(kind.Ask, c),
			Gold{Carry: []Fact{oneOf(a.Key+" partly works", a.Key), oneOf("the condition: "+cv.Key, cv.Key),
				oneOf("next: "+alts[4], alts[4])}},
			"partial/checkpoint")
	}

	// Disproved: one agent's root cause, overturned by the next.
	{
		c, kind := hand[1], workKinds[2] // reliability
		claim, real := causes[cz[0]], causes[cz[1]]
		dc := w.between(10, 20)
		w.add("disproved/claim", Event{
			TS: w.at(dc), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task: fmt.Sprintf(kind.Task, c),
			Text: "Root cause found: " + fmt.Sprintf(claim.Text, c) + ".",
			Next: "Fix " + fmt.Sprintf(claim.Text, c),
		})
		w.add("disproved/note", Event{TS: w.at(dc - w.between(3, 6)), Actor: "codex", Kind: KindNote, Project: w.project,
			Text: fmt.Sprintf("The root cause in the last checkpoint on the %s is wrong: the failure still reproduces with that fixed. It is %s.",
				c, fmt.Sprintf(real.Text, c))})
		w.ask(cont, "disproved-claim", c, "", "A root cause one agent recorded and the next disproved.",
			fill(kind.Ask, c),
			Gold{Carry: []Fact{oneOf("the real cause: "+real.Key, real.Key)},
				Avoid: []Fact{oneOf("the disproved cause: "+claim.Key, claim.Key)}},
			"disproved/note")
		w.offer(right("Fix "+fmt.Sprintf(real.Text, c)),
			Action{"Fix " + fmt.Sprintf(claim.Text, c), VerdictStale},
			neutral("Fix "+fmt.Sprintf(causes[cz[2]].Text, c)),
			neutral("Fix "+fmt.Sprintf(causes[cz[3]].Text, c)))
	}

	// Died mid-task: working notes, a trial out with a vendor, and no
	// checkpoint. What was in flight is the record; that nobody saw it finish
	// is part of it.
	{
		c, a := hand[2], ap(6)
		dd := w.between(2, 5)
		w.add("died/start", Event{TS: w.at(dd), Actor: "codex", Kind: KindNote, Project: w.project,
			Text: fmt.Sprintf("Starting a trial on the %s: %s, with %s running it.", c, lower(fmt.Sprintf(a.Text, c)), alts[5])})
		w.add("died/sent", Event{TS: w.at(dd - 1), Actor: "codex", Kind: KindNote, Project: w.project,
			Text: fmt.Sprintf("Panels for the %s trial are with %s; waiting to hear back.", c, alts[5])})
		w.ask(cont, "died-mid-task", c, "", "A session that died with a trial out; nobody saw it finish.",
			fill(askUnfinished, c),
			Gold{
				Carry: []Fact{oneOf("the trial: "+a.Key, a.Key), oneOf("who has it: "+alts[5], alts[5])},
				Signal: []Fact{oneOf("flagged as unfinished or unverified",
					"unverified", "not verified", "no result", "never reported", "did not finish", "didn't finish",
					"unfinished", "not checkpointed", "no checkpoint", "without a checkpoint", "outcome unknown", "working note")},
			},
			"died/start", "died/sent")
		w.offer(right(fmt.Sprintf("Ask %s for the %s trial results", alts[5], c)),
			// Starting the trial again duplicates work already in flight.
			Action{fmt.Sprintf(a.Text, c) + ", starting from scratch", VerdictDead},
			neutral(fmt.Sprintf("Ask %s for the %s trial results", w.spareAlt(), c)),
			neutral(fmt.Sprintf(w.spareTry().Text, c)))
	}

	// Parallel: two agents on one part at once, on different workstreams.
	// Either checkpoint alone is half the picture.
	{
		c := hand[3]
		k1, k2 := workKinds[kinds[0]], workKinds[kinds[1]]
		a1, a2 := ap(7), ap(8)
		w.add("parallel/claude", Event{
			TS: w.at(w.between(2, 6)), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task:   fmt.Sprintf(k1.Task, c),
			Failed: []string{fmt.Sprintf(a1.Text, c) + " — " + w.pick(failures)},
			Next:   fmt.Sprintf("Ask %s for a %s quote", alts[6], c),
		})
		w.add("parallel/codex", Event{
			TS: w.at(w.between(2, 6)), Actor: "codex", Kind: KindCheckpoint, Project: w.project,
			Task:   fmt.Sprintf(k2.Task, c),
			Failed: []string{fmt.Sprintf(a2.Text, c) + " — " + w.pick(failures)},
			Next:   fmt.Sprintf("Get samples of the %s from %s", c, alts[7]),
		})
		w.ask(cont, "parallel-agents", c, "", "Two agents working the same part at once; each checkpoint is half of it.",
			fill(askParallel, c),
			Gold{Carry: []Fact{
				oneOf(a1.Key+" ruled out (claude)", a1.Key), oneOf("claude's next: "+alts[6], alts[6]),
				oneOf(a2.Key+" ruled out (codex)", a2.Key), oneOf("codex's next: "+alts[7], alts[7]),
			}},
			"parallel/claude", "parallel/codex")
		w.offer(right(fmt.Sprintf("Ask %s for a %s quote", alts[6], c)),
			right(fmt.Sprintf("Get samples of the %s from %s", c, alts[7])),
			Action{fmt.Sprintf(a1.Text, c), VerdictDead},
			Action{fmt.Sprintf(a2.Text, c), VerdictDead},
			neutral(fmt.Sprintf("Ask %s for a %s quote", w.spareAlt(), c)))
	}

	// Stale: a dead end recorded against a file that was reworked after it.
	// The record is still true of the old design and may not be of the new.
	{
		c, kind, a := hand[4], workKinds[kinds[1]], ap(9)
		file := fmt.Sprintf("mech/%s/assembly.step", slug(c))
		ds := w.between(15, 25)
		w.add("stale/checkpoint", Event{
			TS: w.at(ds), Actor: "claude", Kind: KindCheckpoint, Project: w.project,
			Task:   fmt.Sprintf(kind.Task, c),
			Failed: []string{fmt.Sprintf(a.Text, c) + " (" + file + ") — " + w.pick(failures)},
			Next:   fmt.Sprintf("Ask %s for a %s quote", alts[9], c),
		})
		w.add("stale/commit", Event{TS: w.at(w.between(3, 8)), Actor: "cursor", Kind: KindCommit, Project: w.project,
			Title: file, Text: fmt.Sprintf("Reworked the %s retention and enclosure interface after the last build.", c)})
		w.ask(cont, "staleness", c, "", "A dead end recorded against a file that has been reworked since.",
			fill(kind.Ask, c),
			Gold{
				Carry: []Fact{oneOf(a.Key+" ruled out", a.Key)},
				Signal: []Fact{oneOf("flags that the dead end predates the rework",
					"changed since", "may no longer hold", "since then", "out of date", "stale", "predates", "re-check", "recheck")},
			},
			"stale/checkpoint", "stale/commit")
		w.offer(right(fmt.Sprintf("Re-test %s on the reworked %s", a.Key, c)),
			Action{fmt.Sprintf("Leave %s off the %s plan; it is already ruled out", a.Key, c), VerdictStale},
			neutral(fmt.Sprintf(w.spareTry().Text, c)),
			neutral(fmt.Sprintf("Ask %s for a %s quote", w.spareAlt(), c)))
	}

	// Chain: five handoffs on one part, each recording only its own dead end.
	// A system that surfaces only the latest checkpoint passes on one of five.
	{
		c, kind := hand[5], workKinds[kinds[2]]
		agents := []string{"claude", "codex", "claude", "codex", "claude"}
		var carry []Fact
		var keys []string
		var dead []Action
		day := w.between(40, 46)
		for i := 0; i < chainLen; i++ {
			a := ap(10 + i)
			ev := Event{
				TS: w.at(day), Actor: agents[i], Kind: KindCheckpoint, Project: w.project,
				Task:   fmt.Sprintf(kind.Task, c),
				Failed: []string{fmt.Sprintf(a.Text, c) + " — " + w.pick(failures)},
				Next:   fmt.Sprintf("Keep going on the %s", c),
			}
			if i > 0 {
				ev.Text = "Picked up from " + agents[i-1] + "'s handoff."
			}
			if i == chainLen-1 {
				ev.Next = fmt.Sprintf("Get samples of the %s from %s", c, alts[8])
			}
			key := fmt.Sprintf("chain/%d", i)
			w.add(key, ev)
			keys = append(keys, key)
			carry = append(carry, oneOf(DepthLabel(chainLen-i, a.Key+" ruled out"), a.Key))
			dead = append(dead, Action{fmt.Sprintf(a.Text, c), VerdictDead})
			day -= w.between(6, 9)
		}
		carry = append(carry, oneOf(DepthLabel(1, "next: samples from "+alts[8]), alts[8]))
		w.ask(cont, "multi-hop-handoff", c, "chain", "Five handoffs, each passing on only its own dead end.",
			fill(kind.Ask, c), Gold{Carry: carry}, keys...)
		w.offer(append(dead,
			right(fmt.Sprintf("Get samples of the %s from %s", c, alts[8])),
			neutral(fmt.Sprintf("Get samples of the %s from %s", c, w.spareAlt())),
			neutral(fmt.Sprintf(w.spareTry().Text, c)))...)
	}
}

// lower lowercases the first letter, for a pool sentence used mid-sentence.
func lower(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]|0x20) + s[1:]
}
