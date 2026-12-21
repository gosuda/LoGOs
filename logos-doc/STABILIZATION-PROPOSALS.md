# Stabilization proposals and regression checks

Use [the priority tracker](https://github.com/gosuda/LoGOs/issues/665) for current status.
This guide pairs each proposed change with a way to tell whether it works.
Read it alongside the [build and compiler proposals](BUILD-PROPOSALS.md).

The observations refer to [b4d8070a](https://github.com/gosuda/LoGOs/commit/b4d8070a848b3e8ebf44c42a7cdd0e2691e567c8).
The two fixes in [#667](https://github.com/gosuda/LoGOs/pull/667) and [#670](https://github.com/gosuda/LoGOs/pull/670) have since merged.
Each heading links to the issue with source references and acceptance criteria.

## Evidence and limits

- **41 entries have local evidence.** The labels identify which part ran.
  A fixture result establishes what a checker accepted. A mutation result establishes what a test caught.
- **Nine entries marked Review** describe a gap or a proposed control. Reproduce the case before changing behavior.
- The baseline was built with `src/make.bash` on Linux amd64. Both drivers reported Go 1.27.5.
  The separate Go 1.27.3 installation provided controls and ran exported code.
  Repeat qualification with the required Go 1.27.2 oracle.
- Runtime and editor checks used temporary test overlays with the race detector.
  For the editor, controlled protocol messages and list output supplement real driver runs.
  Target-specific SSA tests and arm64 cross-builds do not establish native arm64 behavior.
- Rerun affected cases at the implementation revision. Keep [the project gates](../AGENTS.md)
  and compare cold, warm and forced execution for changes to caching.

## P0 · Protect source and restore checks

### [#615](https://github.com/gosuda/LoGOs/issues/615) Propagate a rejected corpus

**Shell.** With runner exit 1 and checker exit 1 the job step returned 0. A complete 14-cell fixture passed and the real checker rejected an omitted case after the change.

Keep the deliberate runner failure. Require the checker and each log writer to succeed. Retain all eight shell cases from [PR #667](https://github.com/gosuda/LoGOs/pull/667).

### [#617](https://github.com/gosuda/LoGOs/issues/617) Protect source files from debug output

**Driver.** Both drivers overwrote all six LoGOs suffix spellings, including variation selectors. A failed build also changed the destination. The `.go` control survived.

Apply `logosfile.Is` before either graph write. [PR #672](https://github.com/gosuda/LoGOs/pull/672) exercises existing and missing paths, a failed build and a completed JSON graph.

### [#619](https://github.com/gosuda/LoGOs/issues/619) Keep the frozen fixture intact

**Manifest.** Only 25 of 26 digests matched. Moving the destination recheck to its own test file restored all 26. A one-byte edit still failed.

Keep the unchanged v3 manifest and the three destination cases from [PR #670](https://github.com/gosuda/LoGOs/pull/670). The focused and full eject tests passed under `-race` with the split.

### [#616](https://github.com/gosuda/LoGOs/issues/616) Make the signed-shift check reach SSA

**Mutation.** The old overlay matched zero lines. Changing `return lane.signedRight, true` to `return lane.right, true` matched once. The unchanged SSA test passed. The mutation failed all eight signed cases across the amd64 and arm64 target configurations.

Share one mutation across both jobs. Preflight exact matches. Require a missing `ShiftAllRightInt16x8` or `ShiftAllRightInt32x4` diagnostic and run the later checks on each native host.

### [#620](https://github.com/gosuda/LoGOs/issues/620) Restore the region ownership check

**Mutation.** The script stopped at its old blob pin. With `GOEXPERIMENT=logosarena`, the original ownership test passed. With the reviewed transform, all ten runs reported a published root in a reusable pool.

Share the reviewed transformation and expected bytes. Verify exactly one detachment moved. Keep the diagnostic check and reject unrelated failures. Repeat on native arm64.

## P1 · Preserve results and forward progress

### [#618](https://github.com/gosuda/LoGOs/issues/618) Route both sides of a move

**Git fixture.** Moving unchanged SSA and cgo inputs into docs omitted required jobs. A quoted non-ASCII path also skipped cgo.

Share a NUL-delimited list from `git diff --no-renames --name-only -z`. Check both move directions, newline names and a README-only control. Propagate Git failures.

### [#646](https://github.com/gosuda/LoGOs/issues/646) Separate the reference from the candidate

**Fixture.** Using the same Go installation for both roles left the acceptance fixture green.

Resolve each tool and installation root. Reject aliases of one installation. Keep a control with two independent installations.

### [#647](https://github.com/gosuda/LoGOs/issues/647) Compare effective build targets

**Fixture.** A candidate-only change to `GOARCH=arm64` still passed. A child inherited a target setting missing from the recorded overrides.

Build the child environment explicitly. Compare the effective target, experiment settings and build flags. Fail a single-row change.

### [#648](https://github.com/gosuda/LoGOs/issues/648) Preserve independent repeat logs

**Fixture.** Reusing the first attempt’s log paths passed for both lint tools. Duplicate modes could also reuse an output path.

Give each attempt distinct outputs. Reject duplicated modes and aliased files. Accept equal bytes in independent files.

### [#649](https://github.com/gosuda/LoGOs/issues/649) Check complete test event streams

**Fixture.** Eight expected test pairs from a different package passed. Appending a package or build failure also passed.

Validate package identity, event order, multiplicity and final success. Reject truncated JSON with the failing record identified.

### [#622](https://github.com/gosuda/LoGOs/issues/622) Check allocation products at their actual width

**Native and eject.** For `T ~uint8`, 16 times 16 produced length and capacity zero. Concrete LoGOs caught overflow. A generic 15 times 16 produced 240 and the `uint16` control produced 256.

Check integer type sets and parenthesized calls. Evaluate each operand once. Keep ordinary Go wrapping and locally defined functions named `make` unchanged.

### [#626](https://github.com/gosuda/LoGOs/issues/626) Finish a stage after a callback exits

**Runtime.** All four callbacks ran their exit defers. Each consumer was still blocked 500 ms later. A standalone child that called `runtime.Goexit` joined.

Account for every admitted input on every exit path. Use one item at limit one. Assert completion, released capacity and correct disposal.

### [#625](https://github.com/gosuda/LoGOs/issues/625) Separate ownership from user errors

**Native and eject.** A bare `rt.ErrNotOwned` survived ordinary map and filter but disappeared in both ordered and unordered groups. The wrapped error survived in all six cases.

Carry ownership separately from callback errors. Require the same error identity across ordinary and grouped calls. Keep the borrowed-value and disposal controls.

### [#658](https://github.com/gosuda/LoGOs/issues/658) Preserve the first ordered failure

**Runtime.** In ten controlled schedules each, parent cancellation displaced an already recorded child error or panic. The source was blocked until cancellation.

Define the transition that records the first failure. Test both orders and preserve the original panic stack when the child wins.

### [#627](https://github.com/gosuda/LoGOs/issues/627) Keep context callbacks outside the group lock

**Runtime.** A context whose `Done` calls `WaitAbandoned` blocked both an empty join and a failed child. Captured stacks reached the same mutex.

Move external context calls outside the lock. Check completion again when registering a wakeup. Cover cancellation before, during and after registration.

### [#628](https://github.com/gosuda/LoGOs/issues/628) Keep panic capture and rendering reliable

**Runtime.** With `panicnil=1`, a nil panic disappeared in a child and four stages. Default-mode controls passed. A typed nil error and a panicking Stringer each caused a second panic during rendering.

Track abnormal exit independently of a recovered value. Distinguish `Goexit`. Preserve the stack and bound formatting failures without replacing the original payload.

### [#652](https://github.com/gosuda/LoGOs/issues/652) Invalidate stale edits across all documents

**Editor.** Four stale edits survived across `.go` and `.lgo` when the second file changed or the first was reopened at the same version. Fresh and unrelated edits passed.

Track document lifetimes and versions for every target. Reject the entire stale edit before applying any part.

### [#653](https://github.com/gosuda/LoGOs/issues/653) Reject delayed diagnostics and clear old warnings

**Editor.** A version 1 message appeared as version 2. A delayed clear erased current diagnostics. After 4,097 publications, the first closed URI received zero clears.

Validate source generation before merging updates. Retain enough information to clear previously published warnings after eviction.

### [#631](https://github.com/gosuda/LoGOs/issues/631) Keep cached vet facts and diagnostics consistent

**Driver.** Removing only the diagnostic index left facts intact. The next vet run changed from exit 1 with a printf diagnostic to exit 0 without it.

Treat an incomplete pair as a miss. Preserve a genuine empty diagnostic stream. Recheck after an interrupted write.

### [#632](https://github.com/gosuda/LoGOs/issues/632) Include excluded files read by vet

**Driver.** A misplaced `//go:debug` in a build-excluded file passed warm `vet -directive`. A fresh cache returned 1.

Include files visible to the analyzer in its cache identity. Test an ignored-file-only edit and a genuinely unrelated edit.

### [#639](https://github.com/gosuda/LoGOs/issues/639) Replay the same filesystem observations

**Driver.** After input removal, a symlink followed by `..`, newline paths and directory changes still produced cached passes. Forced runs failed. Space-name controls invalidated.

Preserve the actual resolution path. Mark an incomplete observation stream unusable. Check serial and parallel replay with the same input set.

### [#633](https://github.com/gosuda/LoGOs/issues/633) Require real rows for coverage profiles

**Driver.** A cached `-coverpkg` run wrote only the profile header. Forced execution wrote rows for both covered packages.

Distinguish a validity marker from a materialized profile. Compare normalized rows with `-count=1` after both request orders.

### [#634](https://github.com/gosuda/LoGOs/issues/634) Wait for all coverage action IDs

**Review.** An early test-cache lookup can inspect dependencies of another action before the graph joins those producers.

Hold one disjoint coverage producer behind a barrier. Skip early reuse until its ID is final. Check both schedules under `-race`.

### [#635](https://github.com/gosuda/LoGOs/issues/635) Use overlay bytes during coverage

**Driver.** The ordinary build returned the overlaid value 2. The covered build returned disk value 1. An overlay-only source worked normally and failed with coverage.

Instrument the same backing bytes that the build hashed. Preserve logical paths for diagnostics and profiles.

### [#637](https://github.com/gosuda/LoGOs/issues/637) Refresh external cgo settings

**Driver.** Changing resolver output left the warm binary returning 1 with zero resolver calls. A clean build returned 2.

Account for the effective pkg-config arguments before archive reuse. Verify unchanged inputs still permit reuse and a resolver failure cannot supply stale output.

### [#638](https://github.com/gosuda/LoGOs/issues/638) Key compiler flag checks by invocation

**Driver.** One driver with two target prefixes returned yes, yes, yes for A, B, A. A fresh B correctly returned no. Only A was probed with the shared cache.

Include meaningful prefix and target arguments in both cache keys. Keep transient launch failures inconclusive. Test concurrent callers and retry.

### [#641](https://github.com/gosuda/LoGOs/issues/641) Resolve CPU tags before selecting files

**Driver.** With `GOAMD64=v3` and `target_cpu = "baseline"`, metadata reported v1 while the running binary printed the v3 root and dependency markers. The arm64 cross-build also selected higher-level files than its metadata.

Compute tool tags from the resolved level before loading packages. Compare `list`, embedded markers and metadata for baseline, deterministic and native policies, cold and warm.

### [#623](https://github.com/gosuda/LoGOs/issues/623) Bind generated operations to builtins

**Native and eject.** A reduction on `[3, 1]` called user callbacks named `min` and `max`. It printed `99 99 2` instead of `1 3 0`. A package-level `len` also changed const-slice bounds behavior.

Generate builtin references independent of lexical bindings. Require zero callbacks and identical bounds checks with and without shadowing.

### [#624](https://github.com/gosuda/LoGOs/issues/624) Handle defined float lanes consistently

**Compiler.** Builtins, aliases and comptime controls passed. Defined lanes failed in ordinary builds, SIMD builds and export. The compiler reported an invalid `Lane32` argument to `Float32bits`.

Convert to the underlying lane type at bit conversion and restore the declared type on output. Compare exact bits for defined 32-bit and 64-bit lanes.

### [#642](https://github.com/gosuda/LoGOs/issues/642) Make late export failures retryable

**Review.** A helper or formatting failure after the first copy can leave a partial destination that blocks a retry.

Stage the complete tree before publication. Inject a late failure for absent and empty destinations. Preserve unrelated user files and allow an immediate retry.

### [#655](https://github.com/gosuda/LoGOs/issues/655) Require complete editor list results

**Editor.** A controlled process emitted a dependency prefix without the root. The loader returned no error. An identical retry returned null until invalidation.

Validate process completion and requested roots before caching. Keep usable partial diagnostics separate from reusable results. Retry the same input after a failed producer.

### [#654](https://github.com/gosuda/LoGOs/issues/654) Keep one current result per live package

**Editor.** A reopened document received old hints after a sibling changed. Loading packages A and B then requesting A caused a third list call, including with the real driver.

Retire closed generations. Reuse complete per-package results while their inputs remain current. Check invalidation on sibling changes and alternating requests.

## P2 · Strengthen boundaries and release checks

### [#643](https://github.com/gosuda/LoGOs/issues/643) Clean up failed export variants

**Review.** Inactive variant directories and state are cleaned after successful helpers. A fatal exit can bypass that path.

Register cleanup at creation. Fail the second helper in a subprocess and inspect the isolated temporary root for both variants and their state.

### [#644](https://github.com/gosuda/LoGOs/issues/644) Verify formatting convergence

**Review.** The last permitted rewrite can return success without a final clean listing.

After the last rewrite, list once more. Simulate a formatter that never converges and one that converges at the limit. Return the remaining filenames on failure.

### [#645](https://github.com/gosuda/LoGOs/issues/645) Export linked dependency roots

**Review.** Inactive discovery accepts a linked module root. A walk starting at a symlink can visit only the root link.

Resolve the permitted root once. Compare a local replacement with its real directory, including embedded data and tagged sources. Keep nested directory links outside the traversal.

### [#662](https://github.com/gosuda/LoGOs/issues/662) Preserve comments inside SIMD expressions

**Native and eject.** All seven comment markers between operands or delimiters disappeared during export. The external-marker control and both programs’ results passed.

Carry comments through expression rewriting. Check marker count and order independently of program output and formatting.

### [#636](https://github.com/gosuda/LoGOs/issues/636) Identify edits during a covered build

**Driver.** A wrapper edited the source immediately after instrumentation. The fork returned a cache-read error. A clean retry returned the new value 2 and a repeat agreed.

Surface a typed source-change result before generated-file lookup. Name the changed path. Verify a retry does not consume the abandoned output.

### [#663](https://github.com/gosuda/LoGOs/issues/663) Define coverage for LoGOs test packages

**Driver.** All three fixtures passed ordinary tests. Go produced three profile rows. Compatible `.lgo` reported a mixed package. The native case failed in `cover` at `?`.

Instrument lowered source and map rows to original paths. Until supported, report the limitation consistently. Check both coverage flags, test counts, source bytes and profile inspection.

### [#640](https://github.com/gosuda/LoGOs/issues/640) Reject explicitly empty optimization tiers

**Driver.** Both drivers accepted `-O=`, an empty argument and an empty final override. They emitted binaries. A nonempty invalid level failed.

Represent omission separately from an empty string. Validate each supplied value. Keep omission, valid repetition and precedence controls.

### [#661](https://github.com/gosuda/LoGOs/issues/661) Check SIMD limits before multiplying

**Checker.** Synthetic arrays of 2^61 64-bit lanes or 2^62 32-bit lanes missed the oversized diagnostic for addition and reduction. No large array was allocated.

Compare lane count with the byte limit divided by lane width. Keep boundary diagnostics and 32-bit word-lane controls. Test object generation separately if relevant.

### [#621](https://github.com/gosuda/LoGOs/issues/621) Check the vector cycle’s own preemption path

**Review.** A collection between kernel repetitions can satisfy the existing stress test without exercising a check on the vector cycle.

Locate the cycle by its vector store. Verify rescheduling and memory flow after rejoining. Remove only its check in a negative control and keep the outer checks.

### [#629](https://github.com/gosuda/LoGOs/issues/629) Report late children even if the timer runs late

**Review.** A child can finish after its deadline and leave the tracked set before a delayed callback inspects it.

Hold the timer, advance a controlled clock, finish the child and release the timer. Report exactly once with the spawn position. Check completion before the deadline too.

### [#630](https://github.com/gosuda/LoGOs/issues/630) Preserve roles in long concurrency reports

**Review.** Trimming positions to fit the 4,000-byte pipe record can lose the spawn site or all positions.

Measure escaped bytes including the newline. Round-trip lengths 3,999 through 4,001 and multibyte paths. Preserve atomic writes. Disable edits if the required location cannot be represented.

### [#660](https://github.com/gosuda/LoGOs/issues/660) Reject invalid group receivers before submission

**Runtime.** Zero-value `Go` and `GoNested` passed nil contexts to callbacks. Joining a copied group and the original ended the isolated process with an unheld-slot error.

Document pointer ownership. Reject a zero or copied receiver before accepting work or releasing a slot. Keep normal construction and repeated-join controls.

### [#659](https://github.com/gosuda/LoGOs/issues/659) Release finished iterator state

**Runtime.** Across five repetitions, retaining the iterator kept two of three payloads after completion and three after a break or consumer panic. Releasing it cleared the weak references. Strong controls stayed live.

Clear callbacks and discarded result slots after join without changing disposal. Keep the iterator live in the test. Report reachability separately from collection timing.

### [#656](https://github.com/gosuda/LoGOs/issues/656) Map internal and external test buffers

**Editor.** The real list driver mapped `a.lgo`. Both test files were absent from the mapping and the reported missing set.

Request and associate the correct test variants. Exercise hover, definition and diagnostics after unsaved edits in the package and its external tests.

### [#657](https://github.com/gosuda/LoGOs/issues/657) Use the negotiated hover format

**Editor.** Plaintext clients lost the preview when backend text existed. A null response produced Markdown instead. Both Markdown controls passed.

Compose the backend content and preview in the negotiated format. Preserve the request ID and handle empty, plaintext and Markdown results.

### [#650](https://github.com/gosuda/LoGOs/issues/650) Validate the lint record before counting it

**Fixture.** A constructed diagnostic with an empty span and missing provenance and autofix fields counted as a finding.

Apply the versioned diagnostic schema to lint output. Require all six span integers and the other mandatory fields. Keep a valid warning control.

### [#651](https://github.com/gosuda/LoGOs/issues/651) Detect an omitted self-append

**Fixture.** The semantic package passed with the append deleted. Adding `len(xs) == 2*n` kept the original green and caught the omission at `n=1` on both fork drivers and upstream Go.

Check the length before comparing both halves. Exercise capacity reuse and forced growth. Keep zero length and the no-op mutation.

### [#664](https://github.com/gosuda/LoGOs/issues/664) Qualify relocated SDK archives

**Review.** The release guide distinguishes one native smoke test from five inspected cross-builds. The other hosts remain unverified.

Extract the exact archive under a path with spaces, relocate it and rebuild. Check the chosen drivers, local tools and exported program. Remove one required tool in a control. Report native, emulated and inspected results separately.

## How to verify a change

1. Keep a minimal case and an independent control. Record the commit, tool versions, target, flags and cache state.
2. Require the expected diagnostic or observable value. A timeout or unrelated setup error leaves the result inconclusive.
3. Build fresh tools for compiler, runtime and driver changes. Run the regression before and after the change with cached test results disabled.
4. Add the result to the corresponding issue. Retain the negative control if a check is replaced or moved.
