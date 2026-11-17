---
name: kotlin-search-smoke-probe
description: "Use when the task is one of the Kotlin and Java tooling procedures: Procedure probes or builds Kotlin or Java code, guests, engines, or Gradle classes. Read the matching references/<slug>.md for the situation detail."
---

# Bounded Search Smoke Probe

Use for Kotlin SearchModule unbounded-generator diagnosis without full gates.

1. Write `/tmp/ProbeN.java` with `SearchModule.INSTANCE.run(source)` or `run(source, maxAnswers)`.
2. Compile: `CP="ch5/build/...:ch4/build/...:runtime/build/...:<arrow-jar>:<stdlib-jar>"`; `javac -cp "$CP" -d /tmp/probe-classes /tmp/ProbeN.java`
3. Run: `timeout 60 java -Xss16m -cp "/tmp/probe-classes:$CP" ProbeN`; read `/tmp/probeN-out.txt`.
4. Report ERROR category/position, OUTPUT prefix, CHOICES. Never claim green without gate.

## Absorbed situations

- skill://kotlin-search-smoke-probe/references/kotlin-guest-admission-probe/SKILL.md (references/kotlin-guest-admission-probe/SKILL.md): Probing Kotlin guest admission failures and exact error spans using standalone Java test runners against compiled Gradle classes, recompiling owning modules, an
- skill://kotlin-search-smoke-probe/references/kotlin-guest-probe-via-java.md (references/kotlin-guest-probe-via-java.md): Diagnose Kotlin guest admission/search/machine failures via file-output Java probes against Gradle classes
---

# Parent Kotlin guest probe via file-output Java
- skill://kotlin-search-smoke-probe/references/kotlin-java-probe-discipline/SKILL.md (references/kotlin-java-probe-discipline/SKILL.md): Measuring and probing Kotlin guest compiler and engine behaviors from Java without running Gradle suites: admission gates, four-argument compileAndRun traps, cl
- skill://kotlin-search-smoke-probe/references/kotlin-numeric-literal-gate.md (references/kotlin-numeric-literal-gate.md): Gate Kotlin numeric literal parser and lowering changes
---

# Kotlin Numeric Literal Gate

Repeatable gate for Kotlin numeric-literal changes.

1. Rebuild all 
