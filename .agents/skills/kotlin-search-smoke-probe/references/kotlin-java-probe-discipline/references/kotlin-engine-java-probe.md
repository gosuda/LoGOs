---
name: kotlin-engine-java-probe
description: Probe Kotlin guest engines via Java without Gradle test runs
---

Use for parent-scoped Kotlin guest-engine probes without Gradle test runs.

Classpath: include built classes plus Arrow and Kotlin stdlib jars.
CP="ch5/build/classes/kotlin/main:ch5/build/classes/kotlin/solutions:ch4/build/classes/kotlin/main:ch4/build/classes/kotlin/solutions:ch4/build/classes/kotlin/examples:runtime/build/classes/kotlin/main:$(find /home/alpha/.gradle/caches -name 'arrow-*-jvm-2.2.3.jar' | grep -v sources | tr '\n' ':')$(find /home/alpha/.gradle/caches -name 'kotlin-stdlib-*.jar' | grep -v sources | head -n 1)"
Adjust module dirs per target. Re-resolve jar versions when cache updates.

Compile and run:
javac -cp "$CP" -d /tmp/probe-classes /tmp/ProbeN.java
java -Xss16m -cp "/tmp/probe-classes:$CP" ProbeN
Use -Xss16m for deep guest recursion. Write results to /tmp/probeN-out.txt with Files.writeString, then cat the file.

Admit source:
Either<?,?> admitted = Admission.INSTANCE.admit(source, Mode.CORE);
CheckedProgram checked = (CheckedProgram) ((Either.Right<?>) admitted).component1();
On Left, cast to AdmissionError and report getCategory plus getPosition.

Run with Raise harness:
final GuestError[] raised = new GuestError[1];
Raise<GuestError> harness = new Raise<GuestError>() {
  public Void raise(GuestError e) { raised[0] = e; throw new RuntimeException("raised"); }
};
Call machine.run(harness) or ExplicitControl.INSTANCE.run(checked) for RunResult.
Import sicp.runtime.Machine, not sicp.ch5.Machine.

Read state:
machine.getStack().getPushes, getMaxDepth, getDepth.
machine.getPc plus machine.getController.get(pc) for faulting Stmt.
machine.getRegisters.get(name).getContent for val, proc, expr, kont.
VObject fields via getFields. RunResult output via getOutput, not external sink contents.
Direct.run needs explicit OutputSink; Compiler.compileAndRun returns RunResult with output inside.

Traps:
Recompile before measuring. Stale class files give old controllers.
Unescape host ${'$'} to $ when extracting KERNEL text from Kotlin file text.
Call four-arg Compiler.INSTANCE.compileAndRun with explicit CompilerOptions, never synthetic $default from Java.
Keep probes under /tmp. Never commit them.
