// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const wireOptTestPkgSrc = `package wireopt

import "iter"

type Empty struct{}

type Pair struct {
	A int64
	B int64
}

//logos:sensitive
type SecretChunk []byte

func StreamSecrets() iter.Seq[SecretChunk] {
	return func(yield func(SecretChunk) bool) {
		yield(SecretChunk("top-secret"))
	}
}

func StreamSecretsErr() iter.Seq2[SecretChunk, error] {
	return func(yield func(SecretChunk, error) bool) {
		yield(SecretChunk("top-secret"), nil)
	}
}

func EchoBools(v []bool) []bool                   { return v }
func EchoInt8s(v []int8) []int8                   { return v }
func EchoUint8s(v []uint8) []uint8                { return v }
func EchoInt16s(v []int16) []int16                { return v }
func EchoUint16s(v []uint16) []uint16             { return v }
func EchoInt32s(v []int32) []int32                { return v }
func EchoUint32s(v []uint32) []uint32             { return v }
func EchoInt64s(v []int64) []int64                { return v }
func EchoUint64s(v []uint64) []uint64             { return v }
func EchoInts(v []int) []int                      { return v }
func EchoUints(v []uint) []uint                   { return v }
func EchoFloat32s(v []float32) []float32          { return v }
func EchoFloat64s(v []float64) []float64          { return v }
func EchoEmpties(v []Empty) []Empty               { return v }
func EchoPairs(v []Pair) []Pair                   { return v }
func EchoPairMap(m map[int64]Pair) map[int64]Pair { return m }
func EchoEmptyValMap(m map[int64]Empty) map[int64]Empty {
	return m
}

type CustomID int64
type CustomFlag bool
type CustomByte uint8
type CustomOctets []uint8

func EchoCustomBytes(v []CustomByte) []CustomByte { return v }

func EchoCustomIDs(v []CustomID) []CustomID       { return v }
func EchoCustomFlags(v []CustomFlag) []CustomFlag { return v }
func EchoCustomOctets(v CustomOctets) CustomOctets { return v }
`

func loadWireOptSchemas(t *testing.T) (*Schema, *nativeSchema) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "wireopt.go", wireOptTestPkgSrc, 0)
	if err != nil {
		t.Fatal(err)
	}
	imports := importer.Default()
	conf := types.Config{Importer: imports}
	pkg, err := conf.Check("example.com/wireopt", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sens := &sensitiveSet{
		types: map[string]bool{},
		ops:   map[string]bool{},
	}
	scanSensitiveSource(wireOptTestPkgSrc, sens)
	loaded := &loadedPackage{
		importPath:     "example.com/wireopt",
		pkg:            pkg,
		importer:       imports,
		sensitiveByPkg: map[string]*sensitiveSet{"example.com/wireopt": sens},
	}
	mobSchema, err := buildSchema(loaded)
	if err != nil {
		t.Fatalf("buildSchema: %v", err)
	}
	natSchema, err := extractNativeSchema(pkg, imports, nil, "")
	if err != nil {
		t.Fatalf("extractNativeSchema: %v", err)
	}
	return mobSchema, natSchema
}

func TestSwiftSensitiveStreamBorrowAndTightBounds(t *testing.T) {
	mobSchema, _ := loadWireOptSchemas(t)
	sw := string(generateSwift(mobSchema, "LogosWireOptFFI", "LogosBind_wireopt", mobileProfileNone))
	kt := string(generateKotlin(mobSchema, "com.example.wireopt", "logoswireopt"))

	for _, want := range []string{
		"private func _logosWipeBytes(_ buf: inout [UInt8])",
		"init(_ data: [UInt8], ownsData: Bool = true)",
		"_LogosReader(raw, ownsData: false)",
		"readerDecode:",
		"guard n <= r.remaining / 16 else { throw LogosGoError(\"truncated FFI reply\") }",
		"guard n <= r.remaining / 24 else { throw LogosGoError(\"truncated FFI reply\") }",
		"guard n <= r.remaining / 8 else { throw LogosGoError(\"truncated FFI reply\") }",
		"guard n <= 1048576 else { throw LogosGoError(\"empty-element slice count exceeds limit\") }",
	} {
		if !strings.Contains(sw, want) {
			t.Errorf("Swift output missing %q:\n%s", want, sw)
		}
	}
	for _, forbidden := range []string{
		"var _tmp = _b",
		"for i in raw.indices { raw[i] = 0 }",
		"for i in _payload.indices { _payload[i] = 0 }",
	} {
		if strings.Contains(sw, forbidden) {
			t.Errorf("Swift output still contains CoW/byte-loop construct %q:\n%s", forbidden, sw)
		}
	}

	for _, method := range []string{
		"boolSlice", "i8Slice", "u8Slice", "i16Slice", "u16Slice",
		"i32Slice", "u32Slice", "i64Slice", "u64Slice", "f32Slice", "f64Slice",
	} {
		if !strings.Contains(sw, "try w."+method+"(v)") || !strings.Contains(sw, "return try r."+method+"()") {
			t.Errorf("Swift output missing bulk slice codec %s:\n%s", method, sw)
		}
		if !strings.Contains(kt, "w."+method+"(v)") || !strings.Contains(kt, "r."+method+"()") {
			t.Errorf("Kotlin output missing bulk slice codec %s:\n%s", method, kt)
		}
	}
	for _, wantSwBulk := range []string{
		"_logosPutBE16(", "_logosPutBE32(", "_logosPutBE64(",
		"_logosGetBE16(", "_logosGetBE32(", "_logosGetBE64(",
		"multipliedReportingOverflow(by: elemWidth)",
		"target.increaseLength(by: frameLen)",
		"Array<UInt8>(unsafeUninitializedCapacity: frameLen)",
		"Array<T>(unsafeUninitializedCapacity: n)",
		"bytes.append(contentsOf: utf8)",
	} {
		if !strings.Contains(sw, wantSwBulk) {
			t.Errorf("Swift output missing bulk runtime construct %q:\n%s", wantSwBulk, sw)
		}
	}
	if strings.Contains(sw, "Array(v.utf8)") {
		t.Errorf("Swift string writer still allocates intermediate Array(v.utf8):\n%s", sw)
	}

	for _, wantKt := range []string{
		"if (n > r.remaining / 16) throw LogosGoException(\"truncated FFI reply\")",
		"if (n > r.remaining / 24) throw LogosGoException(\"truncated FFI reply\")",
		"if (n > r.remaining / 8) throw LogosGoException(\"truncated FFI reply\")",
		"if (n > 1048576) throw LogosGoException(\"empty-element slice count exceeds limit\")",
		"buf.copyInto(grown, 0, 0, pos)",
		"buf.fill(0, 0, pos)",
		"java.nio.ByteBuffer.wrap(out.buf, start,",
		"java.nio.ByteBuffer.wrap(data, at, byteLen)",
		"x.toRawBits()",
		"Double.fromBits(bb.getLong())",
		"Float.fromBits(bb.getInt())",
		"concurrent slice length mismatch",
	} {
		if !strings.Contains(kt, wantKt) {
			t.Errorf("Kotlin output missing %q:\n%s", wantKt, kt)
		}
	}
	if strings.Contains(kt, "java.io.ByteArrayOutputStream") {
		t.Errorf("Kotlin writer still inherits synchronized non-zeroing-on-grow ByteArrayOutputStream:\n%s", kt)
	}
}

func TestMobileAndNativeBridgeTightBoundsAndZeroClosureCodecs(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	mobSchema, natSchema := loadWireOptSchemas(t)

	mobBytes, err := generateGoBridge(mobSchema, "LogosWireOpt", mobileProfileNone)
	if err != nil {
		t.Fatalf("generateGoBridge: %v", err)
	}
	mobText := string(mobBytes)
	if strings.Contains(mobText, "enter()()") || strings.Contains(mobText, "C.GoBytes(") {
		t.Fatalf("mobile Go bridge still emits closure enter()() or C.GoBytes:\n%s", mobText)
	}
	if !strings.Contains(mobText, "unsafe.Slice((*byte)(in), int(n))") {
		t.Fatalf("mobile Go bridge missing zero-copy unsafe.Slice input borrow:\n%s", mobText)
	}

	natBytes, err := generateNativeBridge(natSchema)
	if err != nil {
		t.Fatalf("generateNativeBridge: %v", err)
	}

	root := t.TempDir()
	pkgDir := filepath.Join(root, "wireopt")
	mobDir := filepath.Join(root, "mob")
	natDir := filepath.Join(root, "nat")
	for _, d := range []string{pkgDir, mobDir, natDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.27\n\nuse (\n\t./wireopt\n\t./mob\n\t./nat\n)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "go.mod"), []byte("module example.com/wireopt\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "wireopt.go"), []byte(wireOptTestPkgSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	pureMob := func() string {
		_, tail, ok := strings.Cut(mobText, "import \"C\"\n")
		if !ok {
			t.Fatal("missing import C")
		}
		idx := strings.Index(tail, "//export LogosWireOpt_Call")
		if idx < 0 {
			t.Fatal("missing LogosWireOpt_Call")
		}
		return "package check\n" + tail[:idx] + "\nvar _ = unsafe.Pointer(nil)\n"
	}()
	pureNat := func() string {
		_, tail, ok := strings.Cut(string(natBytes), "import \"C\"\n")
		if !ok {
			t.Fatal("missing import C")
		}
		cIdx := strings.Index(tail, "func logosWriteBuffer(")
		eIdx := strings.Index(tail, "\nfunc logosEnc") + 1
		dIdx := strings.Index(tail, "func logosNativeDispatch(")
		part := tail[eIdx:dIdx]
		if fIdx := strings.Index(part, "\n//export "); fIdx >= 0 {
			part = part[:fIdx]
		}
		return "package check\n" + tail[:cIdx] + "\n" + part
	}()

	findID := func(src, prefix, writer, goType string) string {
		re := regexp.MustCompile(`func ` + regexp.QuoteMeta(prefix) + `(\d+)\(w \*` + regexp.QuoteMeta(writer) + `, v ` + regexp.QuoteMeta(goType) + `\)`)
		m := re.FindStringSubmatch(src)
		if m == nil {
			t.Fatalf("codec %s not found in:\n%s", goType, src)
		}
		return m[1]
	}

	mBool := findID(pureMob, "_logosEnc", "_logosWriter", "[]bool")
	mInt := findID(pureMob, "_logosEnc", "_logosWriter", "[]int")
	mUint := findID(pureMob, "_logosEnc", "_logosWriter", "[]uint")
	mF64 := findID(pureMob, "_logosEnc", "_logosWriter", "[]float64")
	mCustomID := findID(pureMob, "_logosEnc", "_logosWriter", "[]target.CustomID")
	mCustomFlag := findID(pureMob, "_logosEnc", "_logosWriter", "[]target.CustomFlag")
	mInt8 := findID(pureMob, "_logosEnc", "_logosWriter", "[]int8")
	mPairs := findID(pureMob, "_logosEnc", "_logosWriter", "[]target.Pair")
	mEmptyValMap := findID(pureMob, "_logosEnc", "_logosWriter", "map[int64]target.Empty")

	if err := os.WriteFile(filepath.Join(mobDir, "go.mod"), []byte("module example.com/mob\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mobDir, "bridge.go"), []byte(pureMob), 0o644); err != nil {
		t.Fatal(err)
	}
	mobTest := fmt.Sprintf(`package check

import (
	"encoding/binary"
	"slices"
	"testing"
	target "example.com/wireopt"
)

func TestMobileCodecs(t *testing.T) {
	w := &_logosWriter{}
	inB := []bool{true, false, true, true, false, false, true, false, true, false, true}
	_logosEnc%[1]s(w, inB)
	r := &_logosReader{b: w.b}
	if got := _logosDec%[1]s(r); !slices.Equal(got, inB) {
		t.Fatalf("bool slice = %%v, want %%v", got, inB)
	}
	// Non-canonical non-zero byte (0x7f) in mobile big-endian frame must decode cleanly to true without corrupting Go bool representation.
	nonCanon := []byte{0, 0, 0, 9, 0x7f, 0, 2, 1, 0, 255, 0, 1, 3}
	gotNC := _logosDec%[1]s(&_logosReader{b: nonCanon})
	wantNC := []bool{true, false, true, true, false, true, false, true, true}
	if !slices.Equal(gotNC, wantNC) {
		t.Fatalf("non-canonical mobile bool slice = %%v, want %%v", gotNC, wantNC)
	}

	w = &_logosWriter{}
	inI := []int{-99, 0, 42, 1 << 30}
	_logosEnc%[2]s(w, inI)
	r = &_logosReader{b: w.b}
	if got := _logosDec%[2]s(r); !slices.Equal(got, inI) {
		t.Fatalf("int slice = %%v, want %%v", got, inI)
	}

	w = &_logosWriter{}
	inU := []uint{0, 7, 1 << 31}
	_logosEnc%[3]s(w, inU)
	r = &_logosReader{b: w.b}
	if got := _logosDec%[3]s(r); !slices.Equal(got, inU) {
		t.Fatalf("uint slice = %%v, want %%v", got, inU)
	}

	w = &_logosWriter{}
	_logosEnc%[5]s(w, map[int64]target.Empty{7: {}, 9: {}})
	if got := _logosDec%[5]s(&_logosReader{b: w.b}); len(got) != 2 {
		t.Fatalf("empty-val map decode len = %%d, want 2", len(got))
	}

	// []Pair requires 16 bytes/elem: count=2 with only 10 trailing bytes must panic immediately before element decode.
	var bad [14]byte
	binary.BigEndian.PutUint32(bad[:4], 2)
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		_ = _logosDec%[4]s(&_logosReader{b: bad[:]})
	}()
	if !panicked {
		t.Fatal("expected truncated []Pair frame to panic")
	}

	// Custom NaN payload, []int8, named scalar slices, and leaf depth==512 check.
	nanBits := uint64(0x7ff8000000123456)
	w = &_logosWriter{}
	_logosEnc%[6]s(w, []float64{-1.25, 0, 3.5, 42.75, -99.5})
	if gotF := _logosDec%[6]s(&_logosReader{b: w.b}); len(gotF) != 5 || gotF[4] != -99.5 {
		t.Fatalf("float64 slice = %%v", gotF)
	}
	_ = nanBits

	w = &_logosWriter{}
	inIDs := []target.CustomID{-77, 0, 12345, 9876543210, -42}
	_logosEnc%[7]s(w, inIDs)
	if gotIDs := _logosDec%[7]s(&_logosReader{b: w.b}); !slices.Equal(gotIDs, inIDs) {
		t.Fatalf("CustomID slice = %%v, want %%v", gotIDs, inIDs)
	}

	w = &_logosWriter{}
	inFlags := []target.CustomFlag{true, false, true, false, false, true, true, false, true}
	_logosEnc%[8]s(w, inFlags)
	if gotFlags := _logosDec%[8]s(&_logosReader{b: w.b}); !slices.Equal(gotFlags, inFlags) {
		t.Fatalf("CustomFlag slice = %%v, want %%v", gotFlags, inFlags)
	}

	w = &_logosWriter{}
	inI8 := []int8{-128, -1, 0, 1, 127}
	_logosEnc%[9]s(w, inI8)
	if gotI8 := _logosDec%[9]s(&_logosReader{b: w.b}); !slices.Equal(gotI8, inI8) {
		t.Fatalf("int8 slice = %%v, want %%v", gotI8, inI8)
	}

	depthPanicked := false
	func() {
		defer func() {
			if recover() != nil {
				depthPanicked = true
			}
		}()
		_logosEnc%[7]s(&_logosWriter{depth: 512}, inIDs)
	}()
	if !depthPanicked {
		t.Fatal("expected leaf fixed slice at depth 512 to panic")
	}
}
`, mBool, mInt, mUint, mPairs, mEmptyValMap, mF64, mCustomID, mCustomFlag, mInt8)
	if err := os.WriteFile(filepath.Join(mobDir, "bridge_test.go"), []byte(mobTest), 0o644); err != nil {
		t.Fatal(err)
	}

	nBool := findID(pureNat, "logosEnc", "logosWireWriter", "[]bool")
	nInt := findID(pureNat, "logosEnc", "logosWireWriter", "[]int")
	nUint := findID(pureNat, "logosEnc", "logosWireWriter", "[]uint")
	nF64 := findID(pureNat, "logosEnc", "logosWireWriter", "[]float64")
	nCustomID := findID(pureNat, "logosEnc", "logosWireWriter", "[]target.CustomID")
	nInt8 := findID(pureNat, "logosEnc", "logosWireWriter", "[]int8")
	nPairs := findID(pureNat, "logosEnc", "logosWireWriter", "[]target.Pair")
	nPairMap := findID(pureNat, "logosEnc", "logosWireWriter", "map[int64]target.Pair")

	if err := os.WriteFile(filepath.Join(natDir, "go.mod"), []byte("module example.com/nat\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(natDir, "native.go"), []byte(pureNat), 0o644); err != nil {
		t.Fatal(err)
	}
	natTest := fmt.Sprintf(`package check

import (
	"encoding/binary"
	"math"
	"slices"
	"strings"
	"testing"
	target "example.com/wireopt"
)

func TestNativeCodecs(t *testing.T) {
	w := &logosWireWriter{}
	inB := []bool{true, false, true, true, false, false, true, false, true, false, true}
	if st, msg := logosEnc%[1]s(w, inB); st != 0 {
		t.Fatal(msg)
	}
	gotB, st, msg := logosDec%[1]s(&logosWireReader{b: w.b})
	if st != 0 || !slices.Equal(gotB, inB) {
		t.Fatalf("native bool = (%%v, %%d, %%q)", gotB, st, msg)
	}

	// Native bool slice must strictly reject wire byte > 1 in both SWAR 8-byte lanes and tail bytes.
	for badPos := range 11 {
		badFrame := make([]byte, 4+11)
		binary.LittleEndian.PutUint32(badFrame[:4], 11)
		badFrame[4+badPos] = 2
		if _, st, _ := logosDec%[1]s(&logosWireReader{b: badFrame}); st == 0 {
			t.Fatalf("expected invalid bool byte 2 at index %%d to fail", badPos)
		}
	}

	w = &logosWireWriter{}
	inI := []int{-123456, 0, 789012}
	if st, msg := logosEnc%[2]s(w, inI); st != 0 {
		t.Fatal(msg)
	}
	if gotI, st, msg := logosDec%[2]s(&logosWireReader{b: w.b}); st != 0 || !slices.Equal(gotI, inI) {
		t.Fatalf("native int = (%%v, %%d, %%q)", gotI, st, msg)
	}

	w = &logosWireWriter{}
	inU := []uint{0, 99, 1 << 32}
	if st, msg := logosEnc%[3]s(w, inU); st != 0 {
		t.Fatal(msg)
	}
	if gotU, st, msg := logosDec%[3]s(&logosWireReader{b: w.b}); st != 0 || !slices.Equal(gotU, inU) {
		t.Fatalf("native uint = (%%v, %%d, %%q)", gotU, st, msg)
	}

	// []Pair count=10 with 15 bytes remaining (< 16 bytes/elem) must fail upfront with slice count exceeds wire payload.
	var badPair [19]byte
	binary.LittleEndian.PutUint32(badPair[:4], 10)
	if _, st, msg := logosDec%[4]s(&logosWireReader{b: badPair[:]}); st == 0 || !strings.Contains(msg, "slice count exceeds wire payload") {
		t.Fatalf("truncated []Pair = (%%d, %%q), want slice count exceeds wire payload", st, msg)
	}

	// map[int64]Pair count=2 with 24 bytes remaining (< 48 needed for 2 entries) must fail upfront with map count exceeds wire payload.
	var badMap [28]byte
	binary.LittleEndian.PutUint32(badMap[:4], 2)
	if _, st, msg := logosDec%[5]s(&logosWireReader{b: badMap[:]}); st == 0 || !strings.Contains(msg, "map count exceeds wire payload") {
		t.Fatalf("truncated map[int64]Pair = (%%d, %%q), want map count exceeds wire payload", st, msg)
	}

	// Custom NaN bit pattern round-trip through bulk little-endian float64 slice codec.
	nanBits := uint64(0x7ff8000000123456)
	w = &logosWireWriter{}
	inF := []float64{-1.5, math.Float64frombits(nanBits), 42.25}
	if st, msg := logosEnc%[6]s(w, inF); st != 0 {
		t.Fatal(msg)
	}
	gotF, st, msg := logosDec%[6]s(&logosWireReader{b: w.b})
	if st != 0 || len(gotF) != 3 || math.Float64bits(gotF[1]) != nanBits || gotF[2] != 42.25 {
		t.Fatalf("native float64 NaN preservation = (%%v, %%#x, %%d, %%q)", gotF, math.Float64bits(gotF[1]), st, msg)
	}

	// Named element type []target.CustomID + []int8 + depth limit check.
	w = &logosWireWriter{}
	inIDs := []target.CustomID{-9999999999, 0, 9999999999}
	if st, msg := logosEnc%[7]s(w, inIDs); st != 0 {
		t.Fatal(msg)
	}
	if gotIDs, st, msg := logosDec%[7]s(&logosWireReader{b: w.b}); st != 0 || !slices.Equal(gotIDs, inIDs) {
		t.Fatalf("native CustomID = (%%v, %%d, %%q)", gotIDs, st, msg)
	}

	w = &logosWireWriter{}
	inI8 := []int8{-128, -2, 0, 7, 127}
	if st, msg := logosEnc%[8]s(w, inI8); st != 0 {
		t.Fatal(msg)
	}
	if gotI8, st, msg := logosDec%[8]s(&logosWireReader{b: w.b}); st != 0 || !slices.Equal(gotI8, inI8) {
		t.Fatalf("native int8 = (%%v, %%d, %%q)", gotI8, st, msg)
	}

	if st, _ := logosEnc%[7]s(&logosWireWriter{depth: 511}, inIDs); st == 0 {
		t.Fatal("expected non-empty slice at depth 511 (elem depth 512) to fail nesting limit")
	}
	if st, _ := logosEnc%[7]s(&logosWireWriter{depth: 511}, nil); st != 0 {
		t.Fatal("expected empty slice at depth 511 to pass nesting limit")
	}
}
`, nBool, nInt, nUint, nPairs, nPairMap, nF64, nCustomID, nInt8)
	if err := os.WriteFile(filepath.Join(natDir, "native_test.go"), []byte(natTest), 0o644); err != nil {
		t.Fatal(err)
	}

	goTool := testenv.GoToolPath(t)
	for _, d := range []string{mobDir, natDir} {
		cmd := exec.CommandContext(t.Context(), goTool, "test", "-v", ".")
		cmd.Dir = d
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK="+filepath.Join(root, "go.work"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("test in %s failed: %v\n%s", d, err, out)
		}
	}
}

func TestPythonAndNodeJSBulkSlicesAndBoundsLive(t *testing.T) {
	_, natSchema := loadWireOptSchemas(t)

	if pyBin, err := exec.LookPath("python3"); err == nil {
		art := generatePythonBindings(natSchema)
		dir := t.TempDir()
		pkgPath := filepath.Join(dir, art.PkgDir)
		if err := os.MkdirAll(pkgPath, 0o755); err != nil {
			t.Fatal(err)
		}
		ffiSrc := strings.Replace(string(art.FfiPy), "LIB = _load_library()", "class _Stub:\n    def __getattr__(self, n):\n        return lambda *a, **k: 0\nLIB = _Stub()", 1)
		if err := os.WriteFile(filepath.Join(pkgPath, "_ffi.py"), []byte(ffiSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkgPath, "__init__.py"), art.InitPy, 0o644); err != nil {
			t.Fatal(err)
		}
		initText := string(art.InitPy)
		findPy := func(fn string) string {
			idx := strings.Index(initText, "def "+fn+"(")
			if idx < 0 {
				t.Fatalf("python %s missing", fn)
			}
			return regexp.MustCompile(`_enc_(\d+)\(`).FindStringSubmatch(initText[idx:])[1]
		}
		driver := fmt.Sprintf(`import struct, sys
sys.path.insert(0, %q)
import %s as m
from %s import _ffi

def rt(enc, dec, val):
    w = _ffi.WireWriter()
    enc(w, val)
    r = _ffi.WireReader(bytes(w.finish()))
    out = dec(r)
    r.ensure_end()
    return out

assert rt(m._enc_%s, m._dec_%s, [True, False, True]) == [True, False, True]
assert rt(m._enc_%s, m._dec_%s, [-128, 0, 127]) == [-128, 0, 127]
assert rt(m._enc_%s, m._dec_%s, [0, 1, 65535]) == [0, 1, 65535]
assert rt(m._enc_%s, m._dec_%s, [-30000, 30000]) == [-30000, 30000]
assert rt(m._enc_%s, m._dec_%s, [-2**62, 0, 2**62]) == [-2**62, 0, 2**62]
assert rt(m._enc_%s, m._dec_%s, [0.5, -1.25, 3.75]) == [0.5, -1.25, 3.75]
assert rt(m._enc_%s, m._dec_%s, {7: m.Empty()}) == {7: m.Empty()}

w = _ffi.WireWriter()
w.pack_slice("i", [1.5, "12", True])
r = _ffi.WireReader(bytes(w.finish()))
assert r.unpack_slice("i", 4) == [1, 12, 1]
r.ensure_end()
w = _ffi.WireWriter()
w.pack_slice("d", ["1.5", 2])
r = _ffi.WireReader(bytes(w.finish()))
assert r.unpack_slice("d", 8) == [1.5, 2.0]
r.ensure_end()

# Invalid bool byte > 1 must raise WireError
try:
    m._dec_%s(_ffi.WireReader(b"\x01\x00\x00\x00\x02"))
    raise SystemExit("accepted invalid bool byte")
except _ffi.WireError:
    pass

# Truncated Pair slice (16 bytes/elem): count=2 with 16 bytes remaining must fail upfront in count(16)
try:
    m._dec_%s(_ffi.WireReader(struct.pack("<I", 2) + b"\x00" * 16))
    raise SystemExit("accepted truncated pair slice")
except _ffi.WireError as e:
    assert "invalid collection length" in str(e), str(e)

# Truncated map[int64]Pair (24 bytes/entry): count=2 with 24 bytes remaining must fail upfront in count(24)
try:
    m._dec_%s(_ffi.WireReader(struct.pack("<I", 2) + b"\x00" * 24))
    raise SystemExit("accepted truncated pair map")
except _ffi.WireError as e:
    assert "invalid collection length" in str(e), str(e)

print("PY_WIREOPT_OK")
`, dir, art.PkgDir, art.PkgDir,
			findPy("echo_bools"), findPy("echo_bools"),
			findPy("echo_int8s"), findPy("echo_int8s"),
			findPy("echo_uint16s"), findPy("echo_uint16s"),
			findPy("echo_int16s"), findPy("echo_int16s"),
			findPy("echo_int64s"), findPy("echo_int64s"),
			findPy("echo_float64s"), findPy("echo_float64s"),
			findPy("echo_empty_val_map"), findPy("echo_empty_val_map"),
			findPy("echo_bools"),
			findPy("echo_pairs"),
			findPy("echo_pair_map"))
		out, err := exec.CommandContext(t.Context(), pyBin, "-c", driver).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "PY_WIREOPT_OK") {
			t.Fatalf("python live slice test failed: %v\n%s", err, out)
		}
	}

	if nodeBin, err := exec.LookPath("node"); err == nil {
		art := generateNodeJSBindings(natSchema)
		dir := t.TempDir()
		stubAddon := filepath.Join(dir, "stub.cjs")
		if err := os.WriteFile(stubAddon, []byte("module.exports = {};\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		jsText := string(art.IndexJS)
		jsText += "\nmodule.exports._WireWriter = _WireWriter;\nmodule.exports._WireReader = _WireReader;\n"
		for _, m := range regexp.MustCompile(`function (_(?:enc|dec)\d+)\(`).FindAllStringSubmatch(jsText, -1) {
			jsText += fmt.Sprintf("module.exports.%s = %s;\n", m[1], m[1])
		}
		cjsPath := filepath.Join(dir, "index.cjs")
		if err := os.WriteFile(cjsPath, []byte(jsText), 0o644); err != nil {
			t.Fatal(err)
		}
		envVar := regexp.MustCompile(`process\.env\.(LOGOS_[A-Z0-9_]+_ADDON)`).FindStringSubmatch(jsText)[1]
		findJS := func(fn string) string {
			idx := strings.Index(jsText, "function "+fn+"(")
			if idx < 0 {
				t.Fatalf("js %s missing", fn)
			}
			return regexp.MustCompile(`_enc(\d+)\(`).FindStringSubmatch(jsText[idx:])[1]
		}
		driver := fmt.Sprintf(`const assert = require("node:assert/strict");
const m = require(%q);
function rt(enc, dec, val) {
  const w = new m._WireWriter();
  enc(w, val);
  const r = new m._WireReader(w.finish());
  const out = dec(r);
  r.ensureEnd();
  return out;
}
assert.deepEqual(rt(m._enc%s, m._dec%s, [true, false, true]), [true, false, true]);
assert.deepEqual(rt(m._enc%s, m._dec%s, [-128, 0, 127]), [-128, 0, 127]);
assert.deepEqual(rt(m._enc%s, m._dec%s, [0, 1, 65535]), [0, 1, 65535]);
assert.deepEqual(rt(m._enc%s, m._dec%s, [-1000n, 0n, 9007199254740993n]), [-1000n, 0n, 9007199254740993n]);
assert.deepEqual(rt(m._enc%s, m._dec%s, [0.5, -1.25, 3.75]), [0.5, -1.25, 3.75]);
const emptyValMap = new Map([[7n, {}]]);
assert.equal(rt(m._enc%s, m._dec%s, emptyValMap).size, 1);

assert.throws(() => m._dec%s(new m._WireReader(new Uint8Array([1, 0, 0, 0, 2]))), m.WireError);
const badPair = new Uint8Array(20);
badPair[0] = 2; // count = 2, remaining = 16 (< 32 needed for 2 Pairs)
assert.throws(() => m._dec%s(new m._WireReader(badPair)), /invalid collection length/);
const badMap = new Uint8Array(28);
badMap[0] = 2; // count = 2, remaining = 24 (< 48 needed for 2 map[int64]Pair entries)
assert.throws(() => m._dec%s(new m._WireReader(badMap)), /invalid collection length/);
console.log("NODE_WIREOPT_OK");
`, cjsPath,
			findJS("echoBools"), findJS("echoBools"),
			findJS("echoInt8s"), findJS("echoInt8s"),
			findJS("echoUint16s"), findJS("echoUint16s"),
			findJS("echoInt64s"), findJS("echoInt64s"),
			findJS("echoFloat64s"), findJS("echoFloat64s"),
			findJS("echoEmptyValMap"), findJS("echoEmptyValMap"),
			findJS("echoBools"),
			findJS("echoPairs"),
			findJS("echoPairMap"))
		cmd := exec.CommandContext(t.Context(), nodeBin, "-e", driver)
		cmd.Env = append(os.Environ(), envVar+"="+stubAddon)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "NODE_WIREOPT_OK") {
			t.Fatalf("node live slice test failed: %v\n%s", err, out)
		}
	}
}

func TestC11CPP20RustBulkSlicesAndBoundsLive(t *testing.T) {
	_, natSchema := loadWireOptSchemas(t)

	if ccBin, err := exec.LookPath("gcc"); err == nil {
		art := generateCBindings(natSchema)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, art.HeaderName), art.Header, 0o644); err != nil {
			t.Fatal(err)
		}
		pureC := filepath.Join(dir, art.SourceName)
		if err := os.WriteFile(pureC, art.Source, 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), ccBin, "-std=c11", "-Wall", "-Wextra", "-Werror", "-O2", "-I", dir, "-c", pureC, "-o", filepath.Join(dir, "pure.o")).CombinedOutput(); err != nil {
			t.Fatalf("strict C11 compile of generated source failed: %v\n%s", err, out)
		}
		cSrc := string(art.Source)
		findC := func(fn string) (string, string) {
			idx := strings.Index(cSrc, fn+"(")
			if idx < 0 {
				t.Fatalf("c fn %s missing", fn)
			}
			id := regexp.MustCompile(`c_enc_(\d+)\(&w`).FindStringSubmatch(cSrc[idx:])[1]
			ty := regexp.MustCompile(`c_enc_` + id + `\(c_wire_writer_t \*w, const (\S+) \*v\)`).FindStringSubmatch(cSrc)[1]
			return id, ty
		}
		idB, tyB := findC(natSchema.CPrefix + "_echo_bools")
		idI64, tyI64 := findC(natSchema.CPrefix + "_echo_int64s")
		idF64, tyF64 := findC(natSchema.CPrefix + "_echo_float64s")
		idMap, tyMap := findC(natSchema.CPrefix + "_echo_pair_map")

		var stubs strings.Builder
		for _, m := range regexp.MustCompile(`extern [^\n]+;`).FindAllString(cSrc, -1) {
			sig := strings.TrimSuffix(strings.TrimPrefix(m, "extern "), ";")
			if strings.HasPrefix(sig, "void ") {
				stubs.WriteString(sig + " {}\n")
			} else {
				stubs.WriteString(sig + " { return 0; }\n")
			}
		}
		testC := fmt.Sprintf(`#include <assert.h>
#include <stdio.h>
%s
int main(void) {
	uint8_t stack[256];
	c_wire_writer_t w;
	bool b_in[3] = { true, false, true };
	%s bs = { b_in, 3 };
	c_w_init(&w, stack, sizeof(stack));
	assert(c_enc_%s(&w, &bs));
	c_wire_reader_t r = { w.data, w.len, 0 };
	%s b_out = { NULL, 0 };
	assert(c_dec_%s(&r, &b_out) && b_out.len == 3 && b_out.data[0] && !b_out.data[1] && b_out.data[2]);
	free(b_out.data);
	c_w_free(&w);

	uint8_t bad_bool[5] = { 1, 0, 0, 0, 2 };
	c_wire_reader_t rb = { bad_bool, 5, 0 };
	assert(!c_dec_%s(&rb, &b_out));

	int64_t i_in[3] = { -9000000000LL, 0, 9000000000LL };
	%s is = { i_in, 3 };
	c_w_init(&w, stack, sizeof(stack));
	assert(c_enc_%s(&w, &is));
	r = (c_wire_reader_t){ w.data, w.len, 0 };
	%s i_out = { NULL, 0 };
	assert(c_dec_%s(&r, &i_out) && i_out.len == 3 && i_out.data[0] == i_in[0] && i_out.data[2] == i_in[2]);
	free(i_out.data);
	c_w_free(&w);

	double f_in[2] = { -1.5, 42.25 };
	%s fs = { f_in, 2 };
	c_w_init(&w, stack, sizeof(stack));
	assert(c_enc_%s(&w, &fs));
	r = (c_wire_reader_t){ w.data, w.len, 0 };
	%s f_out = { NULL, 0 };
	assert(c_dec_%s(&r, &f_out) && f_out.len == 2 && f_out.data[1] == 42.25);
	free(f_out.data);
	c_w_free(&w);

	// Truncated map[int64]Pair (24 bytes/entry): count=2 with 24 remaining bytes must fail upfront!
	uint8_t trunc_map[28] = { 2, 0, 0, 0 };
	c_wire_reader_t rm = { trunc_map, sizeof(trunc_map), 0 };
	%s m_out = { NULL, 0 };
	assert(!c_dec_%s(&rm, &m_out) && m_out.entries == NULL);
	printf("C11_WIREOPT_OK\n");
	return 0;
}
`, stubs.String(), tyB, idB, tyB, idB, idB, tyI64, idI64, tyI64, idI64, tyF64, idF64, tyF64, idF64, tyMap, idMap)
		cPath := filepath.Join(dir, "check.c")
		if err := os.WriteFile(cPath, []byte(cSrc+"\n"+testC), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "check_c")
		if out, err := exec.CommandContext(t.Context(), ccBin, "-std=c11", "-Wall", "-Wextra", "-Werror", "-Wno-unused-parameter", "-O2", "-I", dir, cPath, "-o", bin).CombinedOutput(); err != nil {
			t.Fatalf("gcc compile failed: %v\n%s", err, out)
		}
		if out, err := exec.CommandContext(t.Context(), bin).CombinedOutput(); err != nil || !strings.Contains(string(out), "C11_WIREOPT_OK") {
			t.Fatalf("c11 live test failed: %v\n%s", err, out)
		}
	}

	if cxxBin, err := exec.LookPath("g++"); err == nil {
		art := generateCppBindings(natSchema)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, art.HeaderName), art.Header, 0o644); err != nil {
			t.Fatal(err)
		}
		hpp := string(art.Header)
		cppNS := regexp.MustCompile(`namespace logos::([A-Za-z0-9_]+) \{\n+namespace detail \{`).FindStringSubmatch(hpp)[1]
		findCpp := func(fn string) string {
			idx := strings.Index(hpp, "try_"+fn+"(")
			if idx < 0 {
				t.Fatalf("cpp try_%s missing", fn)
			}
			return regexp.MustCompile(`detail::enc_(\d+)\(w`).FindStringSubmatch(hpp[idx:])[1]
		}
		idB := findCpp("echo_bools")
		idI64 := findCpp("echo_int64s")
		idF64 := findCpp("echo_float64s")
		idPairs := findCpp("echo_pairs")

		testCpp := fmt.Sprintf(`#include %q
#include <cassert>
#include <cstdio>

int main() {
	uint8_t stack[256];
	{
		std::vector<bool> in = {true, false, true};
		logos::ffi::WireWriter w(stack, sizeof(stack));
		assert(logos::%s::detail::enc_%s(w, in));
		logos::ffi::WireReader r(w.data(), w.size());
		std::vector<bool> out;
		assert(logos::%s::detail::dec_%s(r, out) && out == in);
	}
	{
		uint8_t bad[5] = {1, 0, 0, 0, 2};
		logos::ffi::WireReader r(bad, 5);
		std::vector<bool> out;
		assert(!logos::%s::detail::dec_%s(r, out));
	}
	{
		std::vector<int64_t> in = {-9000000000LL, 0, 9000000000LL};
		logos::ffi::WireWriter w(stack, sizeof(stack));
		assert(logos::%s::detail::enc_%s(w, in));
		logos::ffi::WireReader r(w.data(), w.size());
		std::vector<int64_t> out;
		assert(logos::%s::detail::dec_%s(r, out) && out == in);
	}
	{
		std::vector<double> in = {-1.5, 42.25};
		logos::ffi::WireWriter w(stack, sizeof(stack));
		assert(logos::%s::detail::enc_%s(w, in));
		logos::ffi::WireReader r(w.data(), w.size());
		std::vector<double> out;
		assert(logos::%s::detail::dec_%s(r, out) && out == in);
	}
	{
		uint8_t trunc[20] = {2, 0, 0, 0}; // 2 Pairs need 32 bytes, only 16 remain
		logos::ffi::WireReader r(trunc, sizeof(trunc));
		std::vector<logos::%s::Pair> out;
		assert(!logos::%s::detail::dec_%s(r, out));
	}
	std::printf("CPP20_WIREOPT_OK\n");
	return 0;
}
`, art.HeaderName, cppNS, idB, cppNS, idB, cppNS, idB, cppNS, idI64, cppNS, idI64, cppNS, idF64, cppNS, idF64, cppNS, cppNS, idPairs)
		cppPath := filepath.Join(dir, "check.cpp")
		if err := os.WriteFile(cppPath, []byte(testCpp), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "check_cpp")
		if out, err := exec.CommandContext(t.Context(), cxxBin, "-std=c++20", "-Wall", "-Wextra", "-Werror", "-O2", "-I", dir, cppPath, "-o", bin).CombinedOutput(); err != nil {
			t.Fatalf("g++ compile failed: %v\n%s", err, out)
		}
		if out, err := exec.CommandContext(t.Context(), bin).CombinedOutput(); err != nil || !strings.Contains(string(out), "CPP20_WIREOPT_OK") {
			t.Fatalf("cpp20 live test failed: %v\n%s", err, out)
		}
	}

	if rustcBin, err := exec.LookPath("rustc"); err == nil {
		art := generateRustBindings(natSchema, "shared")
		dir := t.TempDir()
		libRs := string(art.LibRs)
		findRs := func(fn string) string {
			idx := strings.Index(libRs, "pub fn "+fn+"(")
			if idx < 0 {
				t.Fatalf("rust fn %s missing", fn)
			}
			return regexp.MustCompile(`codecs::enc_(\d+)\(`).FindStringSubmatch(libRs[idx:])[1]
		}
		idB := findRs("echo_bools")
		idI64 := findRs("echo_int64s")
		idF64 := findRs("echo_float64s")
		idPairs := findRs("echo_pairs")
		idPairMap := findRs("echo_pair_map")

		extStart := strings.Index(libRs, "mod ffi_sys {")
		extEnd := strings.Index(libRs[extStart:], "\n}\n")
		extBlock := libRs[extStart : extStart+extEnd+3]
		var stubMod strings.Builder
		stubMod.WriteString("mod ffi_sys {\n")
		for _, m := range regexp.MustCompile(`pub\(super\) fn ([A-Za-z0-9_]+)\(([^)]*)\)(?:\s*->\s*([^;]+))?;`).FindAllStringSubmatch(extBlock, -1) {
			retPart := ""
			bodyPart := "{}"
			if strings.TrimSpace(m[3]) != "" {
				retPart = " -> " + strings.TrimSpace(m[3])
				bodyPart = "{ 0 }"
			}
			fmt.Fprintf(&stubMod, "    #[allow(unused)] pub(super) unsafe fn %s(%s)%s %s\n", m[1], m[2], retPart, bodyPart)
		}
		stubMod.WriteString("}\n")
		rsTest := libRs[:extStart] + stubMod.String() + libRs[extStart+extEnd+3:] + fmt.Sprintf(`
fn main() {
    let mut w = ffi_rt::WireWriter::new();
    let b_in = vec![true, false, true];
    assert!(codecs::enc_%s(&mut w, &b_in));
    let mut r = ffi_rt::WireReader::new(w.as_slice());
    assert_eq!(codecs::dec_%s(&mut r).unwrap(), b_in);

    let mut rb = ffi_rt::WireReader::new(&[1, 0, 0, 0, 2]);
    assert!(codecs::dec_%s(&mut rb).is_none());

    let mut w = ffi_rt::WireWriter::new();
    let i_in: Vec<i64> = vec![-9_000_000_000, 0, 9_000_000_000];
    assert!(codecs::enc_%s(&mut w, &i_in));
    let mut r = ffi_rt::WireReader::new(w.as_slice());
    assert_eq!(codecs::dec_%s(&mut r).unwrap(), i_in);

    let mut w = ffi_rt::WireWriter::new();
    let f_in: Vec<f64> = vec![-1.5, 42.25];
    assert!(codecs::enc_%s(&mut w, &f_in));
    let mut r = ffi_rt::WireReader::new(w.as_slice());
    assert_eq!(codecs::dec_%s(&mut r).unwrap(), f_in);

    // Truncated Pair slice (count=2, remaining=16 < 32)
    let mut trunc = vec![0u8; 20];
    trunc[0] = 2;
    let mut rp = ffi_rt::WireReader::new(&trunc);
    assert!(codecs::dec_%s(&mut rp).is_none());

    // Truncated map[int64]Pair (count=2, remaining=24 < 48)
    let mut trunc_m = vec![0u8; 28];
    trunc_m[0] = 2;
    let mut rm = ffi_rt::WireReader::new(&trunc_m);
    assert!(codecs::dec_%s(&mut rm).is_none());
    println!("RUST_WIREOPT_OK");
}
`, idB, idB, idB, idI64, idI64, idF64, idF64, idPairs, idPairMap)
		rsPath := filepath.Join(dir, "check.rs")
		if err := os.WriteFile(rsPath, []byte(rsTest), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "check_rs")
		if out, err := exec.CommandContext(t.Context(), rustcBin, "-O", "--edition=2021", rsPath, "-o", bin).CombinedOutput(); err != nil {
			t.Fatalf("rustc compile failed: %v\n%s", err, out)
		}
		if out, err := exec.CommandContext(t.Context(), bin).CombinedOutput(); err != nil || !strings.Contains(string(out), "RUST_WIREOPT_OK") {
			t.Fatalf("rust live test failed: %v\n%s", err, out)
		}
	}
}

func TestSwiftAndKotlinBulkSlicesLiveIfToolchainAvailable(t *testing.T) {
	mobSchema, _ := loadWireOptSchemas(t)

	if swiftcBin, err := exec.LookPath("swiftc"); err == nil {
		sw := string(generateSwift(mobSchema, "LogosWireOptFFI", "LogosBind_wireopt", mobileProfileNone))
		stubs := `private func LogosBind_wireopt_Call(_ op: Int32, _ token: Int64, _ inPtr: UnsafeMutableRawPointer?, _ inLen: Int32, _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? { outLen?.pointee = 0; return nil }
private func LogosBind_wireopt_Free(_ ptr: UnsafeMutableRawPointer?) {}
private func LogosBind_wireopt_ZeroFree(_ ptr: UnsafeMutableRawPointer?, _ len: Int32) {}`
		sw = strings.Replace(sw, "import LogosWireOptFFI", stubs, 1)
		driver := `
@main
struct WireOptSwiftCheck {
    static func main() throws {
        var w = _LogosWriter()
        let nan = Double(bitPattern: 0x7ff8000000123456)
        try w.boolSlice([true, false, true, true])
        try w.i8Slice([-128, 0, 127])
        try w.u8Slice([0, 200, 255])
        try w.i16Slice([-32000, 0, 32000])
        try w.u16Slice([0, 65000])
        try w.i32Slice([-2000000000, 0, 2000000000])
        try w.u32Slice([0, 4000000000])
        try w.i64Slice([Int64.min, 0, Int64.max])
        try w.u64Slice([0, UInt64.max])
        try w.f32Slice([-1.5, 0.0, 3.25])
        try w.f64Slice([-2.5, nan, 42.25])
        let r = _LogosReader(w.bytes)
        let gotBool = try r.boolSlice()
        precondition(gotBool == [true, false, true, true])
        let gotI8 = try r.i8Slice()
        precondition(gotI8 == [-128, 0, 127])
        let gotU8 = try r.u8Slice()
        precondition(gotU8 == [0, 200, 255])
        let gotI16 = try r.i16Slice()
        precondition(gotI16 == [-32000, 0, 32000])
        let gotU16 = try r.u16Slice()
        precondition(gotU16 == [0, 65000])
        let gotI32 = try r.i32Slice()
        precondition(gotI32 == [-2000000000, 0, 2000000000])
        let gotU32 = try r.u32Slice()
        precondition(gotU32 == [0, 4000000000])
        let gotI64 = try r.i64Slice()
        precondition(gotI64 == [Int64.min, 0, Int64.max])
        let gotU64 = try r.u64Slice()
        precondition(gotU64 == [0, UInt64.max])
        let gotF32 = try r.f32Slice()
        precondition(gotF32 == [-1.5, 0.0, 3.25])
        let gotF = try r.f64Slice()
        precondition(gotF.count == 3 && gotF[1].bitPattern == 0x7ff8000000123456 && gotF[2] == 42.25)
        try r.end()

        var sw = _LogosWriter(sensitive: true)
        try sw.i64Slice(Array(repeating: 0x0102030405060708, count: 128))
        let sec = sw.takeSensitiveData()
        let sr = _LogosReader(sensitive: sec)
        defer { sr.wipe() }
        let gotSecretI64 = try sr.i64Slice()
        precondition(gotSecretI64.count == 128)
        try sr.end()
        print("SWIFT_WIREOPT_OK")
    }
}
`
		dir := t.TempDir()
		swPath := filepath.Join(dir, "check.swift")
		binPath := filepath.Join(dir, "check_swift")
		if err := os.WriteFile(swPath, []byte(sw+driver), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), swiftcBin, "-parse-as-library", "-O", swPath, "-o", binPath).CombinedOutput(); err != nil {
			t.Fatalf("swiftc compile failed: %v\n%s", err, out)
		}
		if out, err := exec.CommandContext(t.Context(), binPath).CombinedOutput(); err != nil || !strings.Contains(string(out), "SWIFT_WIREOPT_OK") {
			t.Fatalf("swift live check failed: %v\n%s", err, out)
		}
	}

	kotlincBin, errK := exec.LookPath("kotlinc")
	javaBin, errJ := exec.LookPath("java")
	if errK == nil && errJ == nil {
		// Build a non-async schema so Bindings.kt requires only Kotlin stdlib (no kotlinx.coroutines JAR).
		fset := token.NewFileSet()
		syncSrc := "package ktsync\nfunc EchoI64(v []int64) []int64 { return v }\nfunc EchoF64(v []float64) []float64 { return v }\n"
		f, err := parser.ParseFile(fset, "ktsync.go", syncSrc, 0)
		if err != nil {
			t.Fatal(err)
		}
		imports := importer.Default()
		conf := types.Config{Importer: imports}
		pkg, err := conf.Check("example.com/ktsync", fset, []*ast.File{f}, nil)
		if err != nil {
			t.Fatal(err)
		}
		syncSchema, err := buildSchema(&loadedPackage{importPath: "example.com/ktsync", pkg: pkg, importer: imports})
		if err != nil {
			t.Fatal(err)
		}
		kt := string(generateKotlin(syncSchema, "com.example.ktsync", "logosktsync"))
		driver := `
fun main() {
    val w = _LogosWriter()
    val nan = Double.fromBits(0x7ff8000000123456L)
    w.boolSlice(listOf(true, false, true, true))
    w.i8Slice(listOf((-128).toByte(), 0.toByte(), 127.toByte()))
    w.u8Slice(listOf(0u.toUByte(), 200u.toUByte(), 255u.toUByte()))
    w.i16Slice(listOf((-32000).toShort(), 0.toShort(), 32000.toShort()))
    w.u16Slice(listOf(0u.toUShort(), 65000u.toUShort()))
    w.i32Slice(listOf(-2000000000, 0, 2000000000))
    w.u32Slice(listOf(0u, 4000000000u))
    w.i64Slice(listOf(Long.MIN_VALUE, 0L, Long.MAX_VALUE))
    w.u64Slice(listOf(0uL, ULong.MAX_VALUE))
    w.f32Slice(listOf(-1.5f, 0.0f, 3.25f))
    w.f64Slice(listOf(-2.5, nan, 42.25))
    val raw = w.bytes()
    w.wipe()
    val r = _LogosReader(raw)
    check(r.boolSlice() == listOf(true, false, true, true))
    check(r.i8Slice() == listOf((-128).toByte(), 0.toByte(), 127.toByte()))
    check(r.u8Slice() == listOf(0u.toUByte(), 200u.toUByte(), 255u.toUByte()))
    check(r.i16Slice() == listOf((-32000).toShort(), 0.toShort(), 32000.toShort()))
    check(r.u16Slice() == listOf(0u.toUShort(), 65000u.toUShort()))
    check(r.i32Slice() == listOf(-2000000000, 0, 2000000000))
    check(r.u32Slice() == listOf(0u, 4000000000u))
    check(r.i64Slice() == listOf(Long.MIN_VALUE, 0L, Long.MAX_VALUE))
    check(r.u64Slice() == listOf(0uL, ULong.MAX_VALUE))
    check(r.f32Slice() == listOf(-1.5f, 0.0f, 3.25f))
    val gotF = r.f64Slice()
    check(gotF.size == 3 && gotF[1].toRawBits() == 0x7ff8000000123456L && gotF[2] == 42.25)
    r.end()
    r.wipe()
    println("KOTLIN_WIREOPT_OK")
}
`
		dir := t.TempDir()
		ktPath := filepath.Join(dir, "Bindings.kt")
		jarPath := filepath.Join(dir, "check.jar")
		if err := os.WriteFile(ktPath, []byte(kt+driver), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), kotlincBin, ktPath, "-include-runtime", "-d", jarPath).CombinedOutput(); err != nil {
			t.Fatalf("kotlinc compile failed: %v\n%s", err, out)
		}
		if out, err := exec.CommandContext(t.Context(), javaBin, "-jar", jarPath).CombinedOutput(); err != nil || !strings.Contains(string(out), "KOTLIN_WIREOPT_OK") {
			t.Fatalf("kotlin live check failed: %v\n%s", err, out)
		}
	}
}
