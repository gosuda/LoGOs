// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !unix

package cache

import "io/fs"

func fileStatMeta(info fs.FileInfo) (fileIdentity, int64, bool) {
	return fileIdentity{}, info.Size(), false
}
