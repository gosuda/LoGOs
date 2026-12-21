// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package noder

import (
	"bytes"
	"cmd/compile/internal/base"
	"cmd/compile/internal/types2"
	"cmd/internal/obj"
	"internal/testenv"
	"os"
	"testing"
)

func TestOptionExportWithoutRuntime(t *testing.T) {
	if os.Getenv("GO_TEST_OPTION_EXPORT") == "1" {
		base.Ctxt = new(obj.Link)
		logosWriterNormalizeType(&types2.Option{Elem: types2.Typ[types2.Int]}, &logosExportState{})
		return
	}
	ptr := types2.NewPointer(types2.Typ[types2.Int])
	if got := logosWriterNormalizeType(&types2.Option{Elem: ptr}, &logosExportState{}); got != ptr {
		t.Fatalf("bare option exported as %v, want %v", got, ptr)
	}
	cmd := testenv.Command(t, os.Args[0], "-test.run=^TestOptionExportWithoutRuntime$")
	cmd.Env = append(os.Environ(), "GO_TEST_OPTION_EXPORT=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("as logos/rt.Option[int]")) {
		t.Fatalf("missing runtime: want option export error, got %v\n%s", err, out)
	}
}
