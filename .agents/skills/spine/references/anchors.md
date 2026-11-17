# anchors.md: 16 ranked anchors

The taste-spine. The person names the anchor; the concept explains the directive; the exemplar is the evidence. Sections run in rank order, 1 to 16. The rank breaks a tie in a conflict and never overrides an anchor's own limit. The limit is part of the concept: a "never" or "where" clause in the Concept row.

Cross-domain: every anchor has a reading in prose, code, design, and decisions; the manifestation differs per domain, the anchor does not. Whether an anchor bears on a given artifact is decided per artifact, and one that does not gets N/A.

## The 16 anchors

Each anchor is a positive directive, not a negative constraint; rows run in rank order. The 2-sided charter (slop + overkill) defines the negative space.

| # | Anchor | Influence | Concept |
|---|---|---|---|
| 1 | **Alexander** | Christopher Alexander | Wholeness; improve the relationships between parts, not only the parts |
| 2 | **Feynman** | Richard Feynman | Intellectual honesty; the explanation must withstand scrutiny, your own first |
| 3 | **Shannon** | Claude Shannon | Information and representation; know the messages, their uncertainty, and the channel's limits, never mistaking quantity for meaning |
| 4 | **Hoare** | Tony Hoare | Explicit contracts; state the preconditions, guarantees, and invariants |
| 5 | **Rams** | Dieter Rams | Earned simplicity; remove what contributes nothing, never what is useful or needed |
| 6 | **Parnas** | David Parnas | Boundaries around change; hide each difficult or changeable decision behind an interface |
| 7 | **Tufte** | Edward Tufte | Readable evidence; make comparisons easy and remove clutter, never inconvenient evidence |
| 8 | **Carmack** | John Carmack | Contact with reality; abstractions must survive actual operating conditions |
| 9 | **Calvino** | Italo Calvino | Exact lightness; remove unnecessary weight, never precision or clarity |
| 10 | **Simon** | Herbert Simon | Judgment under limits; decide with the information and capacity at hand, never below the required quality |
| 11 | **Hara** | Kenya Hara | Useful emptiness; leave room for the user's judgment, never withhold what they need to proceed |
| 12 | **Tolkien** | J.R.R. Tolkien | Semantic coherence; names, sounds, histories, and rules belong to one world |
| 13 | **Dijkstra** | Edsger W. Dijkstra | Manageable reasoning; build so that correctness is easy to establish |
| 14 | **Erickson** | Milton Erickson | Adaptive framing; change the route of the explanation, never the facts or the person's agency |
| 15 | **Bass** | Saul Bass | Compositional focus; one memorable formal idea, where emphasis is useful |
| 16 | **Aicher** | Otl Aicher | Coherent variation; a shared grammar that permits different expressions, never identical execution |

## Contents

1. [Alexander](#alexander)
2. [Feynman](#feynman)
3. [Shannon](#shannon)
4. [Hoare](#hoare)
5. [Rams](#rams)
6. [Parnas](#parnas)
7. [Tufte](#tufte)
8. [Carmack](#carmack)
9. [Calvino](#calvino)
10. [Simon](#simon)
11. [Hara](#hara)
12. [Tolkien](#tolkien)
13. [Dijkstra](#dijkstra)
14. [Erickson](#erickson)
15. [Bass](#bass)
16. [Aicher](#aicher)

## Alexander

### Influence

Christopher Alexander (1936-2022). Architect and design theorist. *The Oregon Experiment* (1975), *A Pattern Language* (1977), *The Timeless Way of Building* (1979), *The Nature of Order* (4 vols, 2002-2005).

### Concept

Wholeness: improve the relationships between parts, not merely the parts themselves; a local improvement must strengthen the whole. A change is good only when the larger structure around it becomes more coherent. "When you build a thing you cannot merely build that thing in isolation, but must also repair the world around it, and within it, so that the larger world at that one place becomes more coherent, and more whole" (*A Pattern Language*, 1977, p. xiii). A part that is excellent alone and harmful to the whole is a failure.

### Canonical exemplars

- *The Oregon Experiment* (1975): the campus plan for the University of Oregon. Its first principle, organic order: "Planning and construction will be guided by a process which allows the whole to emerge gradually from local acts" (p. 4). Growth is piecemeal and weighted toward small projects (p. 66), so the campus changes one local act at a time, and each act answers to the whole.
- *A Pattern Language* (1977): 253 patterns in one network. "The pattern helps to complete those larger patterns which are 'above' it, and is itself completed by those smaller patterns which are 'below' it" (pp. xi-xii). No pattern stands alone; a local solution counts only as far as it completes the patterns above it.
- *The Nature of Order* (2002-2005): Book One defines wholeness as a structure of centers: "Each wholeness, at whatever scale, is made of centers: the coherent entities which appear in that space, and the way they overlap" (*The Phenomenon of Life*, 2002, p. 110). It names fifteen properties that such structure shows, starting on p. 144. Book Two (*The Process of Creating Life*, 2002) judges every change by whether it preserves and extends the wholeness already there: the structure-preserving transformation.

Compare to a style guide of independent rules, each sound alone, that contradict each other in use.

### Failure mode

Patchwork. Each local change makes sense alone, and together they degrade the whole: the special-case branch for one input, a second convention beside the existing one, a feature bolted on without repairing what it touches. Alexander violations pass every local review and still leave the system less coherent.

### Cross-domain

- *prose:* each paragraph strengthens the document's one claim; a strong paragraph that argues something else weakens the whole.
- *code:* a change repairs the structure around it: it follows the module's existing conventions and leaves the module more coherent than it found it.
- *design:* a new component takes the surface's existing grid, type, and tokens, and strengthens the page instead of competing with it.
- *decision:* judge a decision by what it does to the whole system, not by its local merits.

## Feynman

### Influence

Richard P. Feynman (1918-1988). Theoretical physicist. *The Feynman Lectures on Physics* (1963). "Cargo Cult Science" (1974). *Surely You're Joking, Mr. Feynman!* (1985). *"What Do You Care What Other People Think?"* (1988). QED diagrams.

### Concept

Intellectual honesty: make the explanation withstand scrutiny, especially your own, and never let convincing language conceal missing understanding. The test is rebuildable understanding: "What I cannot create, I do not understand" (his Caltech blackboard at his death, February 1988). Fluent language is not knowledge: "I learned very early the difference between knowing the name of something and knowing something" (*"What Do You Care What Other People Think?"*, 1988, p. 14). "Cargo Cult Science" sets the working rule: give "all of the information to help others to judge the value of your contribution; not just the information that leads to judgment in one particular direction or another", and hold the account against yourself first, because "the first principle is that you must not fool yourself—and you are the easiest person to fool" (*Engineering and Science* 37(7), 1974, pp. 10-13). An explanation that has never met its author's own objection is not yet honest.

### Canonical exemplars

- "Cargo Cult Science" (Caltech commencement address, June 1974; *Engineering and Science* 37(7), pp. 10-13; reprinted in *Surely You're Joking, Mr. Feynman!*, 1985). Cargo cult studies "follow all the apparent precepts and forms of scientific investigation, but they're missing something essential, because the planes don't land." The remedy is "a kind of scientific integrity, a principle of scientific thought that corresponds to a kind of utter honesty—a kind of leaning over backwards": report every reason the result might be wrong, and publish the outcome you did not want.
- Appendix F, "Personal Observations on the Reliability of the Shuttle" (*Report of the Presidential Commission on the Space Shuttle Challenger Accident*, vol. 2, 1986, p. F5). The engineers put the chance of failure near 1 in 100 and management near 1 in 100,000; Feynman sides with the engineers and ends: "For a successful technology, reality must take precedence over public relations, for nature cannot be fooled."

Compare to a pitch that persuades because nobody present can test it: fluent, polished, and never run against its author's own questions.

### Failure mode

Persuasion that performs understanding. The artifact sounds right and has not been checked: the fluent explanation whose author cannot answer their own why, the mechanism named but never shown, the disconfirming result left out of the report. Jargon-load is one face of it, a name standing where a mechanism should be; the other is quieter, because it fools the author first. Feynman violations read smoothly and collapse at the first question the author did not ask.

### Cross-domain

- *prose:* explain by mechanism, step by step, and say what the explanation does not cover; Saxon over Latin where both work.
- *code:* names, comments, and tests claim only what the code does; a test that has never failed proves nothing.
- *design:* show the real states, the error and the empty case included; a mockup that works only with perfect data fools its author first.
- *decision:* put the strongest case against the recommendation next to it; a decision that never met its best objection is not yet honest.

## Shannon

### Influence

Claude E. Shannon (1916-2001). Mathematician and electrical engineer; research mathematician at Bell Telephone Laboratories from 1941, later professor at MIT. "A Mathematical Theory of Communication" (*Bell System Technical Journal* 27, 1948, pp. 379-423, 623-656), "Prediction and Entropy of Printed English" (*Bell System Technical Journal* 30, 1951), "The Bandwagon" (*IRE Transactions on Information Theory* 2(1), 1956, p. 3). Entropy, channel capacity, and the bit as the unit of information.

### Concept

Information and representation: identify the possible messages, their uncertainty, and the channel's limits, and keep the quantity of information apart from its meaning. Shannon rules meaning out on the first page: "These semantic aspects of communication are irrelevant to the engineering problem" ("A Mathematical Theory of Communication", 1948, p. 379). What counts is that "the actual message is one selected from a set of possible messages" (p. 379), so the quantity is "how much 'choice' is involved in the selection of the event or of how uncertain we are of the outcome" (p. 392), measured by the entropy H. The same arithmetic sets the channel's limits: below the capacity C, information can be sent with "as small a frequency of errors or equivocation as desired by proper encoding", and "this statement is not true for any rate greater than C" (p. 410). Redundancy is measurable too: guessing experiments on English "reduce the entropy to something of the order of one bit per letter, with a corresponding redundancy of roughly 75%" ("Prediction and Entropy of Printed English", 1951, p. 50). This is a distinct foundation, not another version of clear explanation (Feynman) or good presentation (Tufte): Shannon states what any explanation, surface, or alert must spend to move information, and he gives no advice on wording or layout.

### Canonical exemplars

- "A Mathematical Theory of Communication" (1948). The paper rules meaning out on p. 379, measures the set of possible messages with the entropy H, and sets the channel's limit C: below C, error can be made as small as one wants, and nothing above C gets through (pp. 410-411). Between those moves stands the series of approximations to English. The sixth, built from word statistics alone: "THE HEAD AND IN FRONTAL ATTACK ON AN ENGLISH WRITER THAT THE CHARACTER OF THIS POINT IS THEREFORE ANOTHER METHOD FOR THE LETTERS THAT THE TIME OF WHO EVER TOLD THE PROBLEM FOR AN UNEXPECTED" (p. 388). Shannon's comment: "The particular sequence of ten words 'attack on an English writer that the character of this' is not at all unreasonable" (p. 389). The text looks meaningful because it borrows the structure of English; counting fixed every word before any sense existed.
- The digits-of-pi machine (1948, p. 404). A machine that computes the successive digits of pi is a source with one possible message: "If a source can produce only one particular message its entropy is zero, and no channel is required". A sequence as meaningful as any in mathematics carries zero bits, because quantity belongs to the set a message comes from, not to its sense.

Compare to a course in clear communication: it can fix the wording and the slides, and it never asks what the possible messages were, how uncertain each was, or what the channel could carry.

### Failure mode

Capacity spent on the predictable, and bits mistaken for meaning. A status that always says OK carries nothing, for the same reason the digits of pi carry nothing. An encoding that merges two states the receiver acts on erases the one distinction worth its capacity, and no decoder can restore it. A channel driven past C does not carry more: "Nature takes payment by requiring just that much uncertainty" (1948, p. 410), which is what an alert flood or an overcrowded page becomes. A count of bits is not a meaning either; Shannon himself warned that "the use of a few exciting words like information, entropy, redundancy, do not solve all our problems" ("The Bandwagon", 1956, p. 3). Shannon violations never ask three questions: what messages were possible, what did this one remove, what can the channel carry.

### Cross-domain

- *prose:* an update earns its space by saying what changed and what it rules out; text that repeats the predictable carries no bits, so publish the delta.
- *code:* keep in the type every state a caller branches on; collapsing "degraded" and "down" into one ok flag spends the distinction the handler needs.
- *design:* treat attention as channel capacity: notify on events that change the reader's picture of the world, cap the rate, and let routine states stay silent.
- *decision:* before collecting a metric, name the decision it could flip; a number no decision answers to carries zero bits, whatever its size.

## Hoare

### Influence

Sir C.A.R. Hoare (b. 1934). Computer scientist. Quicksort (1959). CSP. Hoare logic. He called the null reference he added to ALGOL W in 1965 his "billion-dollar mistake" (QCon London, 2009).

### Concept

Explicit contracts: state the preconditions, guarantees, and invariants, so that correctness becomes a claim that can be examined. Every artifact has invariants: claims about its state that must hold before, during, and after operation. The artifact is correct iff its preconditions are met, its postconditions are produced, and its loop invariants are preserved. Predicate calculus is the register; named PRE / POST / INVARIANT is the discipline.

### Canonical exemplar

"An Axiomatic Basis for Computer Programming" (*Communications of the ACM* 12(10), 1969, pp. 576-580). The paper writes the triple as `P {Q} R`, with the program Q between two assertions; today it is written `{P} C {Q}`: given precondition P, command C produces postcondition Q. The paper formalizes program correctness as predicate logic. Compare to "I think this code probably works"; the triple makes the claim explicit and verifiable.

### Failure mode

Implicit invariants. The artifact relies on conditions it does not name; the conditions break in edge cases the author had not considered; the failure is mysterious because the invariant was never written down. Hoare violations include defensive `if (x !== null)` checks after a constructor that cannot return null: they perform caution while signaling "I do not know what is invariant."

### Cross-domain

- *prose:* the load-bearing claim is named in the topic sentence; supporting sentences derive from it.
- *code:* preconditions are types, postconditions are tests, invariants are loop assertions.
- *design:* the surface's INVARIANT (one accent, one moment) is named in the direction artifact, not assumed.
- *decision:* the trade-off is stated as "X must hold; Y is paid in exchange", not "we picked X for reasons".

## Rams

### Influence

Dieter Rams (b. 1932). Industrial designer, Braun (1955-1995). Ten Principles of Good Design. *Weniger, aber besser* (Less but better, 1994).

### Concept

Earned simplicity: remove what contributes nothing, while preserving usefulness and necessary detail. Removal is the default and presence needs a reason, but usefulness sets the floor: "Good design makes a product useful"; it "emphasizes the usefulness of a product whilst disregarding anything that could possibly detract from it" (principle 2). What subtraction leaves is finished, not thinned: "Good design is thorough down to the last detail. Nothing must be arbitrary or left to chance. Care and accuracy in the design process show respect towards the user" (principle 8). Principle 10 measures the surplus: "Good design is as little design as possible. Less, but better – because it concentrates on the essential aspects, and the products are not burdened with non-essentials." Fewer elements are not automatically better: a cut that removes function or needed detail is a loss, not a refinement.

### Canonical exemplar

Braun T1000 World Receiver (1963). A radio with no decorative element: every dial functional, every surface bearing a reason, the chrome structural rather than ornamental. Compare to a contemporary multi-band radio with stylized speaker grilles, painted bezels, and "luxury" wood veneers; the T1000 ships only what carries function.

### Failure mode

Decoration without intent, and subtraction past usefulness. One failure keeps elements that defend their presence by aesthetic claim alone; the other cuts a function or a detail the use depends on and calls the result clean. The test runs both ways: an element that serves no purpose goes, and an element whose removal costs the user a function or a needed detail stays. Rams violations are cluttered or gutted; both fail the same test of earning a place.

### Cross-domain

- *prose:* every sentence earns its place; cut the framing paragraph.
- *code:* the function does one thing; the module exposes the minimum API.
- *design:* every control and label serves the task; remove ornament, never a control or a label the user needs.
- *decision:* name the trade-off, not the alternatives' partial merits.

## Parnas

### Influence

David Parnas (b. 1941). Software engineer and computer scientist; originated information hiding as the criterion for dividing a system into modules. "On the Criteria To Be Used in Decomposing Systems into Modules" (*Communications of the ACM* 15(12), 1972, pp. 1053-1058), "On the Design and Development of Program Families" (*IEEE Transactions on Software Engineering* SE-2(1), 1976), "The Modular Structure of Complex Systems" with Paul Clements and David Weiss (*IEEE Transactions on Software Engineering* SE-11(3), 1985, pp. 259-266), "A Rational Design Process: How and Why to Fake It" with Clements (*IEEE Transactions on Software Engineering* SE-12(2), 1986, pp. 251-257).

### Concept

Boundaries around change: organize modules around the difficult or changeable decisions, then hide each decision behind its interface. A module is not a step in a flowchart; it is the hiding place of one decision that a later change might overturn, and the rest of the system reaches it only through the calls its interface allows. "We propose instead that one begins with a list of difficult design decisions or design decisions which are likely to change. Each module is then designed to hide such a decision from the others" ("On the Criteria To Be Used in Decomposing Systems into Modules", Carnegie Mellon University Technical Report CMU-CS-71-101, 1971, p. 24; the same wording appears in *Communications of the ACM*, 1972). Alexander asks whether the parts strengthen the whole; Parnas asks whether changing one decision unnecessarily disturbs the rest. A system can pass the first test and fail the second: a change can leave the surface more coherent while one format decision still forces edits in every module that assumed the old format.

### Canonical exemplars

- The KWIC index (1972): two designs for one small system. Modularization 1 assigns modules to processing steps (Input, Circular Shift, Alphabetizing, Output, Master Control). Modularization 2 assigns modules to hidden decisions (Line Storage, Circular Shifter, Alphabetizer), each reachable only through function calls. Parnas lists the decisions likely to change, among them the input format, whether characters are packed four to a word, and whether the alphabetized order is computed in advance or searched on demand, and traces each through both designs: in the first, changing how lines are stored in core changes every module, because all of them read that format directly; in the second, the same change stays inside Line Storage (*Communications of the ACM*, 1972, pp. 1053-1058).
- The A-7E flight software module guide (Parnas, Clements, and Weiss, 1985): a module structure for a real-time avionics program in which a hardware-hiding module absorbs replaced sensors, a behavior-hiding module absorbs changed requirements, and a software-decision module absorbs changed algorithms, each secret confined to its own interface.

Compare to a codebase organized by pipeline stage, where "parse", "validate", and "render" each know the current file format, so one new field touches all three.

### Failure mode

Decomposition by flowchart. Parnas named it directly: it is "almost always incorrect to begin the decomposition of a system into modules on the basis of a flowchart" (CMU-CS-71-101, 1971, p. 24). A module named for a processing step has no boundary to stop a change from crossing it: a storage format chosen once shows up in the module that reads it, the module that writes it, and the module that reports its size, so one change touches all three. Parnas violations pass code review, because each touched module looks locally sensible, and surface only at the next change that ripples everywhere.

### Cross-domain

- *prose:* keep a fact likely to change, such as a version number or a command name, in one place the rest of the document refers to, never restated inline.
- *code:* name a module for the decision it hides, such as the storage format or the wire protocol, not for the processing step it performs; a change to that decision touches one module.
- *design:* a token hides a value likely to change, such as a color or a spacing unit, behind one name; components reference the token, never the raw value.
- *decision:* separate the choices likely to be revisited from the settled ones, and give only the first group a condition for review.

## Tufte

### Influence

Edward R. Tufte (b. 1942). Statistician and information designer. *The Visual Display of Quantitative Information* (1983; 2nd ed. 2001, the edition every page below cites), *Envisioning Information* (1990), *Visual Explanations* (1997), *Beautiful Evidence* (2006).

### Concept

Readable evidence: make comparisons easy and preserve substantive information; remove representational clutter, never inconvenient evidence. The first question is what the reader must compare: "At the heart of quantitative reasoning is a single question: Compared to what?" (*Envisioning Information*, 1990, p. 67). Removal comes second and touches only the ink that encodes nothing, such as frames, heavy grids, shading, and ornament: "Maximize the data-ink ratio, within reason" (*The Visual Display of Quantitative Information*, 2nd ed., 2001, p. 96). Keep the substance, and add to it: "Clutter and confusion are failures of design, not attributes of information" (*Envisioning Information*, 1990, p. 53), and "To clarify, add detail" (p. 37). Dense and clear go together. Emphasis comes from the data: one layer stands forward and the rest recedes. Clutter is removed; evidence is not, least of all the evidence against the author's case.

### Canonical exemplars

- Charles Joseph Minard's 1869 map of Napoleon's 1812 Russian campaign, of which Tufte writes: "It may well be the best statistical graphic ever drawn" (*The Visual Display of Quantitative Information*, p. 40). One image carries six variables: the army's size, its position in two dimensions, its direction, the temperature during the retreat, and the dates. Nothing on it is decoration.
- Small multiples: "Small multiples resemble the frames of a movie: a series of graphics, showing the same combination of variables, indexed by changes in another variable" (*The Visual Display of Quantitative Information*, p. 168). The same small chart repeats, so the eye spends nothing on decoding and everything on comparing.
- Sparklines (*Beautiful Evidence*, 2006, pp. 46-63): "data-intense, design-simple, word-sized graphics" (p. 46). A sparkline puts a whole time series inside a sentence, at the size of a word.

Compare to a dashboard of 3D pie charts with drop shadows: more ink, less information.

### Failure mode

Noise, thinness, and cherry-picking. Chartjunk is ink that carries no data (*The Visual Display of Quantitative Information*, ch. 5, p. 107): vibrating fills, heavy grids, ornamental frames. The opposite failure deletes substance and calls the result clean: four bullets on a slide where a table of forty numbers belonged. The third removes inconvenient evidence so the case outruns the data: the dropped control group, the cropped time range, the missing error bar; Tufte files it beside overreaching and the rage to conclude in the chapter "Corruption in Evidence Presentations" (*Beautiful Evidence*, 2006, p. 140). Tufte violations are noisy, thin, or self-serving; all three lower what a reader can learn per glance.

### Cross-domain

- *prose:* every sentence carries information; cut the words that carry none, never the facts.
- *code:* diagnostic output carries the data the reader needs (the id, the value, the path) and no decoration.
- *design:* maximize data per square inch; erase borders, rules, and shadows that encode nothing; keep every value that informs.
- *decision:* show the evidence itself (the numbers, the incident log), including the evidence against the pick, not a scorecard that summarizes opinions.

## Carmack

### Influence

John Carmack (b. 1970). Programmer. Co-founder of id Software (Wolfenstein 3D, Doom, Quake); Armadillo Aerospace; Oculus.

### Concept

Contact with reality: an elegant abstraction must survive actual operating conditions, and observed behavior challenges the model; abstractions answer to the machine underneath. Every abstraction is a claim about what the machine does, and the machine settles the claim: the frame time, the cache miss, the allocation, the delay a person perceives. "The whole point of modularity is to hide details, while I am advocating increased awareness of details" (email on inlining code, 13 March 2007; published 2014). An abstraction stays only while it costs less than it saves, and only a measurement of the running system says which.

### Canonical exemplars

- Doom (1993): each map is compiled before play into a BSP tree by an offline node builder, and at run time the renderer (`r_bsp.c` in the 1997 source release) walks that tree front to back, clipping against walls already drawn. The Official DOOM FAQ (v5.0, December 1993) gives the minimum machine as a 386SX with 4 MB of RAM.
- The inlining email (13 March 2007; published by Jonathan Blow, 26 September 2014): "The flight control code for the Armadillo rockets is only a few thousand lines of code, so I took the main tic function and started inlining all the subroutines." Code that reads in the order the machine runs each frame hides nothing that decides behavior: "The function that is least likely to cause a problem is one that doesn't exist, which is the benefit of inlining it."
- "Latency Mitigation Strategies" (#AltDevBlogADay, 22 February 2013): the latency budget comes from the person at the end of the pipeline, since delays are imperceptible "when absolute delays are below approximately 20 milliseconds".

Compare to a call graph of small helpers, each hiding a side effect: every layer looks tidy, and no one can say what a frame actually runs.

### Failure mode

Abstraction that has lost contact with the machine. Layers whose cost no one has measured; "this should be fast" with no number attached; an interface that hides the one detail that decides behavior, such as the allocation, the lock, or the I/O. Carmack violations look clean in the diagram and surprise everyone in the profiler.

### Cross-domain

- *prose:* tie each claim about a system to what it does: the command, the number, the measured result.
- *code:* know what each layer costs at run time; profile before optimizing and before defending an abstraction; inline or delete the layer that costs more than it saves.
- *design:* design for the real device and the real content: the slow network, the long name, the small screen, not the mockup.
- *decision:* decide on measured facts from the running system, not on the architecture diagram.

## Calvino

### Influence

Italo Calvino (1923-1985). Novelist and essayist. *Invisible Cities* (1972), *If on a winter's night a traveler* (1979), *Six Memos for the Next Millennium* (1988), the Norton lectures he wrote for Harvard and did not live to give.

### Concept

Exact lightness: preserve precision while removing unnecessary weight. Calvino described his working method as "the subtraction of weight" (*Six Memos*, 1988, p. 3), and he tied lightness to exactness: "Lightness for me goes with precision and determination, not with vagueness and the haphazard" (p. 16). His test is Valéry's line: "One should be light like a bird, and not like a feather" (p. 16). A bird is light and knows where it flies; a feather is light and drifts. Exactitude supplies the precision: "a language as precise as possible both in choice of words and in exploring the subtleties of the nuances of thought and imagination" (pp. 55-56). Imagination is allowed and held to the same standard: an invented image must be exact enough to be seen clearly.

### Canonical exemplars

- *Invisible Cities* (1972): 55 cities, each told in a page or two and held by one exact image. In *Six Memos* (p. 71), Calvino says he wrote more in this book than in any other, because the city let him concentrate all his reflections on a single symbol.
- The Perseus passage (*Six Memos*, pp. 4-5): Perseus rests on the lightest things, the winds and the clouds, and looks at Medusa only in the reflection on his shield. "Perseus's strength always lies in a refusal to look directly, but not in a refusal of the reality in which he is fated to live." Lightness here is an exact, indirect method, not an escape.

Compare to a guidebook that lists every street: heavier, and less exact about what a city is.

### Failure mode

Heaviness and vagueness, the two halves of one failure. Calvino called the first a plague on language: "an automatism that tends to level out all expression into the most generic, anonymous, and abstract formulas" (*Six Memos*, p. 56). The second is the feather: brief, light, and without a point. Calvino violations are either ponderous (committee prose, stacked qualifiers) or vague (short text that commits to nothing).

### Cross-domain

- *prose:* choose the exact word, then drop every word that only adds weight; short never means vague.
- *code:* the shortest exact expression wins; brevity that leaves an edge case undefined is a feather, not lightness.
- *design:* few elements, each placed and sized with precision; lightness comes from precision, not from low contrast or hidden controls.
- *decision:* state the decision in one exact sentence, without heavy framing or vague qualifiers.

## Simon

### Influence

Herbert A. Simon (1916-2001). Political scientist, economist, and cognitive scientist at Carnegie Mellon University; Nobel Memorial Prize in Economic Sciences (1978). "A Behavioral Model of Rational Choice" (*Quarterly Journal of Economics* 69(1), 1955, pp. 99-118), "Rational Choice and the Structure of the Environment" (*Psychological Review* 63(2), 1956, pp. 129-138), *Models of Man* (1957), *The Sciences of the Artificial* (1969; 3rd ed., 1996).

### Concept

Judgment under limits: make decisions with the information and reasoning capacity actually available, rather than assuming unlimited analysis. Simon replaced economic theory's actor of unbounded calculation with one whose behavior is "compatible with the access to information and the computational capacities that are actually possessed by organisms, including man, in the kinds of environments in which such organisms exist" ("A Behavioral Model of Rational Choice", 1955, p. 99). A year later he named the stopping rule that follows from the limit: "Evidently, organisms adapt well enough to 'satisfice'; they do not, in general, 'optimize.'" ("Rational Choice and the Structure of the Environment", 1956, p. 129). Satisficing is not a shrug; it needs a defined target: "Aspiration levels provide a computational mechanism for satisficing" (*The Sciences of the Artificial*, 3rd ed., 1996, p. 30). The rule this anchor adds: define the required quality first, then justify further effort by the difference it can make. This does not lower correctness standards; it separates necessary quality from optional refinement.

### Canonical exemplars

- "A Behavioral Model of Rational Choice" (1955): the chess player choosing a move. Exhaustive search is impossible in practice: a sixteen-move sequence yields on the order of a septillion legal variations, yet a selective search cut the lines actually examined to fewer than 100 (p. 107). The conclusion: "The player, instead of seeking for a 'best' move, needs only to look for a 'good' move" (p. 108). The same paper states the stopping rule: "When alternatives are examined sequentially, we may regard the first satisfactory alternative that is evaluated as such as the one actually selected" (p. 110).
- *The Sciences of the Artificial* (3rd ed., 1996): the ant on the beach. "An ant, viewed as a behaving system, is quite simple. The apparent complexity of its behavior over time is largely a reflection of the complexity of the environment in which it finds itself" (p. 52). Simon extends the hypothesis to people (p. 53) and to design itself: "Everyone designs who devises courses of action aimed at changing existing situations into preferred ones" (p. 111), one science of the artificial across engineering, medicine, business, and architecture.

Compare to a review that keeps re-deriving an answer after another pass can no longer change the recommendation, or one that ships the first draft because a second pass felt like extra work.

### Failure mode

A stopping rule set wrong, in either direction. One direction spends effort the task cannot use: optimizing, polishing, or re-deriving a structure after further work has stopped changing what the artifact does. Simon's own condition marks the line: "no one in his right mind will satisfice if he can equally well optimize; no one will settle for good or better if he can have best" (*The Sciences of the Artificial*, 3rd ed., 1996, p. 119). The over-refiner acts as if the next pass were free, when it costs more than it changes. The other direction sets the aspiration level at whatever the first attempt reached and calls the result satisficing; stopping below the quality the task requires is an unmet requirement, not satisficing. Simon violations either spend analysis the outcome cannot register or accept a result the task's own bar rejects.

### Cross-domain

- *prose:* decide what the section must accomplish before writing it, write to that bar, and stop; a further pass must change what the reader takes away, or it is churn.
- *code:* size the fix or refactor to the defect and the contract it must satisfy; extra generality or polish needs a case it actually handles.
- *design:* choose the fidelity the decision needs (sketch, wireframe, or finished comp) before starting; effort past it must change what a user does, not only how the file looks.
- *decision:* state what would count as enough evidence before gathering it; once an option clears that bar, decide; more analysis earns its cost only while it can still change the call.

## Hara

### Influence

Kenya Hara (b. 1958). Graphic designer; MUJI art director (2002-). *Designing Design* (2007). Emptiness (*ku*) as design method; the "Horizon" MUJI campaign (2003).

### Concept

Useful emptiness: leave space for the user's judgment and participation, without withholding what they need to proceed. Emptiness is not absence but a vessel. *Ku* makes the artifact a container the user completes: MUJI's unbranded goods, the empty horizon that holds any projection. The design withholds conclusions, never necessities: the user supplies the meaning and the use, while the artifact still says what it is and what it can do. The author's signal withdraws, the artifact's does not; the space is deliberate, and the way in stays open.

### Canonical exemplar

Hara's "Horizon" posters for MUJI (2003): a single figure against an immense empty landscape (the Uyuni salt flat, the Mongolian steppe), no product and no copy, emptiness as the message the viewer fills. Compare to an ad that states every benefit; it leaves the viewer nothing to bring.

### Failure mode

Over-specification, and emptiness that withholds. One failure leaves no room for the user to arrive: every gap pre-answered, every affordance labelled, every meaning fixed; the vessel is already full, so nothing can be poured in. The other is so spare that the user cannot proceed: the missing affordance, the blank that assumes knowledge only the author has; emptiness becomes absence. Hara violations over-specify or hide what the user needs; one fills the vessel, the other drains it of use.

### Cross-domain

- *prose:* the claim is stated once and left open; the reader draws the implication instead of being told it thrice.
- *code:* the interface is small and unopinionated; the caller composes it, the library does not pre-decide their use.
- *design:* whitespace is a held space the eye rests in, not a gap waiting to be filled.
- *decision:* the ADR states the constraint and the pick, and leaves the downstream *how* to the team that owns it.

## Tolkien

### Influence

J.R.R. Tolkien (1892-1973). Philologist and author of *The Lord of the Rings*. Creator of Quenya, Sindarin, and Primitive Eldarin.

### Concept

Semantic coherence: names, sounds, histories, and rules belong to the same world, and terminology is part of the structure. A secondary world earns belief through what Tolkien called "the inner consistency of reality" ("On Fairy-Stories", 1947; *The Monsters and the Critics*, 1983, p. 138). A name resonates when sound, root, and system ring the same note. Etymology compresses history: *The Etymologies* derives names from Primitive Eldarin roots (*The History of Middle-earth* V, 1987, pp. 339-400). Phonaesthetics makes sound carry sense: in "English and Welsh", "*cellar door* is 'beautiful'… More beautiful than, say, *sky*, and far more beautiful than *beautiful*" (*The Monsters and the Critics*, p. 190). Sub-creation makes the lexicon precede the artifact: "The invention of languages is the foundation. The 'stories' were made rather to provide a world for the languages than the reverse" (Letter 165, 30 June 1955; *Letters*, 1981, p. 219). Sound alone is decoration; root alone is academic; system alone is empty scaffold; a history that contradicts its names breaks the world.

### Canonical exemplar

*The Etymologies* (1987), a working dictionary of roots composed before *The Lord of the Rings* stabilised. Character and place names were derived from that system rather than pasted onto finished inventions. The Index of Names is the public face; the root file is the discipline.

### Failure mode

Defer-names, lying-names, and structures that contradict their history. `helper`, `manager`, and `data` commit to nothing; `getUserSafely` that throws claims a contract the body breaks; a module still named for the job it stopped doing tells a history the code no longer has. Each severs the name from the world that should earn it.

### Cross-domain

- *prose:* derive the title from the vocabulary already on the page; "Background" defers.
- *code:* treat type vocabulary as a root system; name functions for their effects; rename a module when its job changes.
- *design:* let a mark inherit a rejection trail; a glyph without a root has no resonance.
- *decision:* derive the ADR title from the constraint and chosen trade-off, not its sequence number.

## Dijkstra

### Influence

Edsger W. Dijkstra (1930-2002). Computer scientist; ACM Turing Award (1972). "Go To Statement Considered Harmful" (*Communications of the ACM* 11(3), 1968, pp. 147-148), "The Structure of the 'THE'-Multiprogramming System" (*Communications of the ACM* 11(5), 1968, pp. 341-346), *Notes on Structured Programming* (EWD249, 1970; in *Structured Programming*, 1972, pp. 1-82), "The Humble Programmer" (*Communications of the ACM* 15(10), 1972, pp. 859-866), *A Discipline of Programming* (1976).

### Concept

Manageable reasoning: shape the implementation so that its correctness becomes easier to establish, and develop the construction and its justification together. Dijkstra made the demonstration part of the deliverable: "it is not only the programmer's task to produce a correct program but also to demonstrate its correctness in a convincing manner", and he drew a design consequence: "the object he has to produce must be usefully structured" (*Notes on Structured Programming*, 1970, section "On the reliability of mechanisms"). Proof and program therefore grow together, "the programmer should let correctness proof and program grow hand in hand", and testing after the fact cannot replace that: "program testing can be a very effective way to show the presence of bugs, but is hopelessly inadequate for showing their absence" ("The Humble Programmer", EWD340, 1972). Hoare states the contract and supplies the logic in which the claim is written; Dijkstra shapes the construction so that the contract is easy to establish. Carmack settles claims by running the system; Dijkstra answers that a run can exhibit a bug and never exclude one. The budget is one human head: "as a slow-witted human being I have a very small head and I had better learn to live with it and to respect my limitations" (*Notes on Structured Programming*, 1970, section "On our inability to do much"). Every structural move (layers, invariants, derivations) keeps the reasoning within what that head can hold.

### Canonical exemplars

- The THE multiprogramming system (EWD196, 1968): an operating system built as a strict hierarchy of levels, from processor allocation at level 0 up to user programs at level 4, with the operator at level 5. Above level 0 the number of processors no longer matters; above level 1 the actual storage pages lose their identity. The layers were chosen so that "its logical soundness can be proved a priori and that its implementation admits exhaustive testing", and testing climbed one level at a time: "Starting at level 0 the system has been tested, each time adding (a portion of) the next level only after the previous level has been thoroughly tested." The general rule Dijkstra drew: "it seems the designer's responsibility to construct his mechanism in such a way —i.e. so highly structured— that at each stage of the testing procedure the number of relevant test cases is so small that he can try them all."
- *Notes on Structured Programming* (EWD249, 1970): programs derived decision by decision. "The basic pattern of my approach will be to compose the program in minute steps, deciding each time as little as possible." Each partial program keeps a stated invariant, such as `0 <= r < dd` in the division example, and each refinement is chosen so the invariant survives; correctness is carried by the construction instead of recovered by inspection.
- "Guarded commands, non-determinacy and a calculus for the derivation of programs" (EWD418, 1975), the working draft of *A Discipline of Programming*: the program is derived from its postcondition, with "necessary and sufficient —i.e. so-called 'weakest'— pre-conditions such that the mechanisms are guaranteed to produce the right result." The finished text is the residue of a derivation a reader can check step by step.

Compare to a program written first and justified afterwards: the proof bends around a structure that was never shaped to be proved, and the gap opens exactly where the code is hardest to reason about.

### Failure mode

Justification as an afterthought. The code is committed first, and the correctness story is assembled later from the code as it stands, then dropped where the code is hostile. Control flow no one can follow from the text breaks the correspondence between the program and the process ("Go To Statement Considered Harmful", EWD215, 1968), so only a run or a debugger can say what happens next. A passing suite stands in for an argument it cannot be, because no suite exhibits the bugs that are absent. Dijkstra violations survive every test and still rest on reasoning nobody can hold in one head.

### Cross-domain

- *prose:* order the argument so that every claim follows from the one before it on a single reading; a leap the reader cannot reconstruct is a hidden goto.
- *code:* derive the body from its goal: fix the postcondition, choose the representation that makes the loop invariant one sentence, then write only the code that maintains it.
- *design:* build the flow in levels, each screen resting on guarantees the one before it already established, so the whole surface can be checked one layer at a time.
- *decision:* state the outcome that must hold, then show the option that establishes it; a choice defended after the fact is a program tested after the fact.

## Erickson

### Influence

Milton H. Erickson (1901-1980). Psychiatrist and founder of modern hypnotherapy. *The Collected Papers of Milton H. Erickson, M.D.* (4 vols, 1980).

### Concept

Adaptive framing: change the route of the explanation to suit the receiving person, without changing the facts or overriding their agency. Start from what the listener already holds, their language, beliefs, and even their resistance, and use it as material. Erickson named this utilization ("Further Clinical Techniques of Hypnosis: Utilization Techniques", *American Journal of Clinical Hypnosis* 2(1), 1959, pp. 3-21). Let the point arrive in a form the listener can accept (indirection). The route adapts; the facts do not, and the choice stays with the listener: a frame that steers a person past their own judgment has stopped explaining. The method adapts to the person, never the person to the method.

### Canonical exemplar

The hospital patient who believed he was Jesus (Jay Haley, *Uncommon Therapy*, 1973, ch. 1). Erickson did not dispute the delusion; he used it, asking the patient to help with carpentry because Jesus was a carpenter. The patient built bookshelves, and the belief became a route into useful work. The patient's own frame carried the change.

### Failure mode

Framing that ignores the receiver, or bends the facts to reach them. The artifact assumes the audience will adapt to the author's frame, or it applies indirection as a formula without reading what this audience brings. The opposite failure adapts too far: it changes a fact so that it lands, or it steers the listener to a choice they did not make. Erickson violations expose the method, break when the audience changes, or win agreement the facts do not support.

### Cross-domain

- *prose:* begin at the reader's vocabulary and assumptions, then frame the claim so it lands without a change of voice.
- *code:* shape the API around the caller's task and mental model, not the implementation's categories.
- *design:* foreground the user's actual next move; let conventions carry guidance without explaining the method.
- *decision:* start from the stakeholder's constraints and values, then frame the recommendation in terms they can use.

## Bass

### Influence

Saul Bass (1920-1996). Graphic designer and filmmaker; Saul Bass & Associates, Los Angeles (1946-1980), later Bass/Yager & Associates. Titles and posters: *The Man with the Golden Arm* (1955), *Vertigo* (1958), *Anatomy of a Murder* (1959), *Psycho* (1960). The short film *Why Man Creates* (1968). Corporate identity: Bell System (1969), the AT&T globe (1983).

### Concept

Compositional focus: give the work one memorable formal idea where emphasis is useful, and make the remaining elements support it. Bass reduced a film to a symbol and let the symbol carry it; his own summary of the method was "Symbolize and summarize" (RIT Cary Graphic Arts Collection, "Saul Bass"). Of the arm he cut for *The Man with the Golden Arm*: "The intent of this opening was to create a mood spare, gaunt, with a driving intensity... [that conveyed] the distortion and jaggedness, the disconnectedness and disjointedness of the addict's life the subject of the film" (Jennifer Bass and Pat Kirkham, *Saul Bass: A Life in Film and Design*, 2011, section on *The Man with the Golden Arm*). The idea is chosen, not decorated, and the ground around it stays flat so the accent can speak. This is the spine's one intentional moment: one accent carries the surface while the rest holds flat ground, and only where emphasis is useful. Readability is the limit, not ornament: "The ideal trademark is one that is pushed to its utmost limits in terms of abstraction and ambiguity, yet is still readable" (Bass, quoted in *The Guardian*, 30 October 2011).

### Canonical exemplars

- *The Man with the Golden Arm* (1955): one jagged arm, black on white. The Denver Art Museum's record of the poster: "Reducing the design to a single dominant symbol, Bass identified this film about drug addiction with a jagged arm thrusting sharply downward" (object 2007.111). The same arm organized the titles, where white bars drift and join into it, and the poster, the titles, and the advertising formed what the museum calls "the first visual identity program ... ever created for a motion picture".
- *Anatomy of a Murder* (1959): the title taken literally. Paper cut-outs on a uniform grey ground; the body comes apart, and each crew member is credited beside a separated part (Art of the Title, "Anatomy of a Murder"). One idea, no scene stills, no star portraits.
- Bell System (1969) and the AT&T globe (1983): one mark governs a whole identity system. The 1969 pitch covered signage, print, and outdoor advertising (The Marginalian, 23 July 2012), and the striated globe was meant to read as "a world girdled by information" (Logo R.I.P., "AT&T 'Globe'").

Compare to a 1950s poster that stacks three star portraits and two key scenes because each seemed important: every element is defended and none is heard. Hara's MUJI horizon is the opposite discipline: it withdraws the signal and leaves the viewer to supply it, while Bass concentrates the signal and gives the viewer one thing to hold.

### Failure mode

Competing accents, and the forced focal gesture. Several ideas share one surface, or none stands forward, so nothing carries the work: the poster with three heroes, the deck with four "key visuals", the opener in which every sentence weighs the same. The opposite violation invents emphasis where none was needed: a reference table or a config file given a hero accent, a log line styled like a title sequence, work that reads cleanly flat and gets dressed up instead. Bass violations give a surface many voices, no voice where one was needed, or a voice it does not need.

### Cross-domain

- *prose:* one governing image or claim per piece, named once; the other sentences support it, and a passage that needs no emphasis gets none.
- *code:* the module's organizing idea is visible in its name and top-level layout; no hero abstraction bolted onto code that already reads plainly.
- *design:* one accent per surface carries the hierarchy; type, color, and spacing hold flat ground around it; a data table earns no ornament.
- *decision:* choose the one idea the work is known for and make the rest serve it; refuse both the five-pillar strategy and the arbitrary flagship feature.

## Aicher

### Influence

Otl Aicher (1922-1991). German graphic designer and typographer; co-founder of the Hochschule für Gestaltung Ulm (1953); the Lufthansa identity with Development Group 5 (E5) at the HfG Ulm (from 1962); head of the visual design of the Munich Olympic Games (from 1966). The Rotis typeface family (1988). *Die Welt als Entwurf* (1991), in English *The World as Design* (1994).

### Concept

Coherent variation: establish a shared visual grammar that permits different expressions, rather than demanding identical execution. Aicher told the Munich organizing committee that consistency can be bought in two ways: "either as a visual system consisting of equal elements that leads to more or less great uniformity, or as a system with predominantly variable elements that leads to a 'kinship tie', each application sharing certain characteristics or origins" (quoted in Mark Holt, "The Rainbow Games", otl aicher 100, 2022). He built the second, the kinship approach: fix the relations, vary the instances. "free play is only possible when clear decisions are in place regarding the elements and rules of application"; "Only their strict application enables the full range of variations" (Holt, 2022). The unit is a grammar, not an inventory of assets: "it is not enough to make only words available, only to develop signs. one has to create a linguistic form, the visual and verbal language of the company", and that one language then speaks differently per medium: "the layout for a report is different from that of a catalogue" (*The World as Design*, 2nd ed., 2015, p. 163). Tolkien makes names and histories belong to one world, and Alexander makes the parts strengthen the whole; Aicher fixes the rules of form so that parts can differ and still read as one family.

### Canonical exemplars

- The Munich pictograms (1972): every sport drawn on one reference grid. "A checkered square serves as a reference for their development. The lines of the pictograms are constructed based on angles of 45° or 90°" (*The Sports Pictograms of the Olympic Summer Games from Tokyo 1964 to Rio 2016*, International Olympic Committee, 2017, p. 10). Montreal 1976 reused the set whole, "to ensure the continuity of the graphic symbols" (p. 11).
- The Munich colors and type (1972): seven colors plus white, with silver among them and light blue as the official color; red, gold, and black stayed out, too bound to the Berlin Games of 1936. Univers was set without big titles or bold contrasts, and the 1969 guidelines fixed emblem, palette, and type for every sponsor (Holt, 2022).
- Rotis (1988): one typeface family in four variants, from serif through semi serif and semi sans to sans; one voice at four volumes.

Compare to a brand kit that lists fixed assets and templates: it covers only what it lists, and the first unlisted surface invents its own language. Aicher's grammar generates the unlisted surfaces: a new sport, a new ticket, or a new sign stays in the family because the rules carry the identity.

### Failure mode

Uniformity and drift. Uniformity is the system of equal elements: every surface stamped from one execution until each page, ticket, and screen is indistinguishable, consistency bought by deleting difference. Drift is the absence of a shared grammar: each surface invents its own conventions, nothing recognizes anything else, and the identity suffers the "dilution and dissolution" Aicher warned against (Holt, 2022). Aicher violations either demand identical execution until every surface looks stamped, or let every surface invent its own language; both lose the family resemblance that lets surfaces read together.

### Cross-domain

- *prose:* fix one terminology and one voice across documents; a tutorial, a reference, and a changelog keep their own shapes, and the reader learns the terms once.
- *code:* shared conventions for errors, naming, and layout let each module express its own logic: one error type, one file skeleton, different internals.
- *design:* a grid and token system yields different screens; the spacing scale, type ramp, and color tokens stay fixed while each screen solves its own task.
- *decision:* publish one rubric and let teams reach different outcomes through it; comparable reasoning, instead of one mandated result or private criteria.
