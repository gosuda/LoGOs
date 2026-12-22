// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"strings"

	"internal/logosfile"
)

func coverSourceName(name string) string {
	if stem, _, ok := logosfile.Split(name); ok {
		return stem + ".cover" + logosfile.Canonical
	}
	return strings.TrimSuffix(name, ".go") + ".cover.go"
}
