# examples.md: 3 worked audits and 1 decision

Four terse examples. The first three run the audit flow, one per domain: artifact, audit table with all 16 anchors in rank order, synthesis, recommended fixes, and the fix with its re-check. The fourth runs decision mode on a fork. No visual example: each anchor's design line in `anchors.md` covers that domain.

## Example 1: prose (corporate-blog opener)

**Artifact**:
> Sure! In this post, we'll explore some really fascinating considerations around the topic of API design, which is, basically, an important topic in modern software development. There are many factors to consider, and the best approach often depends on your specific use case.

**Audit**:

| Anchor | Verdict | Citation | Fix |
|---|---|---|---|
| Alexander | fail | No thesis for the rest of the post to build on; each sentence stands alone | Open with the one claim the whole post develops |
| Feynman | fail | Side A: generic opener ("Sure!"), Latin-load ("considerations", "modern software development") | Saxon words; first sentence is the claim |
| Shannon | fail | Side A: generic opener; every sentence is predictable from the title, so the paragraph carries almost no information | Spend the first sentence on the claim the reader cannot predict |
| Hoare | fail | Side A: 50/50 decision hedge ("depends on your specific use case") | Name the rule; if there is none, do not write the post |
| Rams | fail | Side A: AI-flat prose; Side B: ceremony | Cut the framing paragraph; lead with the verdict |
| Parnas | N/A | Three sentences hold no fact likely to change | none |
| Tufte | fail | Three sentences and no fact; every word is framing | Keep only the words that carry information |
| Carmack | fail | No claim touches a real system: no API named, no example, no measurement | Tie the claim to one API the reader has shipped |
| Calvino | fail | Side A: hedge-stacks ("really fascinating", "basically"); heavy and vague at once | Drop every hedge; write one exact sentence |
| Simon | fail | Stops below the bar a post must clear: no usable claim, published as if done | Set the bar (one claim a reader can use) before publishing |
| Hara | fail | Every gap pre-filled with hedges; no room for the reader | Cut to one claim that invites the reader in |
| Tolkien | warn | "API design" is generic; section title would be load-bearing | Title the post for its load-bearing claim |
| Dijkstra | N/A | No chain of reasoning yet to check | none |
| Erickson | fail | Audience-blind ("modern software development") | Name who reads this and what they already know |
| Bass | fail | Side A: AI-flat prose; no sentence stands forward, in the one place emphasis matters most | Make the first sentence the one the reader remembers |
| Aicher | N/A | One paragraph; no family of surfaces to hold to a shared grammar | none |

**Synthesis**:
- No claim (Alexander, Feynman, Hoare, Tufte, Carmack, Simon, Tolkien, Bass): the post has nothing to say yet, so every sentence is framing.
- Hedging (Shannon, Rams, Calvino, Hara): the words go to the predictable and the non-committal.
- No reader (Erickson): the post addresses nobody in particular.
- Conflict: Rams says cut; Erickson says name the reader. Rams' own limit keeps what is useful, and naming the reader is useful, so that line stays.

**Recommend**: 1. Open with the position; if there is none, kill the post. 2. Cut every hedge and the framing around them. 3. Write for the reader who designs APIs, in their words.

**Fix**:
> Most APIs are too configurable. Default to one path; let callers pay for the second one only when they need it.

Re-check: every failed row passes except Carmack. The claim still names no API the reader has shipped, so the next draft adds one.

## Example 2: code (defensive nil + abstraction tower in TS)

**Artifact**:
```ts
class UserServiceFactoryBuilder {
  build(): UserServiceFactory {
    return new UserServiceFactory();
  }
}
class UserServiceFactory {
  create(): UserService { return new UserService(); }
}
class UserService {
  getUser(id: string): User | null {
    if (id === null || id === undefined || id === "") return null;
    const user = this.repo.find(id);
    if (user !== null && user !== undefined) { return user; }
    return null;
  }
}
```

**Audit**:

| Anchor | Verdict | Citation | Fix |
|---|---|---|---|
| Alexander | fail | The `null` return pushes a check into every caller; a local shortcut weakens the whole | Fail at the source so every caller stays simple |
| Feynman | fail | "Factory" / "Builder" jargon-load | Name the function for what it does |
| Shannon | fail | The nullable return merges "bad id" and "no such user" into one `null` the caller cannot tell apart | Keep the distinction: the type rejects bad ids, the throw reports the missing user |
| Hoare | fail | Side A: defensive nil-checks where TS strict rules them out | `id: NonEmptyString`; lean on the type |
| Rams | fail | Side B: abstraction tower (3 classes for 1 call site) | Collapse to a function |
| Parnas | fail | Side B: abstraction tower; three classes, and not one hides a decision likely to change | One function; the storage decision stays hidden in `repo`, where it already lives |
| Tufte | fail | Sixteen lines of scaffolding around one line of lookup | Keep the lines that carry the lookup |
| Carmack | fail | Side B: abstraction tower; two factory layers stand between the caller and the one `repo.find` that does the work | Call `repo.find` from one function |
| Calvino | warn | The triple `null` / `undefined` / `""` check is heavy and still imprecise | One exact type replaces three vague checks |
| Simon | warn | Two factory layers are effort spent on cases no caller has | Size the code to the one call site that exists |
| Hara | warn | Scaffolding fills the space; the interface is over-full | The empty, direct function is the vessel |
| Tolkien | fail | "FactoryBuilder" defers; commits to nothing | Name = what it does = `getUser` |
| Dijkstra | fail | Three return paths, two of them `null`; nothing in the text says when each one happens | Derive the body from its postcondition: a `User`, or a throw that carries the id |
| Erickson | fail | Silent null return on miss; caller cannot diagnose | Throw with the id; caller reads the message |
| Bass | warn | The factory classes put an architecture in the foreground of a plain lookup | Let the lookup be the whole shape |
| Aicher | N/A | One function; no family of modules to hold to a shared grammar | none |

**Synthesis**:
- Ceremony around one lookup (Feynman, Rams, Parnas, Tufte, Carmack, Simon, Hara, Tolkien, Bass): three classes stand where one function works.
- Distrust of the types (Hoare, Calvino, Dijkstra): checks for states the types already exclude, in control flow nobody can read.
- Silent miss (Alexander, Shannon, Erickson): `null` hides what failed and pushes a check onto every caller.
- Conflicts: none.

**Recommend**: 1. Collapse the three classes into one function. 2. Drop the nil-checks; let `NonEmptyString` carry the precondition. 3. Throw with the id instead of returning `null`.

**Fix**: *Given an injected* `repo: UserRepo` *and* `NonEmptyString` *(branded string at the type level):*

```ts
function getUser(id: NonEmptyString): User {
  const user = repo.find(id);
  if (user === null) throw new Error(`user not found: ${id}`);
  return user;
}
```

Re-check: every failed row passes.

## Example 3: decision (ADR with weighted matrix)

**Artifact**:
> ## Decision: Postgres vs MySQL
> Both Postgres and MySQL have merit. Postgres scores 8.2/10 on our weighted matrix (correctness 9, ecosystem 8, ops 7, cost 8, team familiarity 9); MySQL scores 7.8/10 (correctness 7, ecosystem 9, ops 8, cost 9, team familiarity 6). The recommendation depends on which factors you weight most heavily.

**Audit**:

| Anchor | Verdict | Citation | Fix |
|---|---|---|---|
| Alexander | fail | Each option is scored in isolation; nothing asks what the existing system and team need | Frame the pick by what the team already runs |
| Feynman | fail | Scores like "ecosystem 8" and "ops 7" name no mechanism | Say what happens: the team already runs Postgres in production |
| Shannon | fail | The deciding fact (the team runs Postgres) is one score among five, at the same weight as noise | Send the deciding fact alone, in words |
| Hoare | fail | Side A: 50/50 hedge | Name the load-bearing constraint |
| Rams | fail | Side B: 5-criterion scoring matrix | Two reasons suffice; drop the matrix |
| Parnas | warn | Treats the choice as all-or-nothing; says nothing about where it is contained or what would reopen it | Name the module that hides the database and the condition that would reopen the choice |
| Tufte | fail | Side B: twelve numbers encode opinions; the 0.4 gap between totals is noise | Drop the numbers; state the one reason |
| Carmack | fail | Opinions dressed as measurements; no score comes from a running system | Decide on the measured fact: years of Postgres operations |
| Calvino | warn | Decimal totals fake precision while the recommendation stays vague ("depends on which factors you weight most heavily") | One exact sentence: the pick and its cost |
| Simon | fail | Side B: weighted scoring matrix for a 2-option decision; analysis the decision cannot use | Decide on the one fact that clears the bar |
| Hara | fail | The matrix fills the space with false precision and withholds the one thing the team needs: a pick | Empty the scoreboard; give the pick |
| Tolkien | warn | Criteria names ("ecosystem", "ops") are defer-names | Name the actual property: "team has shipped X before" |
| Dijkstra | warn | States no outcome that must hold, so no score can show which option meets it | State what must hold (operable by this team), then show that Postgres meets it |
| Erickson | fail | Written for a committee that wants cover, not a team that needs a decision | Address the implementer; give them a pick |
| Bass | warn | Title and scores give both options equal weight; nothing stands forward | The title and the first line carry the pick alone |
| Aicher | N/A | One ADR; no series in hand to hold to a shared form | none |

**Synthesis**:
- No pick (Hoare, Calvino, Simon, Hara, Erickson, Bass): the ADR defers the decision it exists to record.
- Opinions dressed as measurements (Feynman, Rams, Tufte, Carmack): twelve scores stand in for one fact.
- The deciding fact buried (Alexander, Shannon, Parnas, Tolkien, Dijkstra): the team's Postgres experience is one score among five.
- Conflict: Rams says drop the numbers; Tufte says keep the evidence. Tufte's own limit keeps inconvenient evidence, so the one fact against the pick (MySQL's broader ecosystem) stays in the fix.

**Recommend**: 1. First line names the pick. 2. Drop the scoring matrix entirely. 3. Two reasons, one for and one against, not five weighted axes.

**Fix**:
> ## Decision: Postgres
> We pick Postgres. The team has 5 years of operational experience with it; switching to MySQL costs 6+ months of unfamiliar incident response. The trade-off: MySQL's ecosystem is broader for our planned analytics path, and we accept that cost.

Re-check: every failed row passes.

## Example 4: decision mode (throw or return `null`)

**Fork**: when `getUser` finds no user, throw an error that carries the id, or return `null`. Every caller passes an id from a signed session, so a miss means corrupt data, not an expected outcome.

**Table**:

| # | Anchor | Throw with the id | Return `null` |
|---|---|---|---|
| 1 | Alexander | pass: callers stay simple | fail: every caller must check for a case that means corrupt data |
| 2 | Feynman | pass | pass |
| 3 | Shannon | pass: the error says what failed, and for which id | warn: `null` says nothing came back, not why |
| 4 | Hoare | pass: the contract "returns a `User`" holds | warn: the contract holds only for callers who check |
| 5 | Rams | pass | pass |
| 6 | Parnas | N/A: no changeable decision at stake | N/A |
| 7 | Tufte | N/A: no evidence to present | N/A |
| 8 | Carmack | pass: the miss surfaces where it happens | warn: the miss surfaces later, far from its cause |
| 9 | Calvino | pass | pass |
| 10 | Simon | N/A: both cost the same to write | N/A |
| 11 | Hara | pass: warn withdrawn by Hara's limit; callers need the miss surfaced | pass: each caller decides what a miss means |
| 12 | Tolkien | pass: `getUser` returns a user or fails | warn: a `getUser` that returns no user breaks its name's promise |
| 13 | Dijkstra | pass: one exit path to reason about | warn: every caller carries a `null` path |
| 14 | Erickson | pass: the message tells the caller what to fix | fail: the caller of a silent `null` cannot diagnose it |
| 15 | Bass | N/A: no emphasis at stake in a lookup | N/A |
| 16 | Aicher | N/A: no family of modules in hand | N/A |

**Verdict**: throw with the id. Rival: return `null`. Deciding anchor: Alexander (1), the highest-ranked anchor where one option fails and the other does not; a `null` return pushes a check for corrupt data into every caller. Hara (11) favored the rival, and its own limit withdrew the objection: callers need the miss surfaced, so the freedom `null` leaves them is freedom they cannot use.
