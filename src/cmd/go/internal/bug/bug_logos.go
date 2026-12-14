// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bug

import (
	"fmt"
	"io"
	"runtime"

	"cmd/go/internal/cfg"
)

func bugTracker() (url, display string) {
	if cfg.Logos {
		const logosTracker = "https://github.com/gosuda/LoGOs/issues/new"
		return logosTracker, logosTracker
	}
	return "https://github.com/golang/go/issues/new", "golang.org/issue/new"
}

func printVersion(w io.Writer) {
	if !cfg.Logos {
		printGoVersion(w)
		return
	}
	fmt.Fprintf(w, "### What version of LoGOs are you using (`logos version`)?\n\n<pre>\n$ logos version\nlogos version %s %s/%s\n</pre>\n\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
}
