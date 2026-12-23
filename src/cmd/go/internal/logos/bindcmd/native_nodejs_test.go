// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"go/importer"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNodeJSCodegenCollisionsAndTypeScriptDeclarations(t *testing.T) {
	const src = `package p

type GoError struct {
	Default string
	Delete  int32
}

type Node struct {
	Value int64
	Next  *Node
}

func Export(in GoError) Node { return Node{Value: int64(in.Delete)} }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nopt Node FNext\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	art := generateNodeJSBindings(s)
	dts := string(art.IndexDTS)
	for _, want := range []string{
		"export interface GoError {",
		"default_: string;",
		"delete_: number;",
		"next?: Node | null;",
		"export declare function export_(in_: GoError): Node;",
		"export declare function export_Async(in_: GoError): Promise<Node>;",
	} {
		if !strings.Contains(dts, want) {
			t.Errorf("TypeScript index.d.ts missing %q:\n%s", want, dts)
		}
	}
}

func TestEndToEndBindNodeJSCJSAndESM(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live Node.js N-API binding test in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	switch runtime.GOOS {
	case "linux", "darwin":
	default:
		t.Skipf("skipping single-step Node-API .node build test on %s", runtime.GOOS)
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	logos := logosBinary(t)
	modDir := writeSampleLogosModule(t)

	outDir := filepath.Join(t.TempDir(), "nodebind")
	runBindSubprocess(t, modDir, logos, "bind", "-target", "nodejs", "-o", outDir, ".")

	// 1. Live CommonJS + async libuv AbortController + async iterator test.
	const cjsDriver = `"use strict";
const assert = require("node:assert/strict");
const v = require(process.argv[2]);

async function main() {
  // 1. Register-direct N-API C scalar fast-path & async Promise fastMulAsync.
  assert.equal(v.fastMul(6n, 7n), 42n);
  assert.equal(v.fastMul(-11, 4), -44n);
  assert.equal(await v.fastMulAsync(8n, 9n), 72n);

  assert.ok(Math.abs(v.safeDiv(21.0, 2.0) - 10.5) < 1e-9);
  assert.throws(
    () => v.safeDiv(1.0, 0.0),
    (err) => err instanceof v.GoError && err.message.includes("divide by zero")
  );

  // 2. Panic containment -> PanicError (sync and async).
  assert.throws(
    () => v.triggerPanic("node-sync"),
    (err) => err instanceof v.PanicError && err.message.includes("boom:node-sync")
  );
  await assert.rejects(
    () => v.triggerPanicAsync("node-async"),
    (err) => err instanceof v.PanicError && err.message.includes("boom:node-async")
  );

  // 3. Handle lifecycle (Symbol.dispose + close + InvalidHandleError).
  const vault = v.newVault(100n);
  assert.equal(vault.isOpen, true);
  assert.equal(vault.add(25n), 125n);
  assert.equal(await vault.totalAsync(), 125n);
  vault[Symbol.dispose]();
  assert.equal(vault.isOpen, false);
  assert.throws(() => vault.total(), (err) => err instanceof v.InvalidHandleError);

  // 4. Multi-value tuple destructuring & Uint8Array zero-copy borrow.
  const [left, rlen] = v.splitPair("alpha:bravo");
  assert.equal(left, "alpha");
  assert.equal(rlen, 5);

  const raw = new Uint8Array([0x00, 0x0f, 0xf0, 0xff]);
  const flipped = v.echoBytes(raw);
  assert.deepEqual(Array.from(flipped), [0xff, 0xf0, 0x0f, 0x00]);

  // 5. LoGOs closed union -> TypeScript-style discriminated union.
  const d1 = v.evaluate(true, "tok-js");
  assert.equal(d1.tag, "Approved");
  assert.equal(d1.value.token, "tok-js");
  assert.deepEqual(d1.value.digest, [10, 20, 30, 40]);

  const d2 = v.evaluate(false, "nope");
  assert.equal(d2.tag, "Rejected");
  assert.equal(d2.value.code, 403);
  assert.equal(d2.value.reason, "denied:nope");

  // 6. Recursive Node object with Map, array, optional string, and recursive next.
  const leaf = {
    label: "leaf",
    score: 1.5,
    tags: new Map(),
    items: [],
    note: null,
    next: null,
  };
  const root = {
    label: "root",
    score: 9.5,
    tags: { env: 7 },
    items: ["a", "b"],
    note: "memo",
    next: leaf,
  };
  const [cnt, summary] = await v.summarizeTreeAsync(root);
  assert.equal(cnt, 2);
  assert.equal(summary, "root(memo)->leaf");

  // 7. Non-blocking libuv napi_async_work + AbortController cancellation!
  const ac = new AbortController();
  setTimeout(() => ac.abort(), 30);
  await assert.rejects(
    () => v.waitForCancelAsync({ signal: ac.signal }),
    (err) => err instanceof v.GoError && err.message.includes("canceled")
  );

  // 8. Sync & for-await async pull streams + iter.Seq2 error propagation.
  const syncSquares = Array.from(v.rangeSquares(4));
  assert.deepEqual(syncSquares, [1n, 4n, 9n, 16n]);

  const asyncSquares = [];
  for await (const sq of v.rangeSquares(4)) {
    asyncSquares.push(sq);
  }
  assert.deepEqual(asyncSquares, [1n, 4n, 9n, 16n]);

  const seen = [];
  let streamFailed = false;
  try {
    for await (const item of v.checkedCount(5, 3)) {
      seen.push(item);
    }
  } catch (err) {
    streamFailed = err instanceof v.GoError && err.message.includes("stopped at target");
  }
  assert.equal(streamFailed, true);
  assert.deepEqual(seen, [10, 20]);

  console.log("NODEJS_CJS_OK");
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	driverDir := t.TempDir()
	cjsPath := filepath.Join(driverDir, "test_cjs.js")
	if err := os.WriteFile(cjsPath, []byte(cjsDriver), 0o666); err != nil {
		t.Fatal(err)
	}
	outCJS := runBindSubprocess(t, driverDir, nodeBin, cjsPath, outDir)
	if !strings.Contains(outCJS, "NODEJS_CJS_OK") {
		t.Fatalf("unexpected Node CJS output:\n%s", outCJS)
	}

	// 2. Live ESM import verification (using -target node alias check via generated index.mjs).
	esmURL := "file://" + filepath.ToSlash(filepath.Join(outDir, "index.mjs"))
	esmDriver := `import assert from "node:assert/strict";
import { fastMul, newVault } from "` + esmURL + `";
assert.equal(fastMul(9n, 9n), 81n);
const v = newVault(10n);
assert.equal(v.add(5n), 15n);
v.close();
console.log("NODEJS_ESM_OK");
`
	esmPath := filepath.Join(driverDir, "test_esm.mjs")
	if err := os.WriteFile(esmPath, []byte(esmDriver), 0o666); err != nil {
		t.Fatal(err)
	}
	outESM := runBindSubprocess(t, driverDir, nodeBin, esmPath)
	if !strings.Contains(outESM, "NODEJS_ESM_OK") {
		t.Fatalf("unexpected Node ESM output:\n%s", outESM)
	}
}
