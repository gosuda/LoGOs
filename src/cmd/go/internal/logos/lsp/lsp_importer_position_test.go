// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestImporterDefinitionAfterDependencyEdit(t *testing.T) {
	const libV1 = "package lib\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n"
	const impSrc = "package zcli\n\nvar Greeting = Hello()\n"
	libV2 := "// edited\n" + libV1

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	libDir := filepath.Join(root, "lib")
	impDir := filepath.Join(root, "zcli")
	libPath := filepath.Join(libDir, "lib.lgo")
	impPath := filepath.Join(impDir, "zcli.lgo")
	for path, src := range map[string]string{libPath: libV1, impPath: impSrc} {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	comp := newFakeCompiler()
	comp.setClosure(impDir, impDir, libDir)
	p := newProxy(io.Discard, Options{Compiler: comp, Stderr: io.Discard})
	p.server = &writer{w: io.Discard}
	ctx := t.Context()

	p.st.setDoc(pathURI(libPath), libPath, 1, newText([]byte(libV1)))
	p.st.setDoc(pathURI(impPath), impPath, 1, newText([]byte(impSrc)))
	p.ensure(ctx)

	helloV1 := span(findPos(t, libV1, "Hello", 0), len("Hello"))
	helloV2 := span(findPos(t, libV2, "Hello", 0), len("Hello"))
	lowV1, _, ok := lowerQuestion([]byte(libV1))
	if !ok {
		t.Fatal("libV1 does not lower")
	}
	helloLowV1 := span(findPos(t, string(lowV1), "Hello", 0), len("Hello"))
	lowV2, _, ok := lowerQuestion([]byte(libV2))
	if !ok {
		t.Fatal("libV2 does not lower")
	}
	helloLowV2 := span(findPos(t, string(lowV2), "Hello", 0), len("Hello"))
	if helloLowV1 == helloLowV2 || helloV1 == helloV2 {
		t.Fatal("the pre-edit and post-edit Hello ranges do not differ, so the test cannot tell a stale mapping from a current one")
	}
	libURI := pathURI(libPath)
	libVirtURI := pathURI(virtualPath(libPath))

	definition := func(low Range) (string, Range) {
		t.Helper()
		tb := p.tables.Load()
		result := tb.toSource().rewrite([]any{map[string]any{
			"uri":   libVirtURI,
			"range": rangeJSON(low),
		}}, tb.bySrc[impPath])
		loc, _ := result.([]any)[0].(map[string]any)
		uri, _ := loc["uri"].(string)
		rngMap, _ := loc["range"].(map[string]any)
		rng, ok := asRange(rngMap)
		if uri == "" || !ok {
			t.Fatalf("definition rewrite = %v, want a location in %s", result, libURI)
		}
		return uri, rng
	}
	wantDefinition := func(low, want Range, what string) {
		t.Helper()
		uri, rng := definition(low)
		if uri != libURI || rng != want {
			t.Errorf("%s: definition = %s %v, want %s %v", what, uri, rng, libURI, want)
		}
	}

	wantDefinition(helloLowV1, helloV1, "prior owner lowering")

	if !p.st.change(libPath, 2, []contentChange{{Text: libV2}}) {
		t.Fatal("the dependency edit was rejected by the store")
	}
	p.ensure(ctx)
	wantDefinition(helloLowV2, helloV2, "after the dependency edit")

	oldLow, err := comp.Lower(ctx, impDir, map[string][]byte{
		libPath: []byte(libV1),
		impPath: []byte(impSrc),
	})
	if err != nil {
		t.Fatal(err)
	}
	impUnit := p.st.unitFor(impPath)
	if impUnit == nil {
		t.Fatal("the importer unit is missing")
	}
	if impUnit.dirty {
		t.Fatal("the importer unit is dirty, so apply would discard the older recording before the publish check")
	}
	if !p.apply(impUnit, compileResult{low: oldLow}, nil) {
		t.Fatal("the older importer recording was refused")
	}
	wantDefinition(helloLowV2, helloV2, "after the older importer recording")
}

func TestImporterDefinitionWhenOwnerFails(t *testing.T) {
	const libV1 = "package lib\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n"
	const impSrc = "package zcli\n\nvar Greeting = Hello()\n"
	libV2 := "// edited\n" + libV1

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	libDir := filepath.Join(root, "lib")
	impDir := filepath.Join(root, "zcli")
	libPath := filepath.Join(libDir, "lib.lgo")
	impPath := filepath.Join(impDir, "zcli.lgo")
	for path, src := range map[string]string{libPath: libV1, impPath: impSrc} {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	comp := newFakeCompiler()
	comp.setClosure(impDir, impDir, libDir)
	comp.setLowerError(libDir, errors.New("lib: its own selected API is incompatible"))
	p := newProxy(io.Discard, Options{Compiler: comp, Stderr: io.Discard})
	p.server = &writer{w: io.Discard}
	ctx := t.Context()

	p.st.setDoc(pathURI(libPath), libPath, 1, newText([]byte(libV1)))
	p.st.setDoc(pathURI(impPath), impPath, 1, newText([]byte(impSrc)))
	p.ensure(ctx)

	helloV1 := span(findPos(t, libV1, "Hello", 0), len("Hello"))
	helloV2 := span(findPos(t, libV2, "Hello", 0), len("Hello"))
	lowV1, _, ok := lowerQuestion([]byte(libV1))
	if !ok {
		t.Fatal("libV1 does not lower")
	}
	helloLowV1 := span(findPos(t, string(lowV1), "Hello", 0), len("Hello"))
	lowV2, _, ok := lowerQuestion([]byte(libV2))
	if !ok {
		t.Fatal("libV2 does not lower")
	}
	helloLowV2 := span(findPos(t, string(lowV2), "Hello", 0), len("Hello"))
	if helloLowV1 == helloLowV2 || helloV1 == helloV2 {
		t.Fatal("the pre-edit and post-edit Hello ranges do not differ, so the test cannot tell a stale mapping from a current one")
	}
	libURI := pathURI(libPath)
	libVirtURI := pathURI(virtualPath(libPath))

	definition := func(low Range) (string, Range) {
		t.Helper()
		tb := p.tables.Load()
		result := tb.toSource().rewrite([]any{map[string]any{
			"uri":   libVirtURI,
			"range": rangeJSON(low),
		}}, tb.bySrc[impPath])
		loc, _ := result.([]any)[0].(map[string]any)
		uri, _ := loc["uri"].(string)
		rngMap, _ := loc["range"].(map[string]any)
		rng, ok := asRange(rngMap)
		if uri == "" || !ok {
			t.Fatalf("definition rewrite = %v, want a location in %s", result, libURI)
		}
		return uri, rng
	}
	wantDefinition := func(low, want Range, what string) {
		t.Helper()
		uri, rng := definition(low)
		if uri != libURI || rng != want {
			t.Errorf("%s: definition = %s %v, want %s %v", what, uri, rng, libURI, want)
		}
	}

	if owner := p.st.unitFor(libPath); owner == nil || !owner.retry {
		t.Fatalf("owner unit after the first lowering = %+v, want retry from its failed standalone lowering", owner)
	}
	wantDefinition(helloLowV1, helloV1, "importer lowering before the edit while the owner fails")

	if !p.st.change(libPath, 2, []contentChange{{Text: libV2}}) {
		t.Fatal("the dependency edit was rejected by the store")
	}
	doc := p.st.docs[libPath]
	if doc == nil {
		t.Fatal("the store has no document for the dependency after the edit")
	}
	if doc.version != 2 || string(doc.text.data) != libV2 {
		t.Fatalf("the store document for the dependency after the edit is version %d with text %q, want version 2 with %q", doc.version, doc.text.data, libV2)
	}
	p.ensure(ctx)

	if owner := p.st.unitFor(libPath); owner == nil || !owner.retry {
		t.Fatalf("owner unit after the edit = %+v, want retry from its failed standalone lowering", owner)
	}
	wantDefinition(helloLowV2, helloV2, "importer lowering after the dependency edit while the owner fails")

	uri, rng := definition(helloLowV2)
	if uri == libURI {
		edited := newText([]byte(libV2))
		start, end := edited.offset(rng.Start), edited.offset(rng.End)
		got := ""
		if 0 <= start && start <= end && end <= len(libV2) {
			got = libV2[start:end]
		}
		if got != "Hello" {
			t.Errorf("text at %v in the edited dependency = %q, want Hello", rng, got)
		}
	}

	lw := p.tables.Load().bySrc[libPath]
	if lw == nil {
		t.Fatal("the store tables have no lowered dependency through the importer after the edit")
	}
	if string(lw.pm.low.data) != string(lowV2) {
		t.Errorf("lowered dependency text through the importer = %q, want %q", lw.pm.low.data, lowV2)
	}
	if !lw.fresh {
		t.Error("the lowered dependency through the importer is stale after the edit")
	}
}

func TestClosedDependencyDefinitionWhenOwnerFails(t *testing.T) {
	const libV1 = "package lib\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n"
	const siblingV1 = "package lib\n\nfunc Sibling() string {\n\treturn \"sibling\"\n}\n"
	const impSrc = "package zcli\n\nvar Greeting = Hello()\n"
	libV2 := "// edited\n" + libV1
	siblingV2 := "// edited sibling\n" + siblingV1

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	libDir := filepath.Join(root, "lib")
	impDir := filepath.Join(root, "zcli")
	libPath := filepath.Join(libDir, "lib.lgo")
	siblingPath := filepath.Join(libDir, "sibling.lgo")
	impPath := filepath.Join(impDir, "zcli.lgo")
	for path, src := range map[string]string{libPath: libV1, siblingPath: siblingV1, impPath: impSrc} {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	comp := newFakeCompiler()
	comp.setClosure(impDir, impDir, libDir)
	comp.setLowerError(libDir, errors.New("lib: its own selected API is incompatible"))
	p := newProxy(io.Discard, Options{Compiler: comp, Stderr: io.Discard})
	p.server = &writer{w: io.Discard}
	ctx := t.Context()

	p.st.setDoc(pathURI(siblingPath), siblingPath, 1, newText([]byte(siblingV1)))
	p.st.setDoc(pathURI(impPath), impPath, 1, newText([]byte(impSrc)))
	p.ensure(ctx)

	helloV1 := span(findPos(t, libV1, "Hello", 0), len("Hello"))
	helloV2 := span(findPos(t, libV2, "Hello", 0), len("Hello"))
	lowV1, _, ok := lowerQuestion([]byte(libV1))
	if !ok {
		t.Fatal("libV1 does not lower")
	}
	helloLowV1 := span(findPos(t, string(lowV1), "Hello", 0), len("Hello"))
	lowV2, _, ok := lowerQuestion([]byte(libV2))
	if !ok {
		t.Fatal("libV2 does not lower")
	}
	helloLowV2 := span(findPos(t, string(lowV2), "Hello", 0), len("Hello"))
	if helloLowV1 == helloLowV2 || helloV1 == helloV2 {
		t.Fatal("the pre-edit and post-edit Hello ranges do not differ, so the test cannot tell a stale mapping from a current one")
	}
	libURI := pathURI(libPath)
	libVirtURI := pathURI(virtualPath(libPath))

	definition := func(low Range) (string, Range) {
		t.Helper()
		tb := p.tables.Load()
		result := tb.toSource().rewrite([]any{map[string]any{
			"uri":   libVirtURI,
			"range": rangeJSON(low),
		}}, tb.bySrc[impPath])
		loc, _ := result.([]any)[0].(map[string]any)
		uri, _ := loc["uri"].(string)
		rngMap, _ := loc["range"].(map[string]any)
		rng, ok := asRange(rngMap)
		if uri == "" || !ok {
			t.Fatalf("definition rewrite = %v, want a location in %s", result, libURI)
		}
		return uri, rng
	}
	wantDefinition := func(low, want Range, what string) {
		t.Helper()
		uri, rng := definition(low)
		if uri != libURI || rng != want {
			t.Errorf("%s: definition = %s %v, want %s %v", what, uri, rng, libURI, want)
		}
	}

	owner := p.st.unitFor(siblingPath)
	if owner == nil || !owner.retry {
		t.Fatalf("owner unit after the first lowering = %+v, want retry from its failed standalone lowering", owner)
	}
	wantDefinition(helloLowV1, helloV1, "closed dependency through the importer while the owner fails")

	comp.setLowerError(libDir, nil)
	p.ensure(ctx)
	wantDefinition(helloLowV1, helloV1, "closed dependency after the owner lowering succeeds")

	comp.setLowerError(libDir, errors.New("lib: its own selected API is incompatible"))
	if err := os.WriteFile(libPath, []byte(libV2), 0o666); err != nil {
		t.Fatal(err)
	}
	if !p.st.change(siblingPath, 2, []contentChange{{Text: siblingV2}}) {
		t.Fatal("the sibling edit was rejected by the store")
	}
	p.ensure(ctx)

	owner = p.st.unitFor(siblingPath)
	if owner == nil || !owner.retry {
		t.Fatalf("owner unit after the sibling edit = %+v, want retry from its failed standalone lowering", owner)
	}
	wantDefinition(helloLowV2, helloV2, "closed dependency after the sibling edit while the owner fails")

	lw := p.tables.Load().bySrc[libPath]
	if lw == nil {
		t.Fatal("the store tables have no lowered closed dependency through the importer after the sibling edit")
	}
	if string(lw.pm.low.data) != string(lowV2) {
		t.Errorf("lowered closed dependency text through the importer = %q, want %q", lw.pm.low.data, lowV2)
	}
	if !lw.fresh {
		t.Error("the lowered closed dependency through the importer is stale after the sibling edit")
	}

	p.st.mu.Lock()
	p.mu.Lock()
	p.staleFromLocked(owner, libPath)
	p.mu.Unlock()
	p.st.mu.Unlock()
	p.mu.Lock()
	if f, ok := p.files[libPath]; !ok || !f.fresh {
		t.Errorf("closed dependency file after staleFromLocked(owner, libPath) = %+v (present=%v), want a fresh entry", f, ok)
	}
	p.mu.Unlock()
}
