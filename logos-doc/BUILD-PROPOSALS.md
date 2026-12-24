# Build and compiler proposals

Use this guide to choose a change and a test that would catch a wrong implementation.
The [priority tracker](https://github.com/gosuda/LoGOs/issues/462) owns the order and
status of the work. The links below cover the issues open on 20 December 2026.
They describe proposals, not features of the [Go 1.27.5 base](../VERSION).

**Requires** names an implementation prerequisite. **Compare with** names a
control for evaluating a change, not a reason to wait before prototyping.
Where a pull request is linked, review that work before opening another one.

For both `go` and `logos`, compare the observable result with a clean build.
Keep Go language semantics, command text, and the ejection contract intact.
Use the [project gates](IMPLEMENTATION.md#g2-environment-and-gates) for each
change. Apply [G6](IMPLEMENTATION.md#g6-optional-speed-implementations-no-feature-cuts)
before attributing a speedup to the fork. A smaller cache is not a win if the
next build spends more time recovering the work.

## P0: protect correctness and shared inputs

### [#447](https://github.com/gosuda/LoGOs/issues/447) Count each stored file once

[PR #465](https://github.com/gosuda/LoGOs/pull/465). Share one read-only account of
managed, protected, and unmanaged bytes between diagnostics and scheduled trims.
Count action records separately from payloads. Two actions can share a payload,
and two paths can identify one file. Report logical and allocated bytes separately.

Compare the scan with filesystem block counts for hard links, executable
directories, and protected aliases. Check that scans neither refresh timestamps
nor follow symlinks. A missing root must stay absent. A partial scan must not
replace a complete snapshot or authorize removal.

### [#442](https://github.com/gosuda/LoGOs/issues/442) Reserve free space before optional archive writes

[PR #468](https://github.com/gosuda/LoGOs/pull/468). Account for pending writes on
the cache volume before hashing. Recheck large or growing inputs. An unknown
reading is not zero. Preserve mandatory exports, verification, and external caches.
The [Go development implementation](https://github.com/golang/go/blob/6366987819ac8781ddf9f5108fba8a8b18eb2174/src/cmd/go/internal/cache/cache.go#L1252-L1278)
checks after hashing, so it cannot establish the no-read property.

First show that each test reader counts a real hash pass, including when
`io.Copy` selects `WriteTo`. Then require zero reads and no dangling index on
refusal. Fill a bounded volume, read a required `list -export` archive, release
space, and check that the next build can populate the cache again.

### [#425](https://github.com/gosuda/LoGOs/issues/425) Separate importer inputs from linker inputs

[PR #466](https://github.com/gosuda/LoGOs/pull/466). Key importers on complete
export data, including `__.LOGOS` and `comptime` facts. Links still depend on
objects. Use the same ordered transitive `.syso` files for cgo import discovery,
key construction, and mid-build input validation. Fall back to the full content
identity when the archive format is unknown.

Change a private, non-inlined function. The caller should relink and produce the
new result without recompiling unchanged importers. Change an inline body, a
template, or a transitive `.syso` and compare the warm build with a clean one.

### [#421](https://github.com/gosuda/LoGOs/issues/421) Preserve methods reached through saved reflection functions

[PR #470](https://github.com/gosuda/LoGOs/pull/470). Mark the reachable function
values for `reflect.Value.Method` and `MethodByName`. A method name in type
metadata is not proof that the linker retained its code.

Use separate executables for indexed and named lookup. Check the returned values
with and without inlining. Remove each mark independently: only the matching
indirect call should fail. A direct literal lookup must still prune unrelated
bodies. Keep the WebAssembly reflection and JSON checks.

### [#457](https://github.com/gosuda/LoGOs/issues/457) Preserve archives owned by cache providers

[PR #467](https://github.com/gosuda/LoGOs/pull/467). Rename only a file owned by
the current work directory. Copy an external provider's file, even when its path
shares a prefix with the work directory. Preserve the setgid copy rule.

Delay a second consumer until installation finishes. Require identical bytes at
both paths, unchanged provider permissions, and a successful delayed compilation.
Include an empty work directory setting and a sibling with a similar name.

### [#419](https://github.com/gosuda/LoGOs/issues/419) Preserve live locations across register spills

[PR #469](https://github.com/gosuda/LoGOs/pull/469). In `OpStoreReg`, update every
slot that contains the source register. Skip absent, stack-only, and unrelated
locations without stopping the scan. Keep other valid registers.

Reverse the slot order and check the same locations. Inspect an optimized,
inlined spill in the emitted DWARF and compare machine instructions. Use this
correction alone as the baseline for location-list sharing.

## P1: avoid repeated work

### [#431](https://github.com/gosuda/LoGOs/issues/431) Reclaim one-use cache outputs before reused archives

**Requires #447.** Rank eligible outputs by reclaimable bytes. Preserve age-based
cleanup. Recheck readers and hard links immediately before removal. Coordinate
one sweep per cache. A generation timestamp is not an exact use count.

Exercise long-lived readers, shared payloads, mixed toolchain versions, branch
changes, and interrupted sweeps. Compare freed blocks, recompilations, and tail
latency with age-only cleanup before choosing thresholds.

### [#449](https://github.com/gosuda/LoGOs/issues/449) Bound optional writes by reusable bytes

**Requires #447. Compare with #431 and #442.** Use a bounded history and count
reservations as well as retained files. Keep hits free of admission locks.
Mandatory writes stay available and low free space takes precedence over budget.

Race two writes that fit separately but not together. Compare eviction alone
with eviction plus admission on the same trace. A growing trim target is not a
bound on the next write.

### [#452](https://github.com/gosuda/LoGOs/issues/452) Make standard archives independent of path trimming

Limit reuse to canonical `GOROOT` packages. Make compiler and assembler paths
symbolic before sharing keys. Keep overlays, modules, targets, instrumentation,
and tool identities distinct.

Build `runtime` and `runtime/cgo` cold in both modes. Require identical archives
before testing warm reuse. Inspect final debug paths as well as build IDs.
See [Go's archive comparison](https://github.com/golang/go/blob/6366987819ac8781ddf9f5108fba8a8b18eb2174/src/cmd/go/testdata/script/build_cache_trimpath.txt#L1-L41).

### [#418](https://github.com/gosuda/LoGOs/issues/418) Omit imported generic bodies only with a known owner

After inlining and wrapper generation, suppress a definition only when another
archive must supply it. Keep local ownership obligations, closures, shared builds,
unusual shapes, and LoGOs templates intact.

Distinguish definitions from undefined references with `go tool nm`. Exercise a
missing owner, promoted methods, and closures through Go, LoGOs, and ejected Go.
Measure generated bodies separately from wrapper savings.

### [#432](https://github.com/gosuda/LoGOs/issues/432) Deduplicate test input events within a directory interval

Keep a bounded set of operation and name pairs under the logger lock. Always
record directory changes. Clear the set on each change and at the start of each
logging session. Keep `Open` and `Stat` distinct and preserve the log format.

Repeat a relative name across directories and reopen the logger in the same
process. Each first occurrence must survive. Test the memory bound and compare
cache invalidation with the original log.

### [#453](https://github.com/gosuda/LoGOs/issues/453) Save only test inputs needed for replay

**Compare with #432.** Construct a compact log during hashing. Preserve event
order, environment reads, and directory transitions. Retain a path if a symlink
can bring it inside the root later, or decline to compact that log.

Replay old and compact logs, retarget an external symlink into the root, and
compare with an uncached test. Measure the gain after producer deduplication.

### [#437](https://github.com/gosuda/LoGOs/issues/437) Reuse validated C compiler IDs across builders

Read the existing record as terminated path and stat pairs followed by a
fixed-size ID. Validate the final separator, advance by pairs, and remember a
valid disk hit in the builder. Preserve the record format and fresh-probe path.
The [Go reader](https://github.com/golang/go/blob/6366987819ac8781ddf9f5108fba8a8b18eb2174/src/cmd/go/internal/work/exec.go#L3406-L3420)
illustrates the pair stride.

Count probes across two builders for one and two executables. An intact record
must prevent the second probe. A missing or changed executable, malformed pair,
or damaged terminator must force a fresh probe.

### [#455](https://github.com/gosuda/LoGOs/issues/455) Remember a validated result under the missing link key

On a validated binary-content hit, record the missing link-action association.
Preserve the original age, input validation, and coverage handling. Do not copy
the executable or save the rendered cache-hit message.

Change a diagnostic-only flag and repeat the request. Count actual links and test
executions. Change an input, expire or clean the cache, and test `-count=1`,
coverage, and a missing reference.

### [#441](https://github.com/gosuda/LoGOs/issues/441) Admit large run executables only after reuse

**Requires #449.** Run the first large `go run` or `logos run` result from the
work directory. Charge repeats to the shared admission budget. Keep archive
reuse, executable names, tool execution, installations, and explicit outputs intact.

Compare distinct edits, identical launches, and alternating revisions. Measure
links, retained blocks, and first and second launch latency together.

### [#420](https://github.com/gosuda/LoGOs/issues/420) Check DWARF sharing against the spill fix alone

**Requires #419.** Compare [PR #471](https://github.com/gosuda/LoGOs/pull/471) with
its direct base, [PR #469](https://github.com/gosuda/LoGOs/pull/469). Group before
liveness. A hash identifies candidates; compare ordered SSA values and piece
sizes before sharing. Exclude independent `OpVarDef` slots and unnamed variables.
Share completed lists read-only while keeping distinct variable identities.

Compare fixed-path archives and decoded inline locations. Vary piece order and
size. Measure pass time, total compilation, allocations, and runtime separately
on the three workloads in the issue, with a DWARF-disabled control. Byte parity
on one sample does not prove a speedup.

### [#424](https://github.com/gosuda/LoGOs/issues/424) Detect reflection-driven binary growth offline

Build matched literal and runtime lookups with a known unused payload. Check
both method execution and the presence or absence of the relevant code symbols.
Keep this control independent of any change to linker heuristics.

Change only the lookup form. Attribute growth to the retained method bodies,
not to total binary size alone. Keep inputs local and repeatable.

### [#422](https://github.com/gosuda/LoGOs/issues/422) Distinguish iterator reachability from invocation

**Requires #421. Compare with #424.** Do not let an unused reflection iterator
alone imply a dynamic lookup. Keep conservative retention for ambiguous,
generic, interface, saved-value, and plugin paths.

Pair an unused iterator with one saved and invoked later. Require successful
calls in the second program and check which bodies disappear in the first.

### [#428](https://github.com/gosuda/LoGOs/issues/428) Skip wrapper requests for non-interface shapes

Filter at the request site. Preserve interface shapes, instantiated methods,
runtime dispatch, and method expressions. Keep generic-body ownership separate.

Count requests and definitions, then run embedded value, pointer, generic,
interface, and reflective calls with both inlining settings. Hold #418 constant.

### [#450](https://github.com/gosuda/LoGOs/issues/450) Share only equivalent promoted method wrappers

For pointer receivers, match the qualified method, receiver mode, dereference
count, and byte adjustment. Preserve nil checks at offset zero. Exclude embedded
pointers, interfaces, bound values, and value receivers.

Test equal short names from different packages, nil outer pointers, nonzero
offsets, reflection, method expressions, and generic dictionaries. Measure
wrapper counts separately from #418 and #428.

### [#459](https://github.com/gosuda/LoGOs/issues/459) Reuse cgo generation and native compilation separately

**Compare with #449.** Consult intermediate entries only after a package miss or
when extra outputs are required. Include compiler prefixes, target, flags,
overlays, real headers, and generated `_cgo_export.h` in the relevant keys.
If dependencies cannot be enumerated, compile normally.

Change Go code outside the generator inputs, one C source, a nested header, and
the `zig cc` prefix separately. Compare each result with a clean build. Require
no intermediate restoration on a full hit. Count retained bytes before rollout.

## P2: improve specific workloads

### [#451](https://github.com/gosuda/LoGOs/issues/451) Reuse unaffected dependency facts in vet and fix

Limit the change to standalone analysis. Keep both test roots. Reuse ordinary
facts only when substituting a test variant preserves type identities, imports,
and analyzer inputs. Do not change `go test` linking.

Compare diagnostics and fixes with the full graph. Include an external test and
a test-only declaration that changes a dependency. Count analyzer runs and
retained facts as the graph grows.

### [#454](https://github.com/gosuda/LoGOs/issues/454) Validate independent test inputs concurrently

**Compare with #432 and #453.** Resolve directory transitions serially. Use a
bounded queue for independent reads and combine results in log order. Keep
small logs serial.

Make a later failing read finish first. Require the serial digest, first error,
and trace order. Include repeated relative paths, freshness cutoffs, missing
files, symlinks, environment reads, and cancellation.

### [#426](https://github.com/gosuda/LoGOs/issues/426) Start importers only after export data is final

**Requires #425.** Separate export readiness from object completion. Keep one
producer. Publish final symbol indexes and LoGOs facts before readers start.
Wait for the completed object before linking.

Delay the backend, then exercise failure, cancellation, and input changes.
No speculative result may become reusable. Check the final program against a
serial build and measure overlap separately from export-key reuse.

### [#427](https://github.com/gosuda/LoGOs/issues/427) Clear only modified source-position maps

Record each submap on its first write. Reuse the dirty list and invalidate the
cached lookup on clear. Preserve sparse storage and line identity.

Compare repeated writes, alternating files, and empty clears with a reference
map. Count reset work on a sparse input. Check source positions and generated
instructions at fixed paths.

### [#439](https://github.com/gosuda/LoGOs/issues/439) Move link-only VCS stamps out of compilation keys

Keep compiler-visible settings in the compile key. Key the linker on the exact
metadata it consumes. Cover the installed-target shortcut and diagnostic replay.
This is a local proposal: [Go still includes module information in the compile key](https://github.com/golang/go/blob/6366987819ac8781ddf9f5108fba8a8b18eb2174/src/cmd/go/internal/work/exec.go#L301-L321).

Make an empty commit and an unrelated dirty edit. Check `go version -m` for a
new stamp without recompiling `main`. A source edit must still recompile it.

### [#460](https://github.com/gosuda/LoGOs/issues/460) Stop priming a discarded bootstrap cache

Preserve required stages, profile preprocessing, experiment-specific convergence,
both drivers, and target tools. Remove only work whose output bootstrap discards.

Compare minimum bootstrap, stable, development, changed-experiment, and cross
builds. Count work and bytes across `make.bash`, the first build and test, and
the no-rebuild gate. Do not count deferred work as a saving.

### [#443](https://github.com/gosuda/LoGOs/issues/443) Measure CI cache transfers before removing them

Compare the producer and each consumer on the same revision and runner class.
Separate restored hits from entries created during the job. Include compression,
transfer, extraction, runner minutes, and the critical path.

Remove all transfer stages together only for suites with no net benefit. Preserve
the toolchain tree, `nopath`, and the tests each job executes. Repeat after #460
changes the producer. Do not change developer cache defaults.

### [#448](https://github.com/gosuda/LoGOs/issues/448) Coalesce identical cold archive builds

After dependencies finish, elect one producer per eligible local action ID.
Keep warm hits lock-free. Recheck the cache after acquiring ownership. Both
producer and waiters must revalidate inputs and recompute the key on drift.
Exclude cgo, forced, verification, external-cache, and extra-output builds.

Synchronize two, four, and eight processes. Count actual compilations. Change an
input while a waiter sleeps, kill a producer in isolation, cancel a waiter, and
refuse cache admission. Require clean-build parity and bounded release of locks.

### [#423](https://github.com/gosuda/LoGOs/issues/423) Prove local lookup names before pruning methods

**Compare with #421 and #424.** The [constant test](https://github.com/golang/go/blob/6366987819ac8781ddf9f5108fba8a8b18eb2174/src/cmd/compile/internal/walk/expr.go#L1126-L1149)
does not prove that a local definition dominates a use. Select a named relocation
only when a single constant reaches the lookup. Preserve evaluation order and
conservative behavior on reassignment, capture, aliasing, and indirect calls.

Run both `reflect.Type` and `reflect.Value` lookups. If one branch can change
`M` to `N`, both must remain callable. Only the proven case may lose unrelated
code. Repeat with and without inlining.

### [#429](https://github.com/gosuda/LoGOs/issues/429) Schedule backend work by existing IR node counts

Use a count from an existing traversal of the intermediate representation.
Preserve worker limits, closure ownership, randomized race scheduling, and
deterministic output. Do not add a traversal solely to rank functions.

Compare functions with equally long statement lists but different nested work.
Check exactly-once compilation and byte parity. Measure worker idle time and CPU
on the Go parser and an uneven workload at fixed parallelism.

### [#438](https://github.com/gosuda/LoGOs/issues/438) Use the resolved build mode consistently

Use the effective target mode for both link identity and embedded metadata.
Preserve real differences in PIE, instrumentation, target, and non-main modes.

Compare default and explicit modes on ordinary and default-PIE targets. Check
binary bytes, embedded settings, and actual link invocations. Explicit `exe`
is not equivalent to the default on every platform.

### [#444](https://github.com/gosuda/LoGOs/issues/444) Release only replay-owned build caches

If the caller supplies no `--cache-root`, allocate one temporary tree per replay.
Keep driver caches separate and reuse them across cases. Wait for child processes
before cleanup. Never delete explicit caches, module downloads, or reports.

Run concurrent, failed, and interrupted replays. Check reuse across repetitions
and use sentinels in caller-owned and sibling directories to detect excess removal.

### [#446](https://github.com/gosuda/LoGOs/issues/446) Explain a cache miss from two explicit traces

Compare grouped fingerprints without saving automatic history. Do not record raw
file contents, environment values, flag payloads, or absolute paths. Without a
matching prior trace, explain only the observed lookup.

Distinguish package and link hits, installed targets, forced bypasses, missing
indexes, truncated payloads, invalid IDs, and auxiliary work. Compare cold,
unchanged, and A/B/A traces with actual tool calls. Verify that tracing leaves
build IDs and diagnostics unchanged and writes nothing by default.

## P3: establish evidence before expanding scope

### [#440](https://github.com/gosuda/LoGOs/issues/440) Skip empty compiler diagnostic records

Change only the local compiler `stdout` subkey. A silent rebuild must invalidate
an earlier warning under the same key. Leave linker output, coverage sentinels,
verification, and provider protocols alone.

Alternate warning, silence, and warning. Race writers and remove an index.
Compare warm diagnostics with a clean build, then count saved files and blocks.

### [#435](https://github.com/gosuda/LoGOs/issues/435) Preserve root types in integer multiply-add rewrites

First reproduce growth with nested named-integer expressions. Double their size
and count rule firings, iterations, and intermediate values. If growth does not
reproduce, report the measurement rather than changing the compiler.

Where the operation permits it, derive the replacement type from the root.
Preserve width, signedness, pointer restrictions, and the power-of-two guard.
Regenerate from the rules and compare signed and unsigned edge results.

### [#433](https://github.com/gosuda/LoGOs/issues/433) Test a pre-generated binding on one internal-link target

Pin one redistributable library, header, and Unix ABI. Generate with a compiler,
then build the consumer with `CC=/bin/false`. Compare source selection, integer
and floating-point results, layout, and returned values with ordinary cgo and
`zig cc`.

Reject mixed sources and incompatible bindings. Check cache separation, policy,
race behavior, and ejection. Report unsupported targets and tool requirements.
[Go's experimental fixture](https://github.com/golang/go/blob/6366987819ac8781ddf9f5108fba8a8b18eb2174/src/cmd/go/testdata/script/cgo_binding.txt#L1-L74)
is a control, not a public build mode in this fork.

**Result:** feasible for one restricted library on `linux/amd64`, with no
public mode. The
[experiment](../src/cmd/go/testdata/script/cgo_binding_pregenerated.txt)
generates Go declarations, assembly trampolines, and `.syso` objects with a C
compiler. Plain `go`, `logos`, and an ejected tree then build and run them with
`CC=/bin/false` and the internal linker. Integer, floating-point, and struct
results match ordinary cgo over the same C source.

Compatibility gaps:

- Only `linux/amd64` has generated files. Other targets fail with no buildable
  Go files.
- External linking needs a C toolchain. This covers `-linkmode=external`,
  `-race`, and any program that brings in `runtime/cgo`, such as one importing
  `net` with cgo on. With a C compiler the host linker resolves the object
  symbols. With `CC=/bin/false`, `-race` fails while building `runtime/cgo`.
- `-asan` needs cgo. The C object is never instrumented.
- The `[build] cgo` policy covers `import "C"` only. Under `forbid` and
  `restricted` the bindings still build. `transitive_unsafe = "deny"` reports
  the package, and its allowlist admits it.
- With cgo off, a C source added to the binding package is dropped without a
  diagnostic. With cgo on it is refused.
- A call does not enter `runtime.cgocall`. It runs on the goroutine stack, so
  it must be a short leaf function with a bounded frame: no callbacks, blocking
  calls, libc, or thread-local storage.
- A changed header or source changes the wrapper symbol names, so a stale
  wrapper object does not link. A library object with a different signature is
  not detected.

On one Linux amd64 host (Intel Xeon Gold 6138), wall times with cold Go build caches were:

| Step | Median | Range |
|---|---:|---:|
| Generate declarations, trampolines and `.syso` with `go run` (includes compiling the generator) | 9.44 s | 9.36 s to 9.66 s (3 runs) |
| Build the generated consumer with `CC=/bin/false` and `CGO_ENABLED=0` | 7.58 s | 7.57 s to 8.48 s (3 runs) |
| Build the conventional cgo control with `cc` | 9.37 s | 9.00 s to 9.64 s (3 runs) |
| Build the conventional cgo control with `zig cc` | 21.96 s | 21.08 s to 22.77 s (3 runs) |

Note: The `zig cc` row also started with cold Zig caches.

With a warm Go build cache, generation took a 0.52 s median (0.46 s to
0.52 s, 5 runs) and the generated consumer build took 0.49 s (0.45 s to
0.50 s, 5 runs). All three executables produced the same output.

These are build costs, not invocation latency; no per-call latency is claimed.

### [#434](https://github.com/gosuda/LoGOs/issues/434) Establish a matched nocallback latency baseline

Run `BenchmarkCgoOptNocallback` on a controlled core. Pair `logoscgoopt` on and
off with `logosfastcgo` disabled. Include the required call transition, return,
and pointer handling in both variants. A C-only call is not a matched baseline.

Report the distribution and noise. An effect inside the spread is inconclusive.
Keep callback restrictions, scheduler behavior, and garbage collection intact.

### [#436](https://github.com/gosuda/LoGOs/issues/436) Explain missed vectorization

Use the existing debug path to report the first failed compile-time condition
per confirmed loop header. Distinguish function exclusions from runtime alias
guards. Do not change vectorization decisions or default output.

Exercise one loop per rejection and an accepted loop. Compare generated code and
check that the most frequent reason identifies a useful change on a real workload.

## Coordination and mobile bindings

### [#462](https://github.com/gosuda/LoGOs/issues/462) Keep one ordering authority

Use the tracker for status and sequencing. Keep each proposal's tests and
acceptance criteria in its issue. Record completion only against a merged
revision and matching evidence. Do not maintain a second progress checklist.

### [#463](https://github.com/gosuda/LoGOs/issues/463) Load mobile exports for the selected target

[PR #464](https://github.com/gosuda/LoGOs/pull/464) closed without merging.
Start its successor with target resolution and a cached overlay for Go-facing
tools. Select the platform, architecture, SDK, cgo mode, and build tags before
loading exports. Honor explicit process and `go env -w` settings before looking
for the Android NDK or the Apple SDK, then use the configured fallback. Keep
the user module's cgo policy. Compare a target-tagged export on cold and warm
loads with a clean build, without a separate ejection step.

Keep these checks separate from the first change:

- **Exported types.** Compare the public schema across every requested slice
  before packaging. Reject incompatible exports. [Go Mobile's type rules](https://github.com/golang/mobile/blob/8278c22f72ca5265d495839eebb0f0512978cd6e/cmd/gobind/doc.go#L156-L184)
  permit constrained structs and interfaces. The proposed distinction is by-value
  records, collections, options, and closed unions in Swift and Kotlin.
- **Ownership.** Keep cgo in the generated bridge. Transfer structured values in
  a static binary layout. Borrow only proven non-mutating, non-escaping synchronous
  inputs. Copy retained or asynchronous inputs. Wipe sensitive scratch, including
  storage replaced during growth. Release handles exactly once and translate
  boundary panics into host errors.
- **Cancellation and demand.** Map a leading context to Swift `async throws` and
  Kotlin `suspend`, with `Task` and `Job` cancellation. Use pull-based Swift
  streams and Kotlin `Flow`. Require at most one step per request. Serialize
  `next` and `stop` on the owning Go goroutine. A late cancel must not recreate
  a completed task. A token and blocking iterator alone do not meet this contract.
- **Native consumers.** Call the packaged class from `classes.jar` and load each
  Android ABI. Check 16 KiB load-segment alignment and final packaging. Consume
  device and simulator slices from an XCFramework. Check privacy reasons,
  extension constraints, memory pressure, log field order, split symbols, and
  ejected Go. Linux host tests cannot substitute for native SDK runs.

Before starting a change, check the linked issue and pull request for updates.
Use the [contribution guide](../CONTRIBUTING.md) to submit the smallest change
that can demonstrate its own acceptance criteria.
