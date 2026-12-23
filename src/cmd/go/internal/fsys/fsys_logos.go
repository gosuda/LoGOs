// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package fsys

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ResetOverlay drops a previously loaded -overlay map, restoring the
// pre-initialization behavior in which the file system is the disk.
// The early go-as-logos decision loads the overlay to read markers through
// it and calls ResetOverlay before returning without relaunching, so
// toolchain selection and everything after it observe the disk exactly as
// a plain go invocation would. A relaunch replaces or exits the process,
// so the reset never runs on that path.
func ResetOverlay() {
	overlay = nil
}

func foldVolume(path string) string {
	vol := filepath.VolumeName(path)
	return strings.ToUpper(vol) + path[len(vol):]
}

func coalesceVolumeAliases(list []replace) ([]replace, error) {
	seen := make(map[string]int, len(list))
	out := make([]replace, 0, len(list))
	for i, r := range list {
		key := foldVolume(r.from)
		if j, ok := seen[key]; ok {
			if foldVolume(list[j].to) == foldVolume(r.to) {
				continue
			}
			return nil, fmt.Errorf("duplicate paths %s and %s in overlay map", list[j].from, r.from)
		}
		seen[key] = i
		out = append(out, r)
	}
	return out, nil
}
