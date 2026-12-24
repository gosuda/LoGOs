// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package eject

import (
	"context"
	"errors"
	"internal/testenv"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/modinfo"
	"cmd/internal/logosowned"
)

func TestEjectWritableEmptyDestAndOwnedHelperFaults(t *testing.T) {
	const (
		envMode = "LOGOS_TEST_EJECT_WRITABLE_DEST_MODE"
		envMod  = "LOGOS_TEST_EJECT_WRITABLE_DEST_MOD"
		envOut  = "LOGOS_TEST_EJECT_WRITABLE_DEST_OUT"
	)
	if mode := os.Getenv(envMode); mode != "" {
		modDir := os.Getenv(envMod)
		outDir := os.Getenv(envOut)
		switch mode {
		case "owned-fault-second":
			wrote := 0
			writeOwnedHelperFile = func(name string, data []byte, perm fs.FileMode) error {
				wrote++
				if wrote == 1 {
					return os.WriteFile(name, data, perm)
				}
				return errors.New("injected owned-helper write fault after first helper")
			}
		case "publish-fault-second":
			moved := 0
			publishInTargetRename = func(oldpath, newpath string) error {
				moved++
				if moved == 1 {
					return os.Rename(oldpath, newpath)
				}
				return errors.New("injected in-target publish rename fault")
			}
		case "race-populate-in-target":
			wrote := 0
			writeOwnedHelperFile = func(name string, data []byte, perm fs.FileMode) error {
				wrote++
				if wrote == 1 {
					if err := os.WriteFile(filepath.Join(outDir, "keep.txt"), []byte("concurrent writer\n"), 0644); err != nil {
						return err
					}
				}
				return os.WriteFile(name, data, perm)
			}
		case "succeed":
		default:
			t.Fatalf("unknown child mode %q", mode)
		}

		requestedOut := outDir
		originalOut := checkEjectOut(outDir)
		phys, err := physicalPath(outDir)
		if err != nil {
			t.Fatal(err)
		}
		checkEjectOut(phys)
		staging := mkdirEjectStaging(phys, originalOut)
		defer watchEjectPrivate(phys, filepath.Dir(staging))()

		mod := &modinfo.ModulePublic{Path: "example.com/ejectfaults", Main: true, Dir: modDir}
		owner1 := &load.Package{
			PackagePublic: load.PackagePublic{
				ImportPath: "example.com/ejectfaults/owner1",
				Name:       "owner1",
				Dir:        filepath.Join(modDir, "owner1"),
				GoFiles:    []string{"o1.go"},
				Module:     mod,
			},
		}
		owner2 := &load.Package{
			PackagePublic: load.PackagePublic{
				ImportPath: "example.com/ejectfaults/owner2",
				Name:       "owner2",
				Dir:        filepath.Join(modDir, "owner2"),
				GoFiles:    []string{"o2.go"},
				Module:     mod,
			},
		}
		plan := ownedTestPlan(modDir, owner1, owner2)
		plan.originalOut = originalOut
		plan.requestedOut = requestedOut

		req1 := ownedTestRequest(
			t,
			owner1.ImportPath,
			owner1.Name,
			"package owner1\n\nfunc Make() int { return int(hidden1(20)) }\n",
			[]logosowned.Declaration{{Owner: owner1.ImportPath, File: "o1.go"}},
		)
		req2 := ownedTestRequest(
			t,
			owner2.ImportPath,
			owner2.Name,
			"package owner2\n\nfunc Make() int { return int(hidden2(22)) }\n",
			[]logosowned.Declaration{{Owner: owner2.ImportPath, File: "o2.go"}},
		)
		writeOwnedSidecar(t, staging, owner1.ImportPath, req1)
		writeOwnedSidecar(t, staging, owner2.ImportPath, req2)

		writeEjectedTree(context.Background(), plan, staging, phys)
		return
	}

	testenv.MustHaveGoBuild(t)

	modDir := t.TempDir()
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(modDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("go.mod", "module example.com/ejectfaults\n\ngo 1.27\n")
	writeFile("asset.txt", "kept asset\n")
	writeFile("owner1/o1.go", "package owner1\n\ntype hidden1 int\n")
	writeFile("owner2/o2.go", "package owner2\n\ntype hidden2 int\n")
	writeFile("main.go", `package main

import (
	"fmt"

	"example.com/ejectfaults/owner1"
	"example.com/ejectfaults/owner2"
)

func main() {
	fmt.Println(owner1.Make() + owner2.Make())
}
`)

	goroot := cfg.GOROOT
	if goroot == "" {
		goroot = testenv.GOROOT(t)
	}
	goBin := filepath.Join(goroot, "bin", "go"+cfg.ToolExeSuffix())

	runChild := func(t *testing.T, mode, outDir string) (string, error) {
		t.Helper()
		cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^TestEjectWritableEmptyDestAndOwnedHelperFaults$")
		cmd.Dir = modDir
		cmd.Env = append(
			cmd.Environ(),
			"GOROOT="+goroot,
			"GOPROXY=off",
			"GOTOOLCHAIN=local",
			envMode+"="+mode,
			envMod+"="+modDir,
			envOut+"="+outDir,
		)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	assertNoStagingLeftovers := func(t *testing.T, dir string) {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", dir, err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".logoseject") {
				t.Fatalf("leftover staging entry %q in %s", e.Name(), dir)
			}
		}
	}

	assertEmptySameDir := func(t *testing.T, dir string, orig os.FileInfo) {
		t.Helper()
		st, err := os.Lstat(dir)
		if err != nil {
			t.Fatalf("Lstat(%s): %v", dir, err)
		}
		if !os.SameFile(st, orig) {
			t.Fatalf("destination %s inode changed after rollback", dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", dir, err)
		}
		if len(entries) != 0 {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Fatalf("destination %s not empty after rollback: %v", dir, names)
		}
	}

	verifyEjectedTreeBuilds := func(t *testing.T, outDir string) {
		t.Helper()
		assertNoStagingLeftovers(t, outDir)
		for _, pat := range []string{
			filepath.Join(outDir, "owner1", "logos_owned_*.go"),
			filepath.Join(outDir, "owner2", "logos_owned_*.go"),
		} {
			matches, err := filepath.Glob(pat)
			if err != nil || len(matches) != 1 {
				t.Fatalf("Glob(%s) = %v, %v; want 1 owned helper", pat, matches, err)
			}
		}
		cmd := testenv.Command(t, goBin, "run", ".")
		cmd.Dir = outDir
		cmd.Env = append(cmd.Environ(), "GOROOT="+goroot, "GOPROXY=off", "GOTOOLCHAIN=local", "GOWORK=off")
		got, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(got)) != "42" {
			t.Fatalf("go run ejected tree = %q, %v; want 42", got, err)
		}
	}

	t.Run("AbsentDestinationMidAssemblyOwnedFaultAndRetry", func(t *testing.T) {
		parent := t.TempDir()
		outDir := filepath.Join(parent, "absent-out")

		output, err := runChild(t, "owned-fault-second", outDir)
		if err == nil || !strings.Contains(output, "injected owned-helper write fault after first helper") {
			t.Fatalf("expected injected owned-helper fault, got err=%v\n%s", err, output)
		}
		if strings.Contains(output, ".logoseject") {
			t.Fatalf("diagnostic leaked private staging path:\n%s", output)
		}
		if _, statErr := os.Lstat(outDir); !errors.Is(statErr, fs.ErrNotExist) {
			t.Fatalf("absent destination %s created on mid-assembly failure: err=%v", outDir, statErr)
		}
		assertNoStagingLeftovers(t, parent)

		if retryOut, retryErr := runChild(t, "succeed", outDir); retryErr != nil {
			t.Fatalf("immediate retry into absent destination failed: %v\n%s", retryErr, retryOut)
		}
		assertNoStagingLeftovers(t, parent)
		verifyEjectedTreeBuilds(t, outDir)
	})

	t.Run("WritableParentEmptyDestinationMidAssemblyOwnedFaultAndRetry", func(t *testing.T) {
		parent := t.TempDir()
		outDir := filepath.Join(parent, "existing-empty")
		if err := os.Mkdir(outDir, 0755); err != nil {
			t.Fatal(err)
		}
		orig, err := os.Lstat(outDir)
		if err != nil {
			t.Fatal(err)
		}

		output, err := runChild(t, "owned-fault-second", outDir)
		if err == nil || !strings.Contains(output, "injected owned-helper write fault after first helper") {
			t.Fatalf("expected injected owned-helper fault, got err=%v\n%s", err, output)
		}
		assertEmptySameDir(t, outDir, orig)
		assertNoStagingLeftovers(t, parent)

		if retryOut, retryErr := runChild(t, "succeed", outDir); retryErr != nil {
			t.Fatalf("immediate retry into empty destination failed: %v\n%s", retryErr, retryOut)
		}
		assertNoStagingLeftovers(t, parent)
		verifyEjectedTreeBuilds(t, outDir)
	})

	t.Run("UnwritableParentWritableEmptyDestination", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX 0555 directory write permission semantics do not apply on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root bypasses 0555 directory permissions")
		}

		parent := filepath.Join(t.TempDir(), "ro-parent")
		if err := os.Mkdir(parent, 0755); err != nil {
			t.Fatal(err)
		}
		outDir := filepath.Join(parent, "writable-out")
		if err := os.Mkdir(outDir, 0755); err != nil {
			t.Fatal(err)
		}
		orig, err := os.Lstat(outDir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(parent, 0555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(parent, 0755)
		})

		// Absent destination under an unwritable parent must still be refused.
		absentUnderRO := filepath.Join(parent, "absent")
		if output, absentErr := runChild(t, "succeed", absentUnderRO); absentErr == nil {
			t.Fatalf("absent destination under unwritable parent unexpectedly succeeded:\n%s", output)
		}

		// Mid-assembly owned-helper failure must leave the existing writable destination empty.
		output, err := runChild(t, "owned-fault-second", outDir)
		if err == nil || !strings.Contains(output, "injected owned-helper write fault after first helper") {
			t.Fatalf("expected injected owned-helper fault, got err=%v\n%s", err, output)
		}
		if strings.Contains(output, ".logoseject") {
			t.Fatalf("diagnostic leaked private staging path:\n%s", output)
		}
		assertEmptySameDir(t, outDir, orig)

		// Mid-publish rename failure must roll back already-moved entries and remove staging.
		pubOut, pubErr := runChild(t, "publish-fault-second", outDir)
		if pubErr == nil || !strings.Contains(pubOut, "injected in-target publish rename fault") {
			t.Fatalf("expected injected mid-publish fault, got err=%v\n%s", pubErr, pubOut)
		}
		assertEmptySameDir(t, outDir, orig)

		// Concurrent external write inside outDir must refuse publication without clobbering the file.
		raceOut, raceErr := runChild(t, "race-populate-in-target", outDir)
		if raceErr == nil || !strings.Contains(raceOut, "directory is not empty") {
			t.Fatalf("expected non-empty destination refusal, got err=%v\n%s", raceErr, raceOut)
		}
		assertNoStagingLeftovers(t, outDir)
		keepPath := filepath.Join(outDir, "keep.txt")
		gotKeep, readErr := os.ReadFile(keepPath)
		if readErr != nil || string(gotKeep) != "concurrent writer\n" {
			t.Fatalf("concurrent file altered: %q, %v", gotKeep, readErr)
		}
		if err := os.Remove(keepPath); err != nil {
			t.Fatal(err)
		}
		assertEmptySameDir(t, outDir, orig)

		// Immediate retry into the same writable empty destination under the 0555 parent must succeed.
		if retryOut, retryErr := runChild(t, "succeed", outDir); retryErr != nil {
			t.Fatalf("retry into writable empty destination under 0555 parent failed: %v\n%s", retryErr, retryOut)
		}
		stAfter, err := os.Lstat(outDir)
		if err != nil || !os.SameFile(stAfter, orig) {
			t.Fatalf("in-target publication replaced destination inode: err=%v", err)
		}
		verifyEjectedTreeBuilds(t, outDir)

		// Also build a fresh cmd/logos binary and verify real .lgo + inactive platform variants under a 0555 parent.
		freshLogos := filepath.Join(t.TempDir(), "logos"+cfg.ToolExeSuffix())
		buildCmd := testenv.Command(t, goBin, "build", "-o", freshLogos, "cmd/go")
		buildCmd.Dir = filepath.Join(goroot, "src")
		buildCmd.Env = append(buildCmd.Environ(), "GOROOT="+goroot, "GOTOOLCHAIN=local")
		if bOut, bErr := buildCmd.CombinedOutput(); bErr != nil {
			t.Fatalf("build fresh logos driver failed: %v\n%s", bErr, bOut)
		}

		variantMod := t.TempDir()
		writeVar := func(rel, content string) {
			full := filepath.Join(variantMod, filepath.FromSlash(rel))
			if mkErr := os.MkdirAll(filepath.Dir(full), 0755); mkErr != nil {
				t.Fatal(mkErr)
			}
			if wrErr := os.WriteFile(full, []byte(content), 0644); wrErr != nil {
				t.Fatal(wrErr)
			}
		}
		writeVar("go.mod", "module example.com/ejectvariantro\n\ngo 1.27\n")
		writeVar("owner/o_linux.lgo", "package owner\n\ntype hidden int\n\nconst func Make() hidden { return 21 }\n")
		writeVar("owner/o_windows.lgo", "package owner\n\ntype hidden int\n\nconst func Make() hidden { return 42 }\n")
		writeVar("win/w_windows.lgo", "package win\n\nimport \"example.com/ejectvariantro/owner\"\n\nconst v = owner.Make()\n\nfunc V() int { return int(v) }\n")
		writeVar("main.lgo", "package main\n\nimport (\n\t\"fmt\"\n\t\"example.com/ejectvariantro/owner\"\n)\n\nconst v = owner.Make()\n\nfunc main() { fmt.Println(int(v) * 2) }\n")

		roParent2 := filepath.Join(t.TempDir(), "ro-variant-parent")
		if mkErr := os.Mkdir(roParent2, 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
		roOut2 := filepath.Join(roParent2, "out")
		if mkErr := os.Mkdir(roOut2, 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
		if chErr := os.Chmod(roParent2, 0555); chErr != nil {
			t.Fatal(chErr)
		}
		t.Cleanup(func() {
			_ = os.Chmod(roParent2, 0755)
		})

		cmd := testenv.Command(t, freshLogos, "eject", "-o", roOut2)
		cmd.Dir = variantMod
		cmd.Env = append(cmd.Environ(), "GOROOT="+goroot, "GOPROXY=off", "GOTOOLCHAIN=local", "GOCACHE="+filepath.Join(t.TempDir(), "vcache"))
		if vOut, vErr := cmd.CombinedOutput(); vErr != nil {
			t.Fatalf("logos eject with inactive variants under 0555 parent failed: %v\n%s", vErr, vOut)
		}
		assertNoStagingLeftovers(t, roOut2)
		if _, stErr := os.Stat(filepath.Join(roOut2, "win", "w_windows.go")); stErr != nil {
			t.Fatalf("missing inactive windows variant output: %v", stErr)
		}
	})
}
