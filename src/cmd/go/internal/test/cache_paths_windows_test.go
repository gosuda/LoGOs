// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import "testing"

func TestTestInputPathWindowsBypass(t *testing.T) {
	root := `C:\module`
	absolute := `C:\module\missing\deep/../file`
	path, resolved, ok := testInputPath(root, absolute, root)
	if !ok || path != absolute || resolved != absolute {
		t.Fatalf("testInputPath absolute = (%q, %q, %v), want unchanged input", path, resolved, ok)
	}

	relative := `missing\deep/../file`
	joined := testInputJoin(root, relative)
	path, resolved, ok = testInputPath(root, relative, root)
	if !ok || path != joined || resolved != joined {
		t.Fatalf("testInputPath relative = (%q, %q, %v), want joined input %q", path, resolved, ok, joined)
	}
}
