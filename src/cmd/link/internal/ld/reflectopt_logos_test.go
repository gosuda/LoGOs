// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import "testing"

func TestLogosReflectOptActivationAndClassifiers(t *testing.T) {
	origOpt := *flagLogosReflectOpt
	origCap := *flagLogosCap
	defer func() {
		*flagLogosReflectOpt = origOpt
		*flagLogosCap = origCap
	}()

	ctxt := &Link{BuildMode: BuildModeExe}
	*flagLogosReflectOpt = 0
	*flagLogosCap = ""
	if logosReflectOptEnabled(ctxt) {
		t.Fatal("expected plain go link default to keep logosReflectOpt disabled")
	}

	*flagLogosCap = "/tmp/logos.cap"
	if !logosReflectOptEnabled(ctxt) {
		t.Fatal("expected logos build (-logos.cap set) to auto-enable logosReflectOpt")
	}

	*flagLogosReflectOpt = -1
	if logosReflectOptEnabled(ctxt) {
		t.Fatal("expected -logos.reflectopt=-1 to disable optimization")
	}

	*flagLogosCap = ""
	*flagLogosReflectOpt = 1
	if !logosReflectOptEnabled(ctxt) {
		t.Fatal("expected -logos.reflectopt=1 to enable optimization")
	}

	pluginCtxt := &Link{BuildMode: BuildModePlugin}
	if logosReflectOptEnabled(pluginCtxt) {
		t.Fatal("expected BuildModePlugin to disable optimization")
	}

	if !logosIsAnyReflectSym("reflect.ValueOf") || !logosIsAnyReflectSym("internal/reflectlite.TypeOf") {
		t.Fatal("expected reflect and reflectlite symbols to be recognized")
	}
	if logosIsAnyReflectSym("runtime.convT") {
		t.Fatal("did not expect runtime.convT to count as reflect package symbol")
	}
	if !logosIsMethodSigInspectorSym("reflect.(*rtype).Method") || !logosIsMethodSigInspectorSym("reflect.StructOf") {
		t.Fatal("expected method signature inspector symbols to be recognized")
	}
	if logosIsMethodSigInspectorSym("reflect.TypeOf") {
		t.Fatal("did not expect reflect.TypeOf to trigger full method signature retention")
	}
}
