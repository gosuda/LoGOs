// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package phc_test

import (
	"testing"

	"logos/crypto/phc"
)

func hashesEqual(a, b phc.Hash) bool {
	if a.ID != b.ID || a.Version != b.Version || a.HasVersion != b.HasVersion {
		return false
	}
	if len(a.Params) != len(b.Params) {
		return false
	}
	for i := range a.Params {
		if a.Params[i] != b.Params[i] {
			return false
		}
	}
	if string(a.Salt) != string(b.Salt) || string(a.Hash) != string(b.Hash) {
		return false
	}
	return (a.Salt == nil) == (b.Salt == nil) && (a.Hash == nil) == (b.Hash == nil)
}

func FuzzParseStable(f *testing.F) {
	seeds := append([]string{}, zigVectors...)
	seeds = append(seeds, rejectTable...)
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		h, err := phc.Parse(s)
		if err != nil {
			return
		}
		formatted := h.String()
		if formatted != s {
			t.Fatalf("Parse(%q) succeeded but canonical form %q differs from input: parser accepts a noncanonical spelling and silently normalizes it", s, formatted)
		}
		again, err := phc.Parse(formatted)
		if err != nil {
			t.Fatalf("Parse(String(Parse(%q))) = %v", s, err)
		}
		if !hashesEqual(h, again) {
			t.Fatalf("round trip through %q changed %+v to %+v", formatted, h, again)
		}
		if again.String() != formatted {
			t.Fatalf("format not stable: %q vs %q", formatted, again.String())
		}
	})
}
