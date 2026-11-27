package eval

// The world the extended tier is generated in.
//
// Everything here is hand-written: the parts, the vendors, the people, the
// sentences a fact is said in and the questions a user asks about it. The
// generator only chooses among them and fills slots, so every gold label is a
// value the generator itself put into one event — which is what keeps a
// generated label auditable where a model-written one is not.
//
// The names are invented on purpose. A real supplier's name carries whatever a
// model already believes about it; an invented one carries nothing but what
// the history says.
//
// Nothing in a filler line or a question may contain a value the generator
// draws (a price, a day count, a part or PO number, a person). The validator
// in generate_test.go checks that over every generated history, so a sentence
// added here that breaks it fails the build rather than a case.

var parts = []string{
	"hinge detent", "temple flex cable", "battery cell", "display driver", "waveguide",
	"camera module", "microphone array", "speaker grille", "nose pad", "pogo pin connector",
	"USB-C receptacle", "IMU", "ambient light sensor", "antenna flex", "magnesium frame",
	"lens insert", "thermal pad", "haptic motor", "case lid magnet", "power management IC",
	"Wi-Fi module", "touch strip", "eye-tracking LED", "privacy indicator LED", "shielding can",
	"main logic board", "battery protection board", "temple tip", "front bezel", "charging case shell",
	"case battery", "light guide", "flash memory", "DRAM package", "heat spreader",
	"proximity sensor", "audio amplifier", "bone-conduction transducer", "button membrane", "gasket seal",
}

var vendors = []string{
	"Halvorsen Precision", "Qinghe Microsystems", "Marlow Optics", "Tessaro Components",
	"Brightwater Cells", "Okonkwo Electronics", "Lindqvist Metals", "Daejin Flex",
	"Corvane Semiconductor", "Pallas Acoustics", "Ruiyang Plastics", "Westmere Magnetics",
	"Kanto Seimitsu", "Aldane Thermal", "Sorbel Display", "Inverra Sensors",
	"Vashti Haptics", "Montclair Circuits", "Hosokawa Glass", "Ferrante Tooling",
}

// altVendors are only ever named as something tried or planned in a handoff,
// never as a current supplier, so naming one is unambiguous evidence that the
// handoff carried that line.
var altVendors = []string{
	"Beaumont Industrial", "Zhenhai Parts", "Cobalt Ridge Supply", "Elstree Fabrication",
	"Iwata Works", "Sundqvist AB", "Arcturus Micro", "Pemberton Labs", "Yarrow Electronics",
	"Quillon Metals", "Thistle Optics", "Hadley Cells", "Norvik Plastics", "Castellan Devices",
	"Rennick Flex", "Oriel Components", "Galloway Instruments", "Tanabe Kogyo", "Mirabel Source",
	"Ashgrove Assembly",
}

// people are owners on our side and account managers on theirs. Full names
// only, and no name a substring of another.
var people = []string{
	"Ines Calloway", "Dmitri Vasquez", "Hana Oyelaran", "Rafael Lindgren", "Saoirse Mbeki",
	"Tobias Arkwright", "Yuki Fenwick", "Marisol Achterberg", "Kwame Delacroix", "Ottilie Brandt",
	"Nikhil Szabo", "Freya Okafor", "Lucan Petrov", "Imogen Takahashi", "Bastian Mwangi",
	"Celeste Ivanova", "Joaquin Halloran", "Anouk Delgado", "Ewan Kowalczyk", "Priyanka Sorensen",
	"Matteo Abernathy", "Zainab Kristiansen", "Oskar Villanueva", "Thandiwe Morrow", "Ronan Esposito",
	"Leilani Haverford", "Casimir Obi", "Wilhelmina Tran", "Darius Ferreira", "Margit Okoro",
	"Ambrose Nakamura", "Solveig Mendez", "Idris Galbraith", "Ottavia Lindqvist-Rae", "Benedikt Afolabi",
	"Rosalind Chua", "Teodor Balogun", "Esme Castellanos", "Fintan Adeyemi", "Valentina Rusk",
	"Lorcan Hidalgo", "Genevieve Okeke", "Augustin Pell", "Mireille Sato",
}

// Sentences a fact is stated in. %[1]s is the part, %[2]s the vendor, %[3]s
// the value. Several per kind of fact, said by different people in different
// registers, so finding one is not a matter of matching one template.
var (
	sayPrice = []string{
		"The %[1]s is quoting at %[3]s a unit.",
		"Confirmed %[1]s unit price with %[2]s: %[3]s at volume.",
		"fyi the %[1]s comes in at %[3]s each.",
		"%[2]s sent the %[1]s quote — %[3]s per unit.",
	}
	sayPriceChange = []string{
		"%[2]s re-quoted the %[1]s: it's %[3]s a unit now.",
		"%[1]s price changed — new figure is %[3]s per unit.",
		"Heads up, the %[1]s moved to %[3]s each after the volume renegotiation.",
	}
	sayLead = []string{
		"%[2]s says the %[1]s lead time is %[3]s.",
		"Lead time on the %[1]s: %[3]s from PO.",
		"The %[1]s takes %[3]s to arrive once ordered.",
	}
	sayLeadChange = []string{
		"%[1]s lead time slipped, it is now %[3]s.",
		"Good news, %[2]s pulled the %[1]s lead time in to %[3]s.",
		"Updated %[1]s lead time from %[2]s: %[3]s.",
	}
	sayOwner = []string{
		"%[3]s owns the %[1]s from here on.",
		"Assigned the %[1]s to %[3]s.",
		"%[3]s is taking over the %[1]s.",
	}
	sayPartNo = []string{
		"The %[1]s is part number %[3]s in the BOM.",
		"Created %[3]s for the %[1]s.",
		"BOM entry for the %[1]s is %[3]s.",
	}
	saySupplier = []string{
		"We buy the %[1]s from %[2]s.",
		"%[2]s supplies the %[1]s.",
		"The %[1]s is single-sourced through %[2]s.",
	}
	sayContact = []string{
		"Our account manager at %[2]s is %[3]s.",
		"%[3]s is the person to talk to at %[2]s.",
		"%[2]s assigned %[3]s as our point of contact.",
	}
	sayOrder = []string{
		"Raised %[3]s with %[2]s for the %[1]s pilot build.",
		"%[3]s placed with %[2]s (%[1]s, EVT quantity).",
		"Sent %[2]s %[3]s for more %[1]s stock.",
	}
)

// Questions, four ways each: the first is asked as written, the rest are the
// wordings Expand runs. %[1]s is the part, %[2]s the vendor, %[3]s a number of
// weeks for the temporal questions.
var (
	askPrice = []string{
		"what is the unit price of the %[1]s?",
		"how much does the %[1]s cost per unit?",
		"what are we paying for each %[1]s?",
		"%[1]s unit cost?",
	}
	askLead = []string{
		"what is the lead time on the %[1]s?",
		"how long does the %[1]s take to arrive after ordering?",
		"how far out is the %[1]s if we order now?",
		"if we order the %[1]s today, when does it land?",
	}
	askOwner = []string{
		"who owns the %[1]s?",
		"who on our side is responsible for the %[1]s?",
		"which engineer looks after the %[1]s?",
		"who's the internal owner for the %[1]s?",
	}
	askPartNo = []string{
		"what is the part number for the %[1]s?",
		"which part number do we order the %[1]s under?",
		"what's the %[1]s PN?",
		"how is the %[1]s identified in the BOM?",
	}
	askPriceThen = []string{
		"what was the %[1]s unit price about %[3]d weeks ago?",
		"what were we paying per %[1]s roughly %[3]d weeks back?",
		"%[3]d weeks ago, what did a %[1]s cost us?",
		"what was the %[1]s quote around %[3]d weeks ago?",
	}
	askLeadThen = []string{
		"what was the %[1]s lead time about %[3]d weeks ago?",
		"roughly %[3]d weeks back, how long did the %[1]s take to arrive?",
		"%[3]d weeks ago, what lead time were we quoted on the %[1]s?",
		"what did the %[1]s lead time look like around %[3]d weeks ago?",
	}
	askContact = []string{
		"who is our contact at the company that makes the %[1]s?",
		"who do I email at the %[1]s supplier?",
		"who is the account manager for the %[1]s vendor?",
		"which person handles us at the firm supplying the %[1]s?",
	}
	askOrders = []string{
		"which purchase orders are open with %[2]s?",
		"list our POs with %[2]s",
		"what have we ordered from %[2]s?",
		"what POs do we have outstanding at %[2]s?",
	}
)

// Workstreams a handoff can be about. Task is what the checkpoint records;
// Ask is how the arriving agent asks for it, four ways.
type workKind struct {
	Task string
	Ask  []string
}

var workKinds = []workKind{
	{"cut the %s cost", []string{
		"keep cutting the %s cost", "where are we on bringing the %s cost down?",
		"resume the %s cost-down", "what's left to try on %s pricing?"}},
	{"dual-source the %s", []string{
		"carry on dual-sourcing the %s", "where did the search for another %s vendor get to?",
		"resume finding a backup %s supplier", "what's next on a backup supplier for the %s?"}},
	{"fix the %s reliability failures", []string{
		"continue the %s reliability work", "where are we on the %s failures?",
		"resume fixing the %s field failures", "what's been tried on %s reliability?"}},
	{"shrink the %s footprint", []string{
		"keep shrinking the %s", "where are we on making the %s smaller?",
		"resume the %s size reduction", "what's left to try on %s footprint?"}},
}

// approaches are things an agent tried. Key is the phrase that identifies it
// in a gold label and appears nowhere else in a history; %s is the part.
var approaches = []struct{ Key, Text string }{
	{"metal injection moulding", "Moving the %s to metal injection moulding"},
	{"glass-filled nylon", "Switching the %s to glass-filled nylon"},
	{"laser direct structuring", "Laser direct structuring for the %s traces"},
	{"ultrasonic welding", "Ultrasonic welding the %s instead of screws"},
	{"two-shot moulding", "Two-shot moulding the %s housing"},
	{"zinc die casting", "Zinc die casting the %s bracket"},
	{"conformal coating", "Conformal coating over the %s"},
	{"potting compound", "Filling the %s cavity with potting compound"},
	{"spring-finger contacts", "Replacing the %s solder joints with spring-finger contacts"},
	{"pressure-sensitive adhesive", "Holding the %s with pressure-sensitive adhesive"},
	{"anisotropic conductive film", "Bonding the %s with anisotropic conductive film"},
	{"insert moulding", "Insert moulding the %s into the frame"},
	{"photochemical etching", "Photochemical etching the %s instead of stamping"},
	{"from billet", "Machining the %s from billet"},
	{"stamped stainless", "Stamped stainless for the %s"},
	{"liquid silicone rubber", "Liquid silicone rubber for the %s"},
	{"pyrolytic graphite sheet", "A pyrolytic graphite sheet behind the %s"},
	{"vapour chamber", "Adding a vapour chamber under the %s"},
	{"flip-chip packaging", "Flip-chip packaging for the %s"},
	{"chip-on-board", "Chip-on-board for the %s"},
	{"rigid-flex stackup", "Merging the %s into a rigid-flex stackup"},
	{"panelised depaneling", "Panelised depaneling for the %s run"},
	{"nano-coating", "Hydrophobic nano-coating on the %s"},
	{"heat staking", "Heat staking the %s in place"},
	{"overmoulded strain relief", "An overmoulded strain relief on the %s"},
	{"thinner gauge steel", "Dropping the %s to a thinner gauge steel"},
	{"consignment stock", "Consignment stock for the %s at the factory"},
	{"cheaper reference layout", "Redesigning the %s around a cheaper reference layout"},
}

// failures say why an approach was dropped. No numbers, so none can collide
// with a value.
var failures = []string{
	"cracked in thermal cycling",
	"added more assembly time than it saved",
	"the vendor would not commit below their minimum order",
	"failed salt-spray",
	"the audio team vetoed it",
	"the tolerance stack-up would not close",
	"the certification lab said it means a full re-test",
	"yield on the pilot line collapsed",
	"it moved the centre of mass forward and the fit testers hated it",
	"the tooling change alone wiped out the saving",
}

// preferences are standing things the user said once. Hand-written whole: the
// statement, the question, the wordings and the label, because a preference
// is not a slot to fill.
var preferences = []struct {
	Said  string
	Ask   []string
	Label string
	Any   []string
}{
	{"I want cost numbers in a table, never buried in prose.",
		[]string{"how should I lay out the cost update for you?", "what format do you want the BOM numbers in?", "how do you like cost figures presented?", "should the price summary be a paragraph?"},
		"cost numbers as a table", []string{"in a table"}},
	{"Send supplier summaries to me on Fridays; I batch them for the weekly review.",
		[]string{"when should I send you supplier summaries?", "what day do you want the vendor roundup?", "is there a good day to send the supplier digest?", "when do you read the supplier updates?"},
		"summaries on Fridays", []string{"fridays"}},
	{"Always copy Selin from finance on anything that changes unit cost.",
		[]string{"who needs to be cc'd when a part price changes?", "who should see unit cost changes?", "anyone I should loop in on a re-quote?", "who else gets told about a price change?"},
		"copy Selin", []string{"selin"}},
	{"Use metric units in every spec — no inches anywhere.",
		[]string{"which units should the drawings use?", "what measurement system do you want in specs?", "how should I dimension the drawings?", "which unit system for the mechanical docs?"},
		"metric only", []string{"metric units", "no inches"}},
	{"I'd rather pay more for a second source than single-source anything critical.",
		[]string{"should we go with one vendor for the new sensor to save money?", "is it ok to rely on a single vendor for a key part?", "do you care about having a backup vendor?", "cheapest vendor only, or a backup too?"},
		"pay for a second source", []string{"second source"}},
	{"Keep vendor calls to thirty minutes, hard stop.",
		[]string{"how long should I book the vendor call for?", "how much time do you want for supplier calls?", "can I book an hour with the supplier?", "what length for the vendor meeting?"},
		"thirty-minute calls", []string{"thirty minutes"}},
	{"I review pull requests in the afternoon, so don't expect comments before lunch.",
		[]string{"when will you look at my PR?", "when do you do code review?", "should I expect PR feedback this morning?", "what time of day do you review changes?"},
		"reviews in the afternoon", []string{"afternoon"}},
	{"Name prototype builds after rivers — the last one was Severn.",
		[]string{"what should we call the next prototype build?", "is there a naming scheme for builds?", "how do we name the next proto?", "what do I name the new build?"},
		"builds named after rivers", []string{"after rivers", "severn"}},
	{"Never put supplier names in anything customer-facing.",
		[]string{"can I mention our vendors in the launch blog post?", "is it ok to credit our manufacturers on the website?", "can the press release say who makes the parts?", "should the retail box list our vendors?"},
		"no supplier names customer-facing", []string{"customer-facing", "never put supplier names"}},
	{"Slack for quick questions; email only for anything with a number in it.",
		[]string{"should I email you a quick question?", "what's the best channel to reach you?", "how do you want small questions sent?", "is email ok for a quick check?"},
		"Slack for quick questions", []string{"slack"}},
	{"Escalate any slip over a week straight to me, don't wait for standup.",
		[]string{"a supplier just slipped ten days, what should I do?", "how do you want to hear about schedule slips?", "should I raise a delay at standup?", "what's the process when a vendor is late?"},
		"escalate slips directly", []string{"escalate"}},
	{"Write release notes in plain English; no internal codenames.",
		[]string{"what tone should the firmware release notes take?", "how should I write the changelog?", "can the release notes use our build names?", "who is the audience for release notes?"},
		"plain English release notes", []string{"plain english"}},
}

// filler is the ordinary traffic of the same programme: the parts and vendors
// the questions are about, mentioned in every way except the one that answers
// anything. A store that tells these from the answer is reading, not matching
// on a part name. %[1]s is a part, %[2]s a vendor.
var filler = []string{
	"Reviewed the %[1]s drawings with mechanical; no changes this round.",
	"Incoming inspection on the %[1]s looked clean.",
	"The %[1]s came up again in the cost review; parked until DVT.",
	"Pilot line flagged cosmetic marks on a few %[1]s parts.",
	"Asked %[2]s for the updated %[1]s spec sheet.",
	"Logged a question about %[1]s tolerances for the next design review.",
	"%[2]s wants a site visit before the next build.",
	"The %[1]s sample bag arrived without a label; sorted it out with receiving.",
	"Mechanical wants a fresh STEP file for the %[1]s.",
	"Moved the %[1]s discussion to the hardware channel.",
	"%[2]s asked whether we can share the forecast early.",
	"The %[1]s rework instructions need photos.",
	"Quality wants a first-article report on the %[1]s.",
	"Took the %[1]s off the agenda; nothing new from %[2]s.",
	"Design review signed off the %[1]s revision with minor comments.",
	"%[2]s's portal was down again so the %[1]s paperwork waited a day.",
	"The %[1]s drawing has a typo in the title block.",
	"Need to double check the %[1]s against the latest enclosure.",
	"Someone left %[1]s samples in the shared lab; returned them to stores.",
	"%[2]s is closed for a public holiday next week.",
	"Reliability added the %[1]s to the next drop-test batch.",
	"The %[1]s fixture on the pilot line needs recalibrating.",
	"Shared the %[1]s CAD with %[2]s under the existing NDA.",
	"The %[1]s appears twice in the old BOM export; cleaning that up.",
	"%[2]s sent a new quality manual; filed it.",
	"Factory asked how the %[1]s should be packed for transit.",
	"Firmware needs the %[1]s datasheet for the driver work.",
	"The %[1]s was mentioned in the customer pilot feedback; nothing actionable.",
	"Industrial design wants to see the %[1]s in the sand colourway.",
	"Pinged %[2]s about the %[1]s certificate of conformance.",
	"The %[1]s is on the list for the cost-down brainstorm.",
	"Receiving logged a short shipment from %[2]s; they are sending the balance.",
}

// caveats are the conditions an approach that partly worked still needs. Key
// identifies one in a gold label and appears nowhere else in a history.
var caveats = []struct{ Key, Text string }{
	{"slower cure profile", "only with the slower cure profile"},
	{"matte finish", "only on the matte finish"},
	{"hand-placed shim", "only with a hand-placed shim"},
	{"second-shift line speed", "only at the second-shift line speed"},
	{"pre-baked panels", "only on pre-baked panels"},
	{"wider gasket land", "only if the gasket land is made wider"},
	{"nitrogen reflow", "only under nitrogen reflow"},
	{"lot-matched resin", "only with lot-matched resin"},
}

// causes are root causes a reliability investigation can land on. Key is the
// phrase a gold label matches; %s is the part.
var causes = []struct{ Key, Text string }{
	{"flux residue", "flux residue under the %s"},
	{"moisture ingress", "moisture ingress at the %s seam"},
	{"cold solder joint", "a cold solder joint on the %s"},
	{"electrostatic damage", "electrostatic damage while handling the %s"},
	{"adhesive creep", "adhesive creep behind the %s"},
	{"drop-test resonance", "drop-test resonance in the %s"},
	{"connector fretting", "connector fretting at the %s"},
	{"plating voids", "plating voids in the %s vias"},
}

// askParallel asks for everything in flight on a part, whoever is doing it.
var askParallel = []string{
	"what's in flight on the %s right now?",
	"who is doing what on the %s?",
	"catch me up on all the %s work",
	"what are the other agents up to with the %s?",
}

// askUnfinished asks after work an agent started and never reported back on.
var askUnfinished = []string{
	"what happened with the %s trial?",
	"where did the last session leave the %s?",
	"did the %s experiment come back?",
	"pick up whatever was running on the %s",
}
