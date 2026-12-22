// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package eject

import (
	"bytes"
	"context"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEjectWriteRechecksDestination(t *testing.T) {
	const (
		childMain         = "LOGOS_TEST_EJECT_WRITE_RECHECKS_DESTINATION_MAIN"
		childOut          = "LOGOS_TEST_EJECT_WRITE_RECHECKS_DESTINATION_OUT"
		childVariantState = "LOGOS_TEST_EJECT_WRITE_RECHECKS_DESTINATION_VARIANT_STATE"
	)
	if outDir := os.Getenv(childVariantState); outDir != "" {
		checkEjectOut(outDir)
		if err := os.WriteFile(filepath.Join(outDir, "sentinel.txt"), []byte("sentinel\n"), 0666); err != nil {
			t.Fatal(err)
		}
		prepareVariantStateDir(outDir)
		return
	}
	if outDir := os.Getenv(childOut); outDir != "" {
		plan := &ejectPlan{main: &ejectModule{dir: os.Getenv(childMain)}}
		writeEjectedTree(context.Background(), plan, t.TempDir(), outDir)
		return
	}

	mainDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(mainDir, "go.mod"), []byte("module example.com/ejectrecheck\n\ngo 1.27\n"), 0666); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LOGOSEJECT_IN_VARIANT", "")
	t.Setenv("LOGOSEJECT_STATE", "")
	sentinel := []byte("sentinel\n")
	refuse := func(t *testing.T, outDir, sentinelPath, want string, extraEnv ...string) {
		t.Helper()
		cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^TestEjectWriteRechecksDestination$")
		cmd.Env = append(cmd.Environ(), childMain+"="+mainDir, childOut+"="+outDir)
		cmd.Env = append(cmd.Env, extraEnv...)
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "logos eject: "+outDir+": "+want) {
			t.Errorf("eject = %v, want refusal %q\n%s", err, want, output)
		}
		got, err := os.ReadFile(sentinelPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, sentinel) {
			t.Errorf("sentinel = %q, want %q", got, sentinel)
		}
	}

	t.Run("ReplacedByFile", func(t *testing.T) {
		outDir := t.TempDir()
		checkEjectOut(outDir)
		if err := os.Remove(outDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(outDir, sentinel, 0666); err != nil {
			t.Fatal(err)
		}
		refuse(t, outDir, outDir, "not a directory")
	})

	t.Run("PopulatedDirectory", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		if err := os.Mkdir(outDir, 0700); err != nil {
			t.Fatal(err)
		}
		checkEjectOut(outDir)
		if err := os.WriteFile(filepath.Join(outDir, "sentinel.txt"), sentinel, 0666); err != nil {
			t.Fatal(err)
		}
		refuse(t, outDir, filepath.Join(outDir, "sentinel.txt"), "directory is not empty")
		entries, err := os.ReadDir(outDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "sentinel.txt" {
			t.Errorf("destination listing changed: %v", entries)
		}
	})
	t.Run("BeforeVariantState", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		if err := os.Mkdir(outDir, 0700); err != nil {
			t.Fatal(err)
		}
		checkEjectOut(outDir)
		refuse(t, outDir, filepath.Join(outDir, "sentinel.txt"), "directory is not empty", childVariantState+"="+outDir)
		entries, err := os.ReadDir(outDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "sentinel.txt" {
			t.Errorf("destination listing changed: %v", entries)
		}
		if _, err := os.Lstat(variantStatePath(outDir)); !os.IsNotExist(err) {
			t.Errorf("variant state should not exist after refusal: Lstat error = %v", err)
		}
	})
}
