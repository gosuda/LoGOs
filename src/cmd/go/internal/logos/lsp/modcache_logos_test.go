// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"internal/testenv"

	"cmd/go/internal/cfg"
)

func loweredFileFor(t *testing.T, low *Lowering, path string) LoweredFile {
	t.Helper()
	for _, f := range low.Files {
		if filepath.Clean(f.Path) == filepath.Clean(path) {
			return f
		}
	}
	t.Fatalf("lowering has files %v, want one for %s", low.Files, path)
	return LoweredFile{}
}

func TestToolchainPlainReplaceTargetBufferStillLowers(t *testing.T) {
	root, tc := realWorkspace(t)
	aPath := filepath.Join(root, "lmod", "a", "a.lgo")
	edited := "// replace-edit\n" + workspaceA
	low, err := tc.Lower(t.Context(), filepath.Join(root, "gomod", "b"), map[string][]byte{aPath: []byte(edited)})
	if err != nil {
		t.Fatalf("lowering an importer with an edited replace-target buffer: %v", err)
	}
	file := loweredFileFor(t, low, aPath)
	if string(file.Src) != edited {
		t.Errorf("compiler read %q for the replace-target file, want the edited buffer %q", file.Src, edited)
	}
	if out := string(file.Out); !strings.Contains(out, "// replace-edit") || strings.Contains(out, "ReadFile(path)?") {
		t.Errorf("lowered replace-target text = %q, want the edited, lowered text", out)
	}
	onDisk, err := os.ReadFile(aPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != workspaceA {
		t.Errorf("the replace-target file on disk changed to %q", onDisk)
	}
}

func TestProxyCachedDependencyLeavesWorkspaceUsable(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	modcache := filepath.Join(base, "modcache")
	old := cfg.GOMODCACHE
	cfg.GOMODCACHE = modcache
	t.Cleanup(func() { cfg.GOMODCACHE = old })
	t.Setenv("GOMODCACHE", modcache)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")

	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	cachedPath := filepath.Join(modcache, "example.com", "dep@v1.0.0", "a", "a.lgo")
	write(cachedPath, aLgo)
	write(filepath.Join(base, "modcache-outside", "go.mod"), "module example.com/outside\n\ngo 1.27\n")
	outsidePath := filepath.Join(base, "modcache-outside", "a.lgo")
	write(outsidePath, aLgo)

	tc := newToolchain(testenv.GoToolPath(t))
	f := newFixture(t, map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.27\n",
		"a/a.lgo": workspaceA,
	}, fixtureOptions{
		Script: func(root string) fakeScript { return fakeScript{Echo: true} },
		Tune: func(f *fixture, o *Options) {
			o.Compiler = tc
		},
	})

	open := func(path, text string) {
		f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
			URI: pathURI(path), LanguageID: "logos", Version: 1, Text: text,
		}})
	}
	loweredFor := func(virtURI string) string {
		var lowered string
		for _, m := range f.receivedMethod("textDocument/didOpen") {
			doc, _ := m["textDocument"].(map[string]any)
			if doc["uri"] == virtURI {
				lowered, _ = doc["text"].(string)
			}
		}
		return lowered
	}
	hover := func(path, text, virtURI string, nth int) {
		t.Helper()
		operand := shift(findPos(t, text, "ReadFile(path)?", 0), len("ReadFile("))
		res := f.client.callMessage("textDocument/hover", positionParams(pathURI(path), operand))
		if len(res.Error) > 0 {
			t.Fatalf("hover in %s = error %s, want a lowered hover", path, res.Error)
		}
		if !strings.Contains(string(res.Result), "stock hover") {
			t.Fatalf("hover in %s = %s, want the forwarded hover", path, res.Result)
		}
		uri, pos := forwardedPosition(t, f, "textDocument/hover", nth)
		if uri != virtURI {
			t.Errorf("forwarded hover = %s, want %s", uri, virtURI)
		}
		lowered := loweredFor(virtURI)
		lines := strings.Split(lowered, "\n")
		if pos.Line < 0 || pos.Line >= len(lines) || pos.Character < 0 || pos.Character > len(lines[pos.Line]) {
			t.Fatalf("hover forwarded at %v, outside the lowered text %q", pos, lowered)
		}
		if got := lines[pos.Line][pos.Character:]; !strings.HasPrefix(got, "path)") {
			t.Errorf("forwarded hover at %v reaches %q, want the path operand", pos, got)
		}
	}

	open(cachedPath, aLgo)
	f.open("a/a.lgo", 1)
	hover(f.path("a/a.lgo"), workspaceA, f.virtURI("a/a.lgo"), 0)
	if lowered := loweredFor(f.virtURI("a/a.lgo")); !strings.Contains(lowered, "os.ReadFile(path)") {
		t.Fatalf("gopls got workspace text %q after opening the cached file, want it lowered", lowered)
	}

	editedOutside := "// outside-edit\n" + aLgo
	open(outsidePath, editedOutside)
	hover(outsidePath, editedOutside, pathURI(virtualPath(outsidePath)), 1)
	if lowered := loweredFor(pathURI(virtualPath(outsidePath))); !strings.Contains(lowered, "// outside-edit") {
		t.Fatalf("gopls got %q for the outside-cache file, want its edited buffer lowered", lowered)
	}
}
