// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHoverAllLogosSiteKinds(t *testing.T) {
	src := `package p

type Box struct {
	A int
	B string
}

type Node struct {
	Val int
}

func closeFn() error { return nil }
func cleanFn()       {}
func applyInt(v int, f func(int) int) int { return f(v) }

func demo(opt *Node?, base Box, tag int) (int, error) {
	errdefer cleanFn()
	scope defer cleanFn()
	defer closeFn()?
	n := opt?.Val ?? 7
	stepped := applyInt(n, x => x + 1)
	copyBox := Box{..base, A: stepped}
	res := switch tag {
	case 1 => copyBox.A
	default => 0
	}
	return res, nil
}
`
	path := filepath.Join(t.TempDir(), "all_sites.lgo")
	if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	f := fixture{path: path, src: []byte(src)}
	r, _ := compileHints(t, f)

	cases := []struct {
		name   string
		kind   string
		needle string
		title  string
	}{
		{"errdefer", SiteErrdefer, "errdefer cleanFn", "`errdefer`"},
		{"scope defer", SiteScopeDefer, "scope defer cleanFn", "`scope defer`"},
		{"checked defer", SiteCheckedDefer, "defer closeFn()?", "`defer ...?`"},
		{"opt select", SiteOptSelect, "?.Val", "`?.`"},
		{"coalesce", SiteCoalesce, "?? 7", "`??`"},
		{"lambda", SiteLambda, "=> x + 1", "`=>`"},
		{"spread", SiteSpread, "..base", "`..`"},
		{"switch expr", SiteSwitchExpr, "switch tag", "`switch`"},
	}
	for _, c := range cases {
		pos := startOf(t, f.src, c.needle)
		h := HoverAt(r, f.path, pos)
		if h == nil {
			t.Errorf("%s: no hover at %q (%+v); sites=%+v", c.name, c.needle, pos, r.file(f.path).Sites)
			continue
		}
		if !strings.Contains(h.Contents.Value, c.title) {
			t.Errorf("%s: hover %q lacks title %s", c.name, h.Contents.Value, c.title)
		}
		if !strings.Contains(h.Contents.Value, "```go\n") {
			t.Errorf("%s: hover %q lacks lowered Go block", c.name, h.Contents.Value)
		}
	}
}
