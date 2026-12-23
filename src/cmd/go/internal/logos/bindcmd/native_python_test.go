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

func TestPythonCodegenCollisionsAndUnionWrappers(t *testing.T) {
	const src = `package p

type GoError struct {
	From string
	Def  int32
}

type Email string
type Phone string
type Contact interface{}

func Import(in GoError) Contact { return Email(in.From) }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nunionmember Contact 0000 example.com/p.Email\nunionmember Contact 0001 example.com/p.Phone\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	art := generatePythonBindings(s)
	initPy := string(art.InitPy)
	for _, want := range []string{
		"class GoError:",
		"from_: str",
		"def_: int",
		"class Contact_Email:",
		"class Contact_Phone:",
		"Contact: TypeAlias = Contact_Email | Contact_Phone",
		"def import_(in_: GoError) -> Contact:",
	} {
		if !strings.Contains(initPy, want) {
			t.Errorf("Python __init__.py missing %q:\n%s", want, initPy)
		}
	}
	if strings.Contains(initPy, "GoError = _ffi.GoError") {
		t.Errorf("Python __init__.py overwrote user GoError class:\n%s", initPy)
	}
}

func TestEndToEndBindPython(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live Python binding test in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	switch runtime.GOOS {
	case "linux", "darwin":
	default:
		t.Skipf("skipping live Python test on %s", runtime.GOOS)
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	logos := logosBinary(t)
	modDir := writeSampleLogosModule(t)

	outDir := filepath.Join(t.TempDir(), "pybind")
	runBindSubprocess(t, modDir, logos, "bind", "-target", "python", "-o", outDir, ".")

	const pyScript = `import asyncio
import math
import threading
import time
import logos_vault as v

# 1. Register-direct scalar fast-path & GoError.
assert v.fast_mul(6, 7) == 42
assert v.fast_mul(-12, 5) == -60
assert math.isclose(v.safe_div(21.0, 2.0), 10.5, rel_tol=1e-9)

try:
    v.safe_div(1.0, 0.0)
    raise AssertionError("expected GoError")
except v.GoError as exc:
    assert "divide by zero" in str(exc)

# 2. Panic containment -> GoPanicError.
try:
    v.trigger_panic("py311")
    raise AssertionError("expected GoPanicError")
except v.GoPanicError as exc:
    assert "boom:py311" in str(exc)

# 3. Context-managed Handle + explicit close InvalidHandleError.
with v.new_vault(100) as vault:
    assert vault.is_open
    assert vault.add(25) == 125
    assert vault.total() == 125
assert not vault.is_open
try:
    vault.total()
    raise AssertionError("expected InvalidHandleError")
except v.InvalidHandleError:
    pass

# 4. Multi-value tuple unpacking & zero-copy memoryview / bytearray borrows.
left, rlen = v.split_pair("alpha:bravo")
assert left == "alpha" and rlen == 5

buf = bytearray([0x00, 0x0F, 0xF0, 0xFF])
assert v.echo_bytes(memoryview(buf)) == bytes([0xFF, 0xF0, 0x0F, 0x00])

# 5. LoGOs closed union -> Python 3.10 structural pattern matching.
d1 = v.evaluate(True, "tok-py")
match d1:
    case v.Approved(token=tok, digest=dig):
        assert tok == "tok-py" and dig == (10, 20, 30, 40)
    case _:
        raise AssertionError(f"unexpected {d1!r}")

d2 = v.evaluate(False, "nope")
match d2:
    case v.Rejected(code=c, reason=r):
        assert c == 403 and r == "denied:nope"
    case _:
        raise AssertionError(f"unexpected {d2!r}")

# 6. Recursive @dataclass(slots=True) Node tree.
leaf = v.Node(label="leaf", score=1.5, tags={}, items=[], note=None, next=None)
root = v.Node(
    label="root",
    score=9.5,
    tags={"env": 7},
    items=["a", "b"],
    note="memo",
    next=leaf,
)
cnt, summary = v.summarize_tree(root)
assert cnt == 2 and summary == "root(memo)->leaf"

# 7. Thread CancelToken + sync Stream.
with v.CancelToken() as tok:
    def _bg_cancel() -> None:
        time.sleep(0.03)
        tok.cancel()

    th = threading.Thread(target=_bg_cancel)
    th.start()
    try:
        v.wait_for_cancel(token=tok)
        raise AssertionError("expected canceled GoError")
    except v.GoError as exc:
        assert "canceled" in str(exc)
    th.join()

assert list(v.range_squares(4)) == [1, 4, 9, 16]

# 8. Native asyncio task.cancel() -> Go context.Context cancellation & async for stream.
async def main() -> None:
    assert await v.fast_mul_async(8, 9) == 72

    task = asyncio.create_task(v.wait_for_cancel_async())
    await asyncio.sleep(0.03)
    task.cancel()
    try:
        await task
        raise AssertionError("expected asyncio.CancelledError")
    except asyncio.CancelledError:
        pass

    seen: list[int] = []
    got_err = False
    try:
        async for item in v.checked_count(5, 3):
            seen.append(item)
    except v.GoError as exc:
        got_err = "stopped at target" in str(exc)
    assert got_err and seen == [10, 20]

asyncio.run(main())
print("PYTHON_BIND_OK")
`

	scriptFile := filepath.Join(t.TempDir(), "driver.py")
	if err := os.WriteFile(scriptFile, []byte(pyScript), 0o666); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), pyBin, scriptFile)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+outDir)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PYTHON_BIND_OK") {
		t.Fatalf("python3 driver failed: err=%v\n%s", err, out)
	}
}
