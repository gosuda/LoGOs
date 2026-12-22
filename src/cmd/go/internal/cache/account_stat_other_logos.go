// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !unix && !windows && !js && !wasip1

package cache

import (
	"io/fs"
	"os"
)

func measureFile(_ *os.Root, info fs.FileInfo) (fileID, fileMeasurement, error) {
	return fileID{}, fileMeasurement{
		logical:   info.Size(),
		allocated: info.Size(),
		estimated: true,
	}, nil
}
