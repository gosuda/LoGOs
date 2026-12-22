// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"cmd/go/internal/cfg"
	"internal/testenv"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInstallOwnership(t *testing.T) {
	buildN := cfg.BuildN
	cfg.BuildN = false
	defer func() { cfg.BuildN = buildN }()

	write := func(t *testing.T, path string, data []byte, mode fs.FileMode) fs.FileMode {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, data, 0666); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatalf("chmod %s: %v", path, err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm() != mode.Perm() {
			t.Fatalf("%s mode = %v, want %v", path, fi.Mode().Perm(), mode.Perm())
		}
		return fi.Mode().Perm()
	}

	assertFile := func(t *testing.T, path string, want []byte, wantPerm fs.FileMode) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s content = %q, want %q", path, got, want)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if fi.Mode().Perm() != wantPerm {
			t.Fatalf("%s mode = %v, want %v", path, fi.Mode().Perm(), wantPerm)
		}
	}

	assertMissing := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat %s: err = %v, want not-exist", path, err)
		}
	}

	umaskMode := func(t *testing.T, dst string, perm fs.FileMode) fs.FileMode {
		t.Helper()
		probe := dst + "-mode-probe"
		f, err := os.OpenFile(probe, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err != nil {
			t.Fatalf("probe %s: %v", probe, err)
		}
		fi, err := f.Stat()
		name := f.Name()
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			t.Fatalf("probe %s: %v", probe, err)
		}
		if err := os.Remove(name); err != nil {
			t.Fatalf("remove probe %s: %v", name, err)
		}
		return fi.Mode().Perm()
	}

	t.Run("inside_work_moves", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("move expectation is linux-specific")
		}
		root := t.TempDir()
		workDir := filepath.Join(root, "work")
		installDir := filepath.Join(root, "install")
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		payload := []byte("inside-work payload\n")
		src := filepath.Join(workDir, "tmpfile")
		write(t, src, payload, 0600)
		dst := filepath.Join(installDir, "installed")
		wantPerm := umaskMode(t, dst, 0755)
		sh := NewShell(workDir, nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		assertMissing(t, src)
		assertFile(t, dst, payload, wantPerm)
	})

	t.Run("outside_prefix_sibling_copied", func(t *testing.T) {
		root := t.TempDir()
		workDir := filepath.Join(root, "work")
		providerDir := filepath.Join(root, "work-provider")
		installDir := filepath.Join(root, "install")
		if err := os.MkdirAll(workDir, 0755); err != nil {
			t.Fatalf("mkdir work: %v", err)
		}
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		payload := []byte("provider payload\n")
		src := filepath.Join(providerDir, "provider-file")
		srcPerm := write(t, src, payload, 0640)
		dst := filepath.Join(installDir, "installed")
		wantPerm := umaskMode(t, dst, 0755)
		sh := NewShell(workDir, nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		assertFile(t, src, payload, srcPerm)
		assertFile(t, dst, payload, wantPerm)
	})

	t.Run("symlinked_outside_copied", func(t *testing.T) {
		testenv.MustHaveSymlink(t)
		root := t.TempDir()
		workDir := filepath.Join(root, "work")
		externalDir := filepath.Join(root, "external")
		installDir := filepath.Join(root, "install")
		if err := os.MkdirAll(workDir, 0755); err != nil {
			t.Fatalf("mkdir work: %v", err)
		}
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		payload := []byte("symlinked provider payload\n")
		real := filepath.Join(externalDir, "provider-file")
		srcPerm := write(t, real, payload, 0640)
		link := filepath.Join(workDir, "link")
		if err := os.Symlink(externalDir, link); err != nil {
			t.Fatalf("symlink %s -> %s: %v", link, externalDir, err)
		}
		src := filepath.Join(link, "provider-file")
		dst := filepath.Join(installDir, "installed")
		wantPerm := umaskMode(t, dst, 0755)
		sh := NewShell(workDir, nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		fi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat %s: %v", link, err)
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			t.Fatalf("%s mode = %v, want symlink", link, fi.Mode())
		}
		assertFile(t, real, payload, srcPerm)
		assertFile(t, src, payload, srcPerm)
		assertFile(t, dst, payload, wantPerm)
	})

	t.Run("empty_workdir_copied", func(t *testing.T) {
		root := t.TempDir()
		providerDir := filepath.Join(root, "provider")
		installDir := filepath.Join(root, "install")
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		payload := []byte("empty workdir payload\n")
		src := filepath.Join(providerDir, "provider-file")
		srcPerm := write(t, src, payload, 0640)
		dst := filepath.Join(installDir, "installed")
		wantPerm := umaskMode(t, dst, 0755)
		sh := NewShell("", nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		assertFile(t, src, payload, srcPerm)
		assertFile(t, dst, payload, wantPerm)
	})

	t.Run("outside_existing_permitted_target_copied", func(t *testing.T) {
		root := t.TempDir()
		workDir := filepath.Join(root, "work")
		providerDir := filepath.Join(root, "provider")
		installDir := filepath.Join(root, "install")
		if err := os.MkdirAll(workDir, 0755); err != nil {
			t.Fatalf("mkdir work: %v", err)
		}
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		payload := []byte("existing target payload\n")
		src := filepath.Join(providerDir, "provider-file")
		srcPerm := write(t, src, payload, 0640)
		dst := filepath.Join(installDir, "installed")
		write(t, dst, nil, 0600)
		wantPerm := umaskMode(t, dst, 0755)
		sh := NewShell(workDir, nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		assertFile(t, src, payload, srcPerm)
		assertFile(t, dst, payload, wantPerm)
	})

	t.Run("setgid_destination_copied", func(t *testing.T) {
		root := t.TempDir()
		workDir := filepath.Join(root, "work")
		installDir := filepath.Join(root, "install-setgid")
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		if err := os.Chmod(installDir, 0755|fs.ModeSetgid); err != nil {
			t.Skipf("chmod setgid %s: %v", installDir, err)
		}
		fi, err := os.Stat(installDir)
		if err != nil {
			t.Fatalf("stat %s: %v", installDir, err)
		}
		if fi.Mode()&fs.ModeSetgid == 0 {
			t.Skipf("setgid mode not honored on %s: mode %v", installDir, fi.Mode())
		}
		payload := []byte("setgid destination payload\n")
		src := filepath.Join(workDir, "tmpfile")
		srcPerm := write(t, src, payload, 0600)
		dst := filepath.Join(installDir, "installed")
		wantPerm := umaskMode(t, dst, 0755)
		sh := NewShell(workDir, nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		assertFile(t, src, payload, srcPerm)
		assertFile(t, dst, payload, wantPerm)
	})

	t.Run("dry_run_noop", func(t *testing.T) {
		root := t.TempDir()
		workDir := filepath.Join(root, "work")
		installDir := filepath.Join(root, "install")
		if err := os.MkdirAll(installDir, 0755); err != nil {
			t.Fatalf("mkdir install: %v", err)
		}
		payload := []byte("dry run payload\n")
		src := filepath.Join(workDir, "tmpfile")
		srcPerm := write(t, src, payload, 0600)
		dst := filepath.Join(installDir, "installed")
		cfg.BuildN = true
		defer func() { cfg.BuildN = false }()
		sh := NewShell(workDir, nil)
		if err := sh.moveOrCopyFile(dst, src, 0755, false); err != nil {
			t.Fatalf("moveOrCopyFile: %v", err)
		}
		assertFile(t, src, payload, srcPerm)
		assertMissing(t, dst)
	})
}
