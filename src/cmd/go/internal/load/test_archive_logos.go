// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"bytes"
	"errors"
	"go/build"
	"runtime"
	"slices"
	"sync"
	"weak"
)

// TestArchive records the discovery inputs shared by the two variants of a test.
type TestArchive struct {
	Source                    *Package
	TestImports, XTestImports []string
	main                      []byte
	cover                     *TestCover
	importTest                bool
}

var testArchives sync.Map

func (t *testFuncs) registerTestArchive(ptest, pxtest *Package, testImports, xtestImports []string, main []byte) {
	if ptest == t.Package && pxtest == nil {
		return
	}
	archive := &TestArchive{
		Source:       t.Package,
		TestImports:  testImports,
		XTestImports: xtestImports,
		main:         main,
		cover:        t.Cover,
		importTest:   t.ImportTest,
	}
	if ptest != t.Package {
		archive.registerBuildOwner(ptest.Internal.Build)
	}
	if pxtest != nil {
		archive.registerBuildOwner(pxtest.Internal.Build)
	}
}

func (a *TestArchive) registerBuildOwner(b *build.Package) {
	key := weak.Make(b)
	testArchives.Store(key, a)
	runtime.AddCleanup(b, func(key weak.Pointer[build.Package]) {
		testArchives.Delete(key)
	}, key)
}

func (p *Package) TestArchive() *TestArchive {
	v, _ := testArchives.Load(weak.Make(p.Internal.Build))
	runtime.KeepAlive(p)
	a, _ := v.(*TestArchive)
	return a
}

func (a *TestArchive) CheckDiscovery(fresh *build.Package) error {
	if !slices.Equal(a.Source.TestGoFiles, fresh.TestGoFiles) ||
		!slices.Equal(a.Source.XTestGoFiles, fresh.XTestGoFiles) {
		return errors.New("test source files changed")
	}
	t, err := loadTestFuncs(a.Source)
	if err != nil {
		return err
	}
	t.Cover = a.cover
	t.ImportTest = a.importTest
	t.ImportXtest = len(fresh.XTestGoFiles) != 0
	main, err := formatTestmain(t)
	if err != nil {
		return err
	}
	if !bytes.Equal(main, a.main) {
		return errors.New("test discovery changed")
	}
	return nil
}
