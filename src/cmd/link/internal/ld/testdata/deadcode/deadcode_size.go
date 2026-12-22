// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	_ "embed"
	"fmt"
	"os"
	"reflect"
)

var (
	//go:embed Alpha.bin
	AlphaPayload string
	//go:embed Beta.bin
	BetaPayload string
	//go:embed Gamma.bin
	GammaPayload string
	//go:embed hidden.bin
	hiddenPayload string
)

type Target struct{}

//go:noinline
func (Target) Alpha() string { return AlphaPayload }

//go:noinline
func (Target) Beta() string { return BetaPayload }

//go:noinline
func (Target) Gamma() string { return GammaPayload }

//go:noinline
func (Target) hidden() string { return hiddenPayload }

func main() {
	v := lookup(reflect.ValueOf(Target{}), os.Args[1])
	if _, err := os.Stdout.WriteString(v.Call(nil)[0].String()); err != nil {
		fmt.Fprintln(os.Stderr, "write reflected payload:", err)
		os.Exit(1)
	}
}
