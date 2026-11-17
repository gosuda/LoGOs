---
name: kotlin-guest-probe-via-java
description: Diagnose Kotlin guest admission/search/machine failures via file-output Java probes against Gradle classes
---

# Parent Kotlin guest probe via file-output Java

Use when workers own Kotlin sources and are barred from builds/tests, but the parent must diagnose guest admission, search, or explicit-control failures with exact spans and full outputs.

## Contract

- Never edit repo sources for the probe. Scratch lives in `/tmp` only (`Probe*.java`, `/tmp/probe-classes`, `/tmp/probe*-out.txt`).
- Never print to stdout/stderr from the probe path; write results to a file with `Files.writeString` and read the file from bash.
- Recompile the touched Gradle module first when sources changed (e.g. `:ch4:compileSolutionsKotlin`), otherwise the probe reads stale classes.

## Classpath

From `modern-sicp/kotlin`:

```
CP="ch4/build/classes/kotlin/main:ch4/build/classes/kotlin/examples:ch4/build/classes/kotlin/solutions:ch5/build/classes/kotlin/main:runtime/build/classes/kotlin/main:$(find /home/alpha/.gradle/caches -name 'arrow-*-jvm-2.2.3.jar' | grep -v sources | tr '\n' ':')/home/alpha/.gradle/caches/modules-2/files-2.1/org.jetbrains.kotlin/kotlin-stdlib/2.4.20/94c1451890d164aed65d43b3db0b7ecef7c183e7/kotlin-stdlib-2.4.20.jar"
javac -cp "$CP" -d /tmp/probe-classes /tmp/ProbeX.java
timeout 300 java -cp "/tmp/probe-classes:$CP" ProbeX
```

## Patterns

- Admission span: `Direct.INSTANCE.run(program, Mode.CORE)` or `Admission.INSTANCE.admit(source, Mode.CORE)` returns Arrow `Either`. On Left, read `AdmissionError.getCategory()`, `getPosition().getStart().getLine()/getColumn()`, `getMessage()`. Kotlin `internal val` facades are `S41KernelKt`, `E4_26Kt` (file-name + `Kt`); confirm with `javap` before use.
- Private guest units: `Class.forName("sicp.ch4.examples.S4_3_2ExamplesKt").getDeclaredField("DWELLING")` with `setAccessible(true)`; `SearchModule.INSTANCE.run(source)` gives `SearchRun` with `getResult().getOutput()` and `getError()`.
- Machine counters: `ExplicitControl.INSTANCE.machine(checked)` returns `sicp.runtime.Machine`. `Machine.run` needs a `Raise<GuestError>`; supply a small harness capturing the raised error into an array and throwing an internal sentinel. Read `machine.getStack().getPushes()/getMaxDepth()/getDepth()`.
- Timeouts: wrap search/machine runs in `timeout`; a 400s hang means nontermination, not slowness. Isolate per test before blaming shared code.
