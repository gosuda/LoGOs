// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSavedCloseHandsDependencyMappingToImporter(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	libDir := filepath.Join(root, "lib")
	keepDir := filepath.Join(root, "mcli")
	failDir := filepath.Join(root, "zcli")
	libPath := filepath.Join(libDir, "lib.lgo")
	keepPath := filepath.Join(keepDir, "mcli.lgo")
	failPath := filepath.Join(failDir, "zcli.lgo")
	sources := map[string]string{
		libPath:  "package lib\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n",
		keepPath: "package mcli\n\nvar Greeting = Hello()\n",
		failPath: "package zcli\n\nvar Greeting = Hello()\n",
	}
	for path, src := range sources {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	comp := newFakeCompiler()
	comp.setClosure(keepDir, keepDir, libDir)
	comp.setClosure(failDir, failDir, libDir)
	p := newProxy(io.Discard, Options{Compiler: comp, Stderr: io.Discard})
	p.server = &writer{w: io.Discard}

	ctx := t.Context()
	for path, src := range sources {
		p.st.setDoc(pathURI(path), path, 1, newText([]byte(src)))
	}
	p.ensure(ctx)
	if lw := p.tables.Load().bySrc[libPath]; lw == nil || !lw.fresh || lw.publisher != libDir {
		t.Fatalf("dependency mapping before the close = %+v, want a fresh one from its owner", lw)
	}

	params, err := json.Marshal(docParams{TextDocument: docIdentifier{URI: pathURI(libPath)}})
	if err != nil {
		t.Fatal(err)
	}
	p.didClose(ctx, &message{Method: "textDocument/didClose", Params: params})
	if u := p.st.unitFor(libPath); u != nil {
		t.Fatalf("closed package unit = %+v, want it retired", u)
	}

	comp.setLowerError(failDir, errors.New("zcli: broken"))
	if !p.st.change(failPath, 2, []contentChange{{Text: sources[failPath] + "\n"}}) {
		t.Fatal("the importer edit was rejected by the store")
	}
	p.ensure(ctx)

	lw := p.tables.Load().bySrc[libPath]
	if lw == nil || !lw.fresh || lw.publisher != keepDir {
		t.Fatalf("dependency mapping after another importer failed = %+v, want a fresh one held by %s", lw, keepDir)
	}
}
