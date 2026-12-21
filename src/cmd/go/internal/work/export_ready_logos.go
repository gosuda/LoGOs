// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && !cmd_go_bootstrap

package work

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func init() {
	openExportPipe = newExportPipe
}

func newExportPipe(path string) (r, w *os.File, err error) {
	if err := unix.Mkfifo(path, 0600); err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			os.Remove(path)
		}
	}()
	bootstrap, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer bootstrap.Close()
	w, err = os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	r, err = os.Open(path)
	if err != nil {
		w.Close()
		return nil, nil, err
	}
	return r, w, nil
}
