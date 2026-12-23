// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"fmt"
	"io"
	"os"

	"cmd/go/internal/cache"
	"cmd/go/internal/fsys"
	"cmd/internal/buildid"
	"internal/lazyregexp"
)

var vetDiagnostics = lazyregexp.New(`^([^\n]+:[0-9]+:[0-9]+: [^\n]+\n)+$`)

func logosVetOverlayFiles(vcfg *vetConfig, goAbs, nonGoAbs []string) {
	for i, logical := range goAbs {
		if vcfg.GoFiles[i] != logical {
			vcfg.overlayFiles = append(vcfg.overlayFiles, vcfg.GoFiles[i])
		}
	}
	for i, logical := range nonGoAbs {
		if vcfg.NonGoFiles[i] != logical {
			vcfg.overlayFiles = append(vcfg.overlayFiles, vcfg.NonGoFiles[i])
		}
	}
}

func logosVetHashOverlay(h io.Writer, overlayFiles []string) {
	for _, path := range overlayFiles {
		fmt.Fprintf(h, "overlay %q\n", path)
	}
}

func logosSnapshotVetIgnored(h io.Writer, a *Action, vcfg *vetConfig) bool {
	if len(vcfg.IgnoredFiles) == 0 {
		return false
	}
	ignoredUnreadable := false
	a.inputSnapshot = &inputSnapshot{files: make([]inputFile, len(vcfg.IgnoredFiles))}
	for i, path := range vcfg.IgnoredFiles {
		actual := fsys.Actual(path)
		vcfg.IgnoredFiles[i] = actual
		sum, err := cache.ReadFileHash(actual)
		if err != nil {
			ignoredUnreadable = true
			a.inputSnapshot.files[i] = inputFile{path: path}
			continue
		}
		a.inputSnapshot.files[i] = inputFile{path: path, hash: buildid.HashToString(sum)}
		fmt.Fprintf(h, "ignored %q %q %x\n", path, actual, sum)
	}
	return ignoredUnreadable
}

func logosVetCachedDiagnostics(c cache.Cache, key cache.ActionID) ([]byte, bool) {
	out, _, err := cache.GetBytes(c, key)
	if err == nil && len(out) != 0 {
		return out, true
	}
	return nil, false
}

func logosVetChangedInput(a *Action) string {
	for _, input := range []*Action{a, a.Deps[0]} {
		if file := changedInput(input); file != "" {
			return file
		}
	}
	return ""
}

func logosVetPutDiagnostics(id cache.ActionID, out []byte, vetxOutput string) {
	if vetDiagnostics.FindSubmatch(out) != nil {
		if _, err := os.Stat(vetxOutput); err == nil {
			cache.Default().Put(cache.Subkey(id, "diagnostics"), bytes.NewReader(out))
		}
	}
}
