// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestForceHostKeepsResolvedLogosGOPATH(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "LoGOs")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("GOPATH", "")
	t.Setenv("GOENV", "off")
	savedRoot, savedDirect, savedCtx, savedChanged := GOROOT, DirectLogos, BuildContext, GOPATHChanged
	t.Cleanup(func() {
		DirectLogos, BuildContext, GOPATHChanged = savedDirect, savedCtx, savedChanged
		SetGOROOT(savedRoot, false)
	})
	DirectLogos = true
	t.Setenv("GOROOT", root)
	SetGOROOT(root, false)
	BuildContext = defaultContext()
	fi, err := os.Stat(GOROOT)
	if err != nil {
		t.Fatal(err)
	}
	SetLogosGOPATH(fi)
	if BuildContext.GOPATH != "" {
		t.Fatalf("before ForceHost GOPATH = %q, want none: the toolchain root is the default", BuildContext.GOPATH)
	}
	ForceHost()
	if BuildContext.GOPATH != "" {
		t.Errorf("after ForceHost GOPATH = %q, want none: the rebuilt context restored the cleared default", BuildContext.GOPATH)
	}
}
