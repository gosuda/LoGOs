// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"flag"
	"fmt"
	"io"
	"os"

	"cmd/compile/internal/syntax"
)

var LogosFmtFile string

func init() {
	flag.StringVar(&LogosFmtFile, "logos.fmtfile", "", "logical filename for -logos.mode=fmt stdin input")
}

// RunFmt executes -logos.mode=fmt: it reads either stdin (when no source path
// argument is supplied) or a single source file, formats it as native LoGOs
// source, and writes the formatted bytes to standard output.
func RunFmt() {
	args := flag.Args()
	var (
		name string
		src  []byte
		err  error
	)
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "-"):
		name = LogosFmtFile
		if name == "" {
			name = "<standard input>"
		}
		src, err = io.ReadAll(os.Stdin)
	case len(args) == 1:
		name = args[0]
		src, err = os.ReadFile(name)
	default:
		fmt.Fprintln(os.Stderr, "logos fmt: expected at most one source file")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "logos fmt: %v\n", err)
		os.Exit(2)
	}
	out, err := syntax.FormatLogos(name, src)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(2)
	}
	if _, err := os.Stdout.Write(out); err != nil {
		fmt.Fprintf(os.Stderr, "logos fmt: %v\n", err)
		os.Exit(2)
	}
}
