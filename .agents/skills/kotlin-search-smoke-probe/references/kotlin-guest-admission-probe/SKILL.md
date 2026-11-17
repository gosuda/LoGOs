---
name: kotlin-guest-admission-probe
description: "Probing Kotlin guest admission failures and exact error spans using standalone Java test runners against compiled Gradle classes, recompiling owning modules, and routing checker-versus-unit verdicts."
---

# Kotlin Guest Admission Span Probe

Use when a Kotlin guest `Direct.run` test fails with `Error: <Category>` and no span (e.g. `outcomeText` hides it), and you need the exact `CATEGORY / SPAN line:col / MESSAGE`.

## Constraints
- Parent runs probes; workers run NOTHING (no builds/tests/lint).
- Repo untouched: probe lives in `/tmp` only.
- No `System.out` / `System.err` / `printStackTrace` in probe code (java-debug rule). Write results to `/tmp/probe-out.txt` with `Files.writeString` and read the file with `cat`.

## Classpath recipe
Built classes (parent must have built them once):
- `ch4/build/classes/kotlin/main`
- `ch4/build/classes/kotlin/solutions`
- `runtime/build/classes/kotlin/main`

Jars:
- All Arrow jars: `find /home/alpha/.gradle/caches -name 'arrow-*-jvm-2.2.3.jar' | grep -v sources` (missing `arrow-atomic` causes `NoClassDefFoundError: arrow/atomic/AtomicBoolean`).
- `kotlin-stdlib-2.4.20.jar` from Gradle cache.

Assemble `CP` as colon-joined list of the above.

## Facade names
- Kotlin file `solutions/ch4/E4_26.kt` becomes class `sicp.ch4.solutions.E4_26Kt`; `S41Kernel.kt` becomes `S41KernelKt`.
- `internal val` accessors may be mangled: run `javap -cp <solutions-classes> sicp.ch4.solutions.<Facade>Kt` first and use the exact getter name shown.
- `Direct.run(String, Mode)` returns Arrow `Either<AdmissionError, RunResult>`. From Java use `Direct.INSTANCE.run(program, Mode.CORE)`, test `isLeft()`, cast to `Either.Left`, read `component1()` as `AdmissionError`, then `getCategory()`, `getPosition().getStart().getLine()/getColumn()`, `getMessage()`.

## Probe skeleton (/tmp/Probe.java)
- Imports: `java.nio.file.*`, `sicp.ch4.Direct`, `sicp.guest.{AdmissionError, Mode}`, the two facade classes, `arrow.core.Either`.
- Compose `program = KERNEL_SOURCE + "\n" + UNIT_SOURCE + "\n" + probeMain` exactly as the failing test does (copy the test's composition).
- On left: write `CATEGORY=...\nSPAN=line:col\nMESSAGE=...\n` to `/tmp/probe-out.txt`. On right: write `ADMITTED\n`.
- Compile: `javac -cp "$CP" -d /tmp/probe-classes /tmp/Probe.java`; run: `java -cp "/tmp/probe-classes:$CP" Probe`; read `/tmp/probe-out.txt`.

## Span mapping
- The reported SPAN is relative to the composed program string, not a repo file. Map it by counting the offset where the guest string starts (e.g. raw guest string begins at file line 27, so composed 96 maps to file ~122).
- Hand the `CATEGORY/SPAN/MESSAGE` triple to the engine owner with the composition recipe; never guess checker semantics from the category alone.
- `TypeMismatch` is admission-only (`Syntax.kt`); a span-less `Error: TypeMismatch` is always a pre-effect admission rejection, not a runtime operand fault.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `kotlin-guest-span-probe` | Localize Kotlin guest admission failures to exact span via file-output Java probe | [kotlin-guest-span-probe.md](references/kotlin-guest-span-probe.md) |

