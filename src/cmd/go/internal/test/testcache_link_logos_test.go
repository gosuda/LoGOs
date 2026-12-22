// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/work"
)

func TestCacheLinkResult(t *testing.T) {
	store, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	oldArgs := pkgArgs
	t.Cleanup(func() { pkgArgs = oldArgs })
	pkgArgs = []string{"example.org/p"}
	a := &work.Action{Package: new(load.Package)}
	a.Package.Root = t.TempDir()
	a.Package.Dir = a.Package.Root
	a.Package.ImportPath = pkgArgs[0]
	// hashGetenv/test binary env derive from cfg.OrigEnv snapshot, so
	// t.Setenv on the live process env alone does not change the test input hash.
	oldOrigEnv := cfg.OrigEnv
	t.Cleanup(func() { cfg.OrigEnv = oldOrigEnv })
	setLinkInput := func(value string) {
		env := make([]string, 0, len(cfg.OrigEnv)+1)
		for _, e := range cfg.OrigEnv {
			if !strings.HasPrefix(e, "TEST_LINK_INPUT=") {
				env = append(env, e)
			}
		}
		cfg.OrigEnv = append(env, "TEST_LINK_INPUT="+value)
	}
	setLinkInput("initial")
	log := []byte("# test log\ngetenv TEST_LINK_INPUT\n")
	inputs, err := computeTestInputsID(t.Context(), a, log)
	if err != nil {
		t.Fatal(err)
	}
	put := func(t *testing.T, id cache.ActionID, value []byte) {
		t.Helper()
		if err := cache.PutBytes(store, id, value); err != nil {
			t.Fatal(err)
		}
	}
	var initial runCache
	initial.tryContentResult(t.Context(), store, a, "binary")
	content := initial.id2
	put(t, content, log)
	result := testAndInputKey(content, inputs)
	const raw = "message\nok  \texample.org/p\t0.123s\tcoverage: 100.0% of statements\n"
	const rendered = "message\nok  \texample.org/p\t(cached)\tcoverage: 100.0% of statements\n"
	put(t, result, []byte(raw))
	original, err := store.Get(result)
	if err != nil {
		t.Fatal(err)
	}
	var first runCache
	if first.tryLinkResult(t.Context(), store, a, "link") {
		t.Fatal("unpublished link hit")
	}
	first.tryContentResult(t.Context(), store, a, "binary")
	if first.buf == nil || first.buf.String() != rendered {
		t.Fatalf("content probe returned %q, want %q", first.buf, rendered)
	}
	var repeat runCache
	if !repeat.tryLinkResult(t.Context(), store, a, "link") || repeat.buf.String() != rendered {
		t.Fatalf("link probe returned %q, want %q", repeat.buf, rendered)
	}
	if output, entry, err := cache.GetBytes(store, result); err != nil || entry != original || string(output) != raw {
		t.Fatalf("publication changed original result: %q, %v, %v; want %q, %v", output, entry, err, raw, original)
	}
	if ref, _, err := cache.GetBytes(store, testResultLinkKey(first.id1)); err != nil || !bytes.Equal(ref, content[:]) {
		t.Fatalf("link reference = %x, %v; want %x", ref, err, content)
	}
	t.Run("changed input", func(t *testing.T) {
		setLinkInput("changed")
		defer setLinkInput("initial")
		if new(runCache).tryLinkResult(t.Context(), store, a, "link") {
			t.Fatal("reused result after environment changed")
		}
	})
	t.Run("expired result", func(t *testing.T) {
		old := testCacheExpire
		t.Cleanup(func() { testCacheExpire = old })
		testCacheExpire = original.Time.Add(time.Nanosecond)
		if new(runCache).tryLinkResult(t.Context(), store, a, "link") {
			t.Fatal("link resurrected an expired result")
		}
		var expired runCache
		expired.tryLinkResult(t.Context(), store, a, "expired")
		expired.tryContentResult(t.Context(), store, a, "binary")
		if _, err := store.Get(testResultLinkKey(expired.id1)); err == nil {
			t.Fatal("published an expired result")
		}
	})
	t.Run("missing coverage metadata", func(t *testing.T) {
		probe := runCache{covMeta: cache.ActionID{1}}
		probe.tryLinkResult(t.Context(), store, a, "cover")
		probe.tryContentResult(t.Context(), store, a, "binary")
		if _, err := store.Get(testResultLinkKey(probe.id1)); err == nil || probe.buf != nil {
			t.Fatal("accepted a hit without matching coverage metadata")
		}
	})
	t.Run("incomplete coverage metadata", func(t *testing.T) {
		oldTestCoverPkgs := testCoverPkgs
		t.Cleanup(func() { testCoverPkgs = oldTestCoverPkgs })
		testCoverPkgs = []*load.Package{{}}
		meta := &work.Action{Mode: "write coverage meta-data file", Deps: []*work.Action{{Mode: "compile"}}}
		aCov := &work.Action{Package: a.Package, Deps: []*work.Action{meta}}
		var probe runCache
		probe.tryLinkResult(t.Context(), store, aCov, "link")
		if probe.covMeta == (cache.ActionID{}) {
			t.Fatal("did not compute coverage metadata")
		}
		cache.PutNoVerify(store, coverProfileAndInputKey(content, inputs, probe.covMeta), bytes.NewReader(nil))
		var incomplete runCache
		if incomplete.tryLinkResult(t.Context(), store, aCov, "link") || incomplete.buf != nil {
			t.Fatal("accepted a hit with incomplete coverage metadata")
		}
		aBare := &work.Action{Package: a.Package}
		var bare runCache
		if bare.tryLinkResult(t.Context(), store, aBare, "link") || bare.buf != nil {
			t.Fatal("accepted a hit without a coverage metadata action")
		}
		meta.Deps = nil
		incomplete.tryContentResult(t.Context(), store, aCov, "binary")
		if incomplete.buf == nil || incomplete.buf.String() != rendered {
			t.Fatalf("content probe returned %q, want %q", incomplete.buf, rendered)
		}
	})
	t.Run("broken reference", func(t *testing.T) {
		var probe runCache
		probe.tryLinkResult(t.Context(), store, a, "other")
		key := testResultLinkKey(probe.id1)
		missing := cache.ActionID{7}
		for _, ref := range [][]byte{content[:len(content)-1], missing[:], first.id1[:]} {
			put(t, key, ref)
			if new(runCache).tryLinkResult(t.Context(), store, a, "other") {
				t.Fatalf("accepted truncated, missing, or chained reference %x", ref)
			}
		}
		probe.tryContentResult(t.Context(), store, a, "binary")
		if !new(runCache).tryLinkResult(t.Context(), store, a, "other") {
			t.Fatal("content fallback did not repair the broken reference")
		}
	})
	t.Run("malformed output", func(t *testing.T) {
		put(t, result, []byte(rendered))
		var probe runCache
		probe.tryLinkResult(t.Context(), store, a, "malformed")
		probe.tryContentResult(t.Context(), store, a, "binary")
		if _, err := store.Get(testResultLinkKey(probe.id1)); err == nil || probe.buf != nil {
			t.Fatal("accepted rendered text as an original result")
		}
	})
}
