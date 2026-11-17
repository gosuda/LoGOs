---
name: kotlin-guest-span-probe
description: Localize Kotlin guest admission failures to exact span via file-output Java probe
---

# Kotlin Guest Span Probe

Use when a Kotlin guest `Direct.run` test fails with a span-less `Error: <Category>` line and the owner needs CATEGORY/SPAN/MESSAGE.

1. Find facade classes: `S41KernelKt` under `ch4/build/classes/kotlin/solutions`, `Direct` under `ch4/build/classes/kotlin/main`.
2. Write `/tmp/Probe.java`: builds the composed guest program from facades, calls `Direct.INSTANCE.run(program, Mode.CORE)`, writes `CATEGORY/SPAN/MESSAGE` to `/tmp/probe-out.txt` with `Files.writeString`. Never print to stdout (project rule).
3. Classpath: `ch4/build/classes/kotlin/main:ch4/build/classes/kotlin/solutions:runtime/build/classes/kotlin/main` plus all `arrow-*-jvm-2.2.3.jar` from the Gradle cache plus `kotlin-stdlib-2.4.20.jar`.
4. Before probing: recompile the owning module (`:ch4:compileSolutionsKotlin`) so class files match edited sources; otherwise the span is stale.
5. `javac` to `/tmp/probe-classes`, `java` the probe, read `/tmp/probe-out.txt`.
6. Map SPAN (guest-string line) back to file lines via the known string offset, then route checker-vs-unit verdict to the engine owner.
7. Repo stays untouched: probe lives in `/tmp` only.
