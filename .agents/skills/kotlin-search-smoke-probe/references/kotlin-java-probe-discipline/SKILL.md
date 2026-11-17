---
name: kotlin-java-probe-discipline
description: "Measuring and probing Kotlin guest compiler and engine behaviors from Java without running Gradle suites: admission gates, four-argument compileAndRun traps, classpath ordering, and pinned Arrow dependencies."
---

# Kotlin Java-Probe Discipline (modern-sicp)

Use for read-only measurement of the Kotlin engines via Java probes under `/tmp/Probe*.java`. Parent owns all builds/gates; probes never edit repo sources.

## Classpath (in order)
`ch5/build/classes/kotlin/main:ch5/build/classes/kotlin/solutions:ch4/build/classes/kotlin/main:ch4/build/classes/kotlin/examples:runtime/build/classes/kotlin/main:<arrow-core-jvm jars>:<kotlin-stdlib jar>`. Resolve arrow jars with `find ~/.gradle/caches -name 'arrow-*-jvm-*.jar' | grep -v sources`. Compile with `javac -cp "$CP" -d /tmp/probe-classes`; run with `java -Xss16m -cp "/tmp/probe-classes:$CP"`.

## Stale-class gate (mandatory before every measurement)
Compare timestamps: `ls -la --time-style=+%H:%M:%S runtime/build/classes/kotlin/main/sicp/guest/Checker.class runtime/src/main/kotlin/sicp/guest/Checker.kt` (and ExplicitControl/Compiler equivalents). If source is newer than class, recompile first (`:runtime:compileKotlin`, `:ch4:compileKotlin`, `:ch5:compileKotlin` via parent) and re-run. A measurement from stale classes is invalid; the Save(env) incident measured pushes=6 instead of 13 this way.

## Raise harness
`Machine.run` needs `Raise<GuestError>`: anonymous class storing `raised[0]` and throwing `RuntimeException("raised")` to escape. Catch it, read `machine.getStack().getPushes()/getMaxDepth()/getDepth()`, `machine.getPc()`, `machine.getController().get(pc)`, registers `expr/proc/val/kont`.

## Output routing
`Direct.run(checked, sink)` writes to the passed sink (`sink.contents()`). `Compiler.compileAndRun` returns output in `RunResult.getOutput()` — do NOT read an external `interpretedSink` for agreement. Compare `getOutput()` plus error category via `getError()==null?null:getError().getCategory()`.

## Kernel/file-text extraction trap
Kotlin file text containing `${'$'}` escapes is NOT the guest source. Reproduce evaluated text: extract the `"""..."""` block, replace `${'$'}` with `$`, drop first/last blank lines, strip common indent. Write evaluated text to `/tmp/kernel.txt` and admit that.

## Error detail
`AdmissionError` exposes `getCategory()` + `getPosition()` (Span with line/column). `GuestError` from engines usually carries dummy `NO_POSITION` for machine-level faults — escalate to pc/op/register dump instead. `VObject.getFields()` gives `kind/node/params/body/env`; print `kont.fields["kind"]`, `proc` class/keys, `val` class/value.

## Probe I/O
Write results with `Files.writeString(Path.of("/tmp/probeN-out.txt"), ...)` and `cat` the file. Never rely on stdout (truncation). Keep probes under `/tmp/Probe*.java` + `/tmp/probe-classes`; never commit them.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `kotlin-engine-java-probe` | Probe Kotlin guest engines via Java without Gradle test runs | [kotlin-engine-java-probe.md](references/kotlin-engine-java-probe.md) |

