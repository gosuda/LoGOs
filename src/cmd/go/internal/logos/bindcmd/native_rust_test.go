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
	"strconv"
	"strings"
	"testing"
)

func TestRustCodegenCollisionsAndRecursion(t *testing.T) {
	const src = `package p

type Result struct {
	Type string
	Fn   int32
}

type Node struct {
	Value int64
	Next  *Node
}

func Match(in Result) Node { return Node{Value: int64(in.Fn)} }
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
	art := generateRustBindings(s, "shared")
	libRs := string(art.LibRs)
	for _, want := range []string{
		"pub struct Result {",
		"pub type_: String,",
		"pub fn_: i32,",
		"pub next: Option<Box<Node>>,",
		"pub fn match_(in_: &Result) -> crate::ffi_rt::Result<Node>",
	} {
		if !strings.Contains(libRs, want) {
			t.Errorf("Rust lib.rs missing %q:\n%s", want, libRs)
		}
	}
	if strings.Contains(libRs, "pub use ffi_rt::Result;") {
		t.Errorf("Rust lib.rs re-exported ffi_rt::Result despite colliding user Result struct:\n%s", libRs)
	}
	if !strings.Contains(libRs, "LD_LIBRARY_PATH") || !strings.Contains(libRs, "does not propagate") {
		t.Errorf("shared Rust crate lacks downstream loader-path documentation:\n%s", libRs)
	}
}

func TestWriteRustSourceRejectsPackagedLibrary(t *testing.T) {
	imports := importer.Default()
	bound := checkSource(t, imports, `package p
func Answer() int32 { return 42 }
`)
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	libDir := filepath.Join(out, "lib")
	if err := os.MkdirAll(libDir, 0o777); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(libDir, "lib"+s.Library+".so")
	if err := os.WriteFile(stale, []byte("stale"), 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{bridge: []byte("package bridge\n")}
	if err := writeRustTarget(out, "source", s, built); err == nil || !strings.Contains(err.Error(), "stale native library") {
		t.Fatalf("source regeneration error = %v, want stale native library diagnostic", err)
	}
	if _, err := os.Stat(filepath.Join(out, "src", "lib.rs")); !os.IsNotExist(err) {
		t.Fatalf("crate sources were rewritten before rejecting the stale library: %v", err)
	}
}

func TestRustCodegenDocumentsUTF8StringBoundary(t *testing.T) {
	imports := importer.Default()
	bound := checkSource(t, imports, `package p
func Echo(s string) string { return s }
`)
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	libRs := string(generateRustBindings(s, "shared").LibRs)
	for _, want := range []string{
		"//! # String compatibility",
		"non-UTF-8 string",
		"std::str::from_utf8(b).ok().map(str::to_owned)",
	} {
		if !strings.Contains(libRs, want) {
			t.Fatalf("Rust lib.rs missing UTF-8 string compatibility contract %q:\n%s", want, libRs)
		}
	}
}

func TestRustCustomPrefixesUseDistinctLibraryNames(t *testing.T) {
	imports := importer.Default()
	bound := checkSource(t, imports, `package vault
func Answer() int32 { return 42 }
`)
	seen := make(map[string]bool)
	for _, prefix := range []string{"west", "east"} {
		s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, nil, prefix)
		if err != nil {
			t.Fatal(err)
		}
		lib := s.rustLibrary()
		wantLib := prefix + "-logosvault"
		if lib != wantLib {
			t.Errorf("rustLibrary() = %q, want %q", lib, wantLib)
		}
		if seen[lib] {
			t.Errorf("rustLibrary() = %q for prefix %q was already seen", lib, prefix)
		}
		seen[lib] = true
		art := generateRustBindings(s, "static")
		buildRs := string(art.BuildRs)
		for _, want := range []string{
			"lib" + wantLib + ".a",
			"static=" + wantLib,
			"dylib=" + wantLib,
		} {
			if !strings.Contains(buildRs, want) {
				t.Errorf("Rust build.rs for prefix %q missing %q:\n%s", prefix, want, buildRs)
			}
		}
		if got := nativeLibraryFilename("linux", "static", lib, ""); got != "lib"+wantLib+".a" {
			t.Errorf("nativeLibraryFilename(linux, static) = %q, want %q", got, "lib"+wantLib+".a")
		}
		if got := nativeLibraryFilename("linux", "shared", lib, ""); got != "lib"+wantLib+".so" {
			t.Errorf("nativeLibraryFilename(linux, shared) = %q, want %q", got, "lib"+wantLib+".so")
		}
		out := t.TempDir()
		libDir := filepath.Join(out, "lib")
		if err := os.MkdirAll(libDir, 0o777); err != nil {
			t.Fatal(err)
		}
		stale := filepath.Join(libDir, "lib"+wantLib+".a")
		if err := os.WriteFile(stale, []byte("stale"), 0o666); err != nil {
			t.Fatal(err)
		}
		built := &nativeBuildOutput{bridge: []byte("package bridge\n")}
		if err := writeRustTarget(out, "source", s, built); err == nil || !strings.Contains(err.Error(), stale) {
			t.Fatalf("source regeneration error = %v, want stale native library %q diagnostic", err, stale)
		}
	}
	if len(seen) != 2 {
		t.Errorf("got %d distinct rust libraries %v, want 2", len(seen), seen)
	}
}

func TestRustCustomLibraryCannotCollideWithDefaultNamespace(t *testing.T) {
	imports := importer.Default()
	defaultBound := checkSource(t, imports, `package vault
func Answer() int32 { return 42 }
`)
	defaultSchema, err := extractNativeSchema(defaultBound, sourceImporter{imports, defaultBound}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	customBound := checkSource(t, imports, `package ledger
func Answer() int32 { return 42 }
`)
	customSchema, err := extractNativeSchema(customBound, sourceImporter{imports, customBound}, nil, "logosvault")
	if err != nil {
		t.Fatal(err)
	}
	if defaultSchema.rustLibrary() != "logosvault" {
		t.Fatalf("default rustLibrary() = %q, want logosvault", defaultSchema.rustLibrary())
	}
	if customSchema.rustLibrary() != "logosvault-logosledger" {
		t.Fatalf("custom rustLibrary() = %q, want logosvault-logosledger", customSchema.rustLibrary())
	}
	if customSchema.rustLibrary() == defaultSchema.rustLibrary() {
		t.Fatalf("custom and default Rust libraries collide at %q", customSchema.rustLibrary())
	}
}

func rustTestSchema(t *testing.T) *nativeSchema {
	t.Helper()
	imports := importer.Default()
	bound := checkSource(t, imports, `package p
func Answer() int32 { return 42 }
`)
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWriteRustRejectsHandwrittenCargoToml(t *testing.T) {
	s := rustTestSchema(t)
	out := t.TempDir()
	cargoToml := filepath.Join(out, "Cargo.toml")
	handwritten := []byte("[package]\nname = \"handwritten\"\nversion = \"0.1.0\"\nedition = \"2021\"\n")
	if err := os.WriteFile(cargoToml, handwritten, 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{bridge: []byte("package bridge\n")}
	err := writeRustTarget(out, "source", s, built)
	msg := ""
	if err != nil {
		msg = strings.ToLower(err.Error())
	}
	if err == nil || !(strings.Contains(msg, "clean") || strings.Contains(msg, "generated") || strings.Contains(msg, "handwritten") || strings.Contains(msg, "empty")) {
		t.Fatalf("handwritten Cargo.toml error = %v, want clean-output-directory diagnostic", err)
	}
	got, err := os.ReadFile(cargoToml)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(handwritten) {
		t.Errorf("handwritten Cargo.toml was modified:\n got: %q\nwant: %q", got, handwritten)
	}
	var written []string
	if err := filepath.WalkDir(out, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			written = append(written, path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[0] != cargoToml {
		t.Errorf("writeRustTarget wrote %v before rejecting handwritten Cargo.toml", written)
	}
}

func TestWriteRustRejectsHandwrittenLibRs(t *testing.T) {
	s := rustTestSchema(t)
	out := t.TempDir()
	libRs := filepath.Join(out, "src", "lib.rs")
	if err := os.MkdirAll(filepath.Dir(libRs), 0o777); err != nil {
		t.Fatal(err)
	}
	handwritten := []byte("// handwritten\npub fn answer() {}\n")
	if err := os.WriteFile(libRs, handwritten, 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{bridge: []byte("package bridge\n")}
	err := writeRustTarget(out, "source", s, built)
	msg := ""
	if err != nil {
		msg = strings.ToLower(err.Error())
	}
	if err == nil || !(strings.Contains(msg, "clean") || strings.Contains(msg, "generated") || strings.Contains(msg, "handwritten") || strings.Contains(msg, "empty")) {
		t.Fatalf("handwritten src/lib.rs error = %v, want clean-output-directory diagnostic", err)
	}
	got, err := os.ReadFile(libRs)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(handwritten) {
		t.Errorf("handwritten src/lib.rs was modified:\n got: %q\nwant: %q", got, handwritten)
	}
	var written []string
	if err := filepath.WalkDir(out, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			written = append(written, path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[0] != libRs {
		t.Errorf("writeRustTarget wrote %v before rejecting handwritten src/lib.rs", written)
	}
}

func TestWriteRustRegenerationAllowsGeneratedFiles(t *testing.T) {
	s := rustTestSchema(t)
	out := t.TempDir()
	built := &nativeBuildOutput{bridge: []byte("package bridge\n")}
	if err := writeRustTarget(out, "source", s, built); err != nil {
		t.Fatalf("initial source generation failed: %v", err)
	}
	for _, path := range []string{filepath.Join(out, "src", "lib.rs"), filepath.Join(out, "build.rs")} {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		edited := append(contents, []byte("\n// local edit below the generated header\n")...)
		if err := os.WriteFile(path, edited, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeRustTarget(out, "source", s, built); err != nil {
		t.Fatalf("source regeneration over generated files failed: %v", err)
	}
	libRs, err := os.ReadFile(filepath.Join(out, "src", "lib.rs"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(libRs), "answer") {
		t.Errorf("regenerated src/lib.rs does not contain answer:\n%s", libRs)
	}
}

func TestEndToEndBindRustSharedAndStatic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live Rust cargo test in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	switch runtime.GOOS {
	case "linux", "darwin":
	default:
		t.Skipf("skipping live Rust cargo test on %s", runtime.GOOS)
	}
	cargoBin, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo not available")
	}
	logos := logosBinary(t)
	modDir := writeSampleLogosModule(t)
	vaultFile := filepath.Join(modDir, "vault.lgo")
	vaultSrc, err := os.ReadFile(vaultFile)
	if err != nil {
		t.Fatal(err)
	}
	vaultSrc = append(vaultSrc, []byte(`
func CollisionEcho(fastOut int32, elen int32) int32 {
	return fastOut + elen
}

func InvalidString() string { return string([]byte{0xff}) }
`)...)
	if err := os.WriteFile(vaultFile, vaultSrc, 0o666); err != nil {
		t.Fatal(err)
	}

	const rustIntegrationTest = `use logos_vault::*;
use std::collections::BTreeMap;
use std::sync::Arc;
use std::thread;
use std::time::Duration;

#[test]
fn end_to_end_ffi() {
    // 1. Register-direct scalar fast-path & GoError.
    assert_eq!(fast_mul(6, 7).unwrap(), 42);
    assert_eq!(fast_mul(-11, 4).unwrap(), -44);
    assert_eq!(collision_echo(40, 2).unwrap(), 42);
    match invalid_string() {
        Err(LogosError::Wire(_)) => {}
        other => panic!("expected non-UTF-8 Go string rejection, got {:?}", other),
    }

    let q = safe_div(21.0, 2.0).unwrap();
    assert!((q - 10.5).abs() < 1e-9);
    match safe_div(1.0, 0.0) {
        Err(LogosError::Go(msg)) => assert!(msg.contains("divide by zero"), "msg={}", msg),
        other => panic!("expected Go error, got {:?}", other),
    }

    // 2. Panic containment across FFI boundary.
    match trigger_panic("rust2021") {
        Err(LogosError::Panic(msg)) => assert!(msg.contains("boom:rust2021"), "msg={}", msg),
        other => panic!("expected Panic error, got {:?}", other),
    }

    // 3. Send + Sync + Drop handle & explicit close InvalidHandle safety.
    let vault = Arc::new(new_vault(100).unwrap());
    assert!(vault.is_open());
    let v_thread = Arc::clone(&vault);
    let th = thread::spawn(move || v_thread.add(25).unwrap());
    assert_eq!(th.join().unwrap(), 125);
    assert_eq!(vault.total().unwrap(), 125);
    vault.close().unwrap();
    assert!(!vault.is_open());
    match vault.total() {
        Err(LogosError::InvalidHandle(_)) => {}
        other => panic!("expected InvalidHandle after close, got {:?}", other),
    }

    // 4. Multi-value tuple & zero-copy &[u8] / &str borrows.
    let (left, rlen) = split_pair("alpha:bravo").unwrap();
    assert_eq!(left, "alpha");
    assert_eq!(rlen, 5);

    let flipped = echo_bytes(&[0x00, 0x0f, 0xf0, 0xff]).unwrap();
    assert_eq!(flipped, vec![0xff, 0xf0, 0x0f, 0x00]);

    // 5. LoGOs closed union -> safe Rust enum.
    match evaluate(true, "tok-rs").unwrap() {
        Decision::Approved(app) => {
            assert_eq!(app.token, "tok-rs");
            assert_eq!(app.digest, [10, 20, 30, 40]);
        }
        other => panic!("expected Approved, got {:?}", other),
    }
    match evaluate(false, "nope").unwrap() {
        Decision::Rejected(rej) => {
            assert_eq!(rej.code, 403);
            assert_eq!(rej.reason, "denied:nope");
        }
        other => panic!("expected Rejected, got {:?}", other),
    }

    // 6. Recursive struct with Option<Box<Node>>, Option<String>, BTreeMap, Vec.
    let leaf = Node {
        label: "leaf".to_owned(),
        score: 1.5,
        tags: BTreeMap::new(),
        items: vec![],
        note: None,
        next: None,
    };
    let mut tags = BTreeMap::new();
    tags.insert("env".to_owned(), 7);
    let root = Node {
        label: "root".to_owned(),
        score: 9.5,
        tags,
        items: vec!["a".to_owned(), "b".to_owned()],
        note: Some("memo".to_owned()),
        next: Some(Box::new(leaf)),
    };
    let (cnt, summary) = summarize_tree(&root).unwrap();
    assert_eq!(cnt, 2);
    assert_eq!(summary, "root(memo)->leaf");

    // 7. Cross-thread CancelToken cancellation.
    let tok = Arc::new(CancelToken::new());
    let tok_bg = Arc::clone(&tok);
    let canceler = thread::spawn(move || {
        thread::sleep(Duration::from_millis(30));
        tok_bg.cancel();
    });
    match wait_for_cancel(&tok) {
        Err(LogosError::Go(msg)) => assert!(msg.contains("canceled"), "msg={}", msg),
        other => panic!("expected Go canceled error, got {:?}", other),
    }
    canceler.join().unwrap();

    // 8. Iterator<Item = Result<T>> + Drop pull streams.
    let squares: Vec<i64> = range_squares(4).unwrap().map(|r| r.unwrap()).collect();
    assert_eq!(squares, vec![1, 4, 9, 16]);

    let st_tok = CancelToken::none();
    let mut seen = Vec::new();
    let mut got_stream_err = false;
    for item in checked_count(&st_tok, 5, 3).unwrap() {
        match item {
            Ok(v) => seen.push(v),
            Err(LogosError::Go(msg)) => {
                assert!(msg.contains("stopped at target"), "msg={}", msg);
                got_stream_err = true;
                break;
            }
            Err(other) => panic!("unexpected stream error: {:?}", other),
        }
    }
    assert!(got_stream_err);
    assert_eq!(seen, vec![10, 20]);
}
`

	for _, mode := range []string{"shared", "static"} {
		t.Run(mode, func(t *testing.T) {
			crateDir := filepath.Join(t.TempDir(), "rust-"+mode)
			runBindSubprocess(t, modDir, logos, "bind", "-target", "rust", "-format", mode, "-o", crateDir, ".")

			testFile := filepath.Join(crateDir, "tests", "integration.rs")
			if err := os.MkdirAll(filepath.Dir(testFile), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(testFile, []byte(rustIntegrationTest), 0o666); err != nil {
				t.Fatal(err)
			}
			out := runBindSubprocess(t, crateDir, cargoBin, "test", "--offline")
			if !strings.Contains(out, "test end_to_end_ffi ... ok") {
				t.Fatalf("unexpected cargo test (%s) output:\n%s", mode, out)
			}
			if mode == "shared" {
				consumerDir := filepath.Join(t.TempDir(), "consumer")
				if err := os.MkdirAll(filepath.Join(consumerDir, "src"), 0o777); err != nil {
					t.Fatal(err)
				}
				manifest := `[package]
name = "consumer"
version = "0.1.0"
edition = "2021"

[dependencies]
logos-vault = { path = ` + strconv.Quote(crateDir) + ` }
`
				if err := os.WriteFile(filepath.Join(consumerDir, "Cargo.toml"), []byte(manifest), 0o666); err != nil {
					t.Fatal(err)
				}
				mainRS := `fn main() {
    println!("{}", logos_vault::fast_mul(6, 7).unwrap());
}
`
				if err := os.WriteFile(filepath.Join(consumerDir, "src", "main.rs"), []byte(mainRS), 0o666); err != nil {
					t.Fatal(err)
				}
				cmd := exec.CommandContext(t.Context(), cargoBin, "run", "--offline", "--quiet")
				cmd.Dir = consumerDir
				loaderVar := "LD_LIBRARY_PATH"
				if runtime.GOOS == "darwin" {
					loaderVar = "DYLD_LIBRARY_PATH"
				}
				cmd.Env = append(os.Environ(), loaderVar+"="+filepath.Join(crateDir, "lib"))
				if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "42" {
					t.Fatalf("downstream shared-library consumer failed: err=%v out=%s", err, out)
				}
			}
		})
	}
}
