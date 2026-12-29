// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"runtime"
	"testing"
)

// checkLogosTestCacheChange verifies incremental compile, link, and test-run
// invalidation under gc's separated export and object content IDs (#425).
// It returns false for non-gc toolchains so upstream full-archive assertions
// run unchanged.
func checkLogosTestCacheChange(t *testing.T, tg *testgoData) bool {
	t.Helper()
	if runtime.Compiler != "gc" {
		return false
	}

	// Changing p1's variable initializer (`var X = 01` -> `var X = 02`) updates
	// p1's object code (`_go_.o`) without changing its compiler export data
	// (`__.PKGDEF`). p1 recompiles and dependent test binaries relink, while
	// importers whose dependency export IDs are unchanged reuse cached compiles.
	tg.grepStderr(`([\\/]compile|gccgo).*p1\.go`, "did not recompile p1")
	tg.grepStderrNot(`([\\/]compile|gccgo).*p2\.go`, "incorrectly recompiled p2 on private implementation change")
	tg.grepStderrNot(`([\\/]compile|gccgo).*_testmain\.go`, "incorrectly recompiled testmain on private implementation change")

	// t1 does not import anything and should not be rebuilt.
	tg.grepStderrNot(`([\\/]compile|gccgo).*t1_test\.go`, "incorrectly recompiled t1")
	tg.grepStderrNot(`([\\/]link|gccgo).*t1[_.]test`, "incorrectly relinked t1_test")
	tg.grepStdout(`ok  \tt/t1\t\(cached\)`, "did not cache t/t1")

	// t2 blank-imports p1: compile is reused, binary relinks, and unused p1.X
	// does not change the linked test binary so t2_test is not rerun.
	tg.grepStderrNot(`([\\/]compile|gccgo).*t2_test\.go`, "incorrectly recompiled t2 on private implementation change")
	tg.grepStderr(`([\\/]link|gccgo).*t2\.test`, "did not relink t2_test")
	tg.grepStderrNot(`t2\.test.*-test\.short`, "incorrectly reran t2_test")
	tg.grepStdout(`ok  \tt/t2\t\(cached\)`, "did not cache t/t2")

	// t3 reads p1.X: compile is reused, binary relinks with the new p1 object,
	// and changing X changes t3.test so t3_test reruns.
	tg.grepStderrNot(`([\\/]compile|gccgo).*t3_test\.go`, "incorrectly recompiled t3 on private implementation change")
	tg.grepStderr(`([\\/]link|gccgo).*t3\.test`, "did not relink t3_test")
	tg.grepStderr(`t3\.test.*-test\.short`, "did not rerun t3_test")
	tg.grepStdoutNot(`ok  \tt/t3\t\(cached\)`, "reported cached t3_test result")

	// t4 imports p2: neither p2 nor t4 recompiles, t4.test relinks, and is cached.
	tg.grepStderrNot(`([\\/]compile|gccgo).*t4_test\.go`, "incorrectly recompiled t4")
	tg.grepStderr(`([\\/]link|gccgo).*t4\.test`, "did not relink t4_test")
	tg.grepStderrNot(`t4\.test.*-test\.short`, "incorrectly reran t4_test")
	tg.grepStdout(`ok  \tt/t4\t\(cached\)`, "did not cache t/t4")

	t.Log("\n\nEXPORT\n\n")

	// Changing p1's exported API (`__.PKGDEF`) must recompile direct importers
	// (`p2`, `t2`, `t3`), while transitive importer `t4` and generated testmain
	// wrappers still reuse cached compiles because `p2` and `t/t*` exports are
	// unchanged.
	tg.tempFile("src/p1/p1.go", "package p1\nvar X = 02\nconst Y = 1\n")
	tg.run("test", "-p=1", "-x", "-v", "-short", "t/...")

	tg.grepStderr(`([\\/]compile|gccgo).*p1\.go`, "did not recompile p1 after export change")
	tg.grepStderr(`([\\/]compile|gccgo).*p2\.go`, "did not recompile p2 after p1 export change")
	tg.grepStderrNot(`([\\/]compile|gccgo).*_testmain\.go`, "incorrectly recompiled testmain when test package exports were unchanged")

	tg.grepStderrNot(`([\\/]compile|gccgo).*t1_test\.go`, "incorrectly recompiled t1")
	tg.grepStderrNot(`([\\/]link|gccgo).*t1[_.]test`, "incorrectly relinked t1_test")
	tg.grepStdout(`ok  \tt/t1\t\(cached\)`, "did not cache t/t1")

	tg.grepStderr(`([\\/]compile|gccgo).*t2_test\.go`, "did not recompile t2 after p1 export change")
	tg.grepStderr(`([\\/]link|gccgo).*t2\.test`, "did not relink t2_test")
	tg.grepStdout(`ok  \tt/t2\t\(cached\)`, "did not cache t/t2")

	tg.grepStderr(`([\\/]compile|gccgo).*t3_test\.go`, "did not recompile t3 after p1 export change")
	tg.grepStderr(`([\\/]link|gccgo).*t3\.test`, "did not relink t3_test")
	tg.grepStdout(`ok  \tt/t3\t\(cached\)`, "did not cache t/t3 when unused const was added")

	tg.grepStderrNot(`([\\/]compile|gccgo).*t4_test\.go`, "incorrectly recompiled t4 when p2 export was unchanged")
	tg.grepStderr(`([\\/]link|gccgo).*t4\.test`, "did not relink t4_test")
	tg.grepStdout(`ok  \tt/t4\t\(cached\)`, "did not cache t/t4")
	tg.grepStderrNot(`t[0-9]\.test.*-test\.short`, "incorrectly ran test when linked test binaries were unchanged")

	return true
}
