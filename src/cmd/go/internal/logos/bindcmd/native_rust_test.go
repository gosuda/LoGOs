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
		})
	}
}
