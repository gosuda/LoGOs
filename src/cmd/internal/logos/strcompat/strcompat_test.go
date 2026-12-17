// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package strcompat

import "testing"

func TestCutLast(t *testing.T) {
	tests := []struct {
		s, sep        string
		before, after string
		found         bool
	}{
		{"a/b/c", "/", "a/b", "c", true},
		{"a.b.c", ".", "a.b", "c", true},
		{"abc", "/", "abc", "", false},
		{"abc", "", "abc", "", true},
		{"", "", "", "", true},
		{"//", "/", "/", "", true},
	}
	for _, test := range tests {
		before, after, found := CutLast(test.s, test.sep)
		if before != test.before || after != test.after || found != test.found {
			t.Errorf("CutLast(%q, %q) = %q, %q, %v; want %q, %q, %v", test.s, test.sep, before, after, found, test.before, test.after, test.found)
		}
	}
}
