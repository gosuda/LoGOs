// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var coverOverlayFile = flag.String("overlay", "", "overlay file, as in go build -overlay, for reading source in coverage reports")

var (
	coverOverlayOnce sync.Once
	coverOverlay     map[string]string
	coverOverlayErr  error
)

func loadCoverOverlay() (map[string]string, error) {
	coverOverlayOnce.Do(func() {
		file := *coverOverlayFile
		if file == "" {
			return
		}
		data, err := os.ReadFile(file)
		if err != nil {
			coverOverlayErr = fmt.Errorf("reading overlay: %v", err)
			return
		}
		var oj struct {
			Replace map[string]string
		}
		if err := json.Unmarshal(data, &oj); err != nil {
			coverOverlayErr = fmt.Errorf("parsing overlay JSON: %v", err)
			return
		}
		coverOverlay = make(map[string]string, len(oj.Replace)*2)
		for from, to := range oj.Replace {
			if to == "" {
				continue
			}
			actual := coverAbs(to)
			coverOverlay[coverAbs(from)] = actual
			coverOverlay[filepath.Clean(from)] = actual
		}
	})
	return coverOverlay, coverOverlayErr
}

func coverAbs(name string) string {
	dir, err := os.Getwd()
	if err != nil {
		return filepath.Clean(name)
	}
	return coverAbsIn(dir, name)
}

func coverAbsIn(dir, name string) string {
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	if vol := filepath.VolumeName(dir); vol != "" && (name[0] == '\\' || name[0] == '/') {
		return filepath.Join(vol, name)
	}
	return filepath.Join(dir, name)
}

func overlayActual(name string) (string, error) {
	overlay, err := loadCoverOverlay()
	if err != nil {
		return name, err
	}
	if overlay == nil {
		return name, nil
	}
	if actual, ok := overlay[name]; ok {
		return actual, nil
	}
	if actual, ok := overlay[filepath.Clean(name)]; ok {
		return actual, nil
	}
	if actual, ok := overlay[coverAbs(name)]; ok {
		return actual, nil
	}
	return name, nil
}

func overlayListArgs() []string {
	if *coverOverlayFile == "" {
		return nil
	}
	return []string{"-overlay=" + *coverOverlayFile}
}
