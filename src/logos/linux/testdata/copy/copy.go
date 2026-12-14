// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

// Package copies holds the FD copy forms that go vet must report, each on a
// line marked want, and the forms of the package API that it must not.
package copies

import "logos/linux"

func assignment() bool {
	var a linux.FD
	b := a // want
	return b.Valid()
}

func parameter(fd linux.FD) {} // want

func named() (fd linux.FD) {
	return fd // want
}

func rangeValue(fds []linux.FD) {
	for _, fd := range fds { // want
		linux.Close(&fd)
	}
}

func calls() (linux.FD, error) {
	fd, err := linux.Own(0)
	if err != nil {
		return linux.FD{}, err
	}
	return linux.Move(&fd), nil
}
