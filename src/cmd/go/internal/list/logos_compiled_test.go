// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !js && !wasip1

package list

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cmd/go/internal/cfg"
)

const (
	loweredPublicationGuardHelperEnv = "LOGOS_TEST_LOWERED_PUBLICATION_GUARD_HELPER"
	loweredPublicationGuardPkg       = "example.com/loweredpublicationguard"
	loweredPublicationGuardName      = "example.go"
	loweredPublicationGuardDir       = "/example/loweredpublicationguard"
	loweredPublicationGuardText      = "package loweredpublicationguard\n\nconst Answer = 42\n"
)

func TestLoweredPublicationGuard(t *testing.T) {
	if os.Getenv(loweredPublicationGuardHelperEnv) == "1" {
		out, err := logosPersistLowered(loweredPublicationGuardPkg, loweredPublicationGuardName, loweredPublicationGuardDir, []byte(loweredPublicationGuardText))
		if err != nil {
			fmt.Fprintf(os.Stderr, "logosPersistLowered: %v\n", err)
			os.Exit(3)
		}
		fmt.Fprintln(os.Stdout, out)
		os.Exit(0)
	}

	testenv.MustHaveExec(t)
	exe := testenv.Executable(t)

	cacheDir := t.TempDir()
	guardPath := filepath.Join(cacheDir, "logos-lowered", ".lock")
	if err := os.MkdirAll(guardPath, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(guardPath, "occupant"), []byte("guard\n"), 0o666); err != nil {
		t.Fatal(err)
	}

	h := sha256.New()
	fmt.Fprintf(h, "%s/%s\x00%s\x00%s\x00", cfg.Goos, cfg.Goarch, loweredPublicationGuardPkg, loweredPublicationGuardDir)
	h.Write([]byte(loweredPublicationGuardText))
	wantOut := filepath.Join(cacheDir, "logos-lowered", fmt.Sprintf("%x", h.Sum(nil)), loweredPublicationGuardName)

	runPublish := func() (string, string, error) {
		cmd := testenv.Command(t, exe, "-test.run=^TestLoweredPublicationGuard$")
		env := make([]string, 0, len(os.Environ())+2)
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "GOCACHE=") || strings.HasPrefix(kv, loweredPublicationGuardHelperEnv+"=") {
				continue
			}
			env = append(env, kv)
		}
		cmd.Env = append(env, "GOCACHE="+cacheDir, loweredPublicationGuardHelperEnv+"=1")
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return strings.TrimSpace(stdout.String()), stderr.String(), err
	}

	wantContents := func(path string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, []byte(loweredPublicationGuardText)) {
			t.Fatalf("%s = %q, want %q", path, data, loweredPublicationGuardText)
		}
	}

	out, stderr, err := runPublish()
	if err == nil {
		t.Fatalf("publication with directory guard %s succeeded: out=%q, want error and no final output at %s", guardPath, out, wantOut)
	}
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != 3 {
		t.Fatalf("publication with directory guard %s: helper err=%v, stderr=%q, want exit status 3 from logosPersistLowered error", guardPath, err, stderr)
	}
	if out != "" {
		t.Fatalf("publication with directory guard %s: out=%q, want empty on error, stderr=%q", guardPath, out, stderr)
	}
	if _, statErr := os.Stat(wantOut); !os.IsNotExist(statErr) {
		t.Fatalf("final output %s after guarded failure: stat err=%v, want not-exist", wantOut, statErr)
	}

	if err := os.RemoveAll(guardPath); err != nil {
		t.Fatal(err)
	}

	out, stderr, err = runPublish()
	if err != nil {
		t.Fatalf("retry after removing directory guard %s: %v, stderr=%q, want success", guardPath, err, stderr)
	}
	if out != wantOut {
		t.Fatalf("retry out = %q, want %q", out, wantOut)
	}
	wantContents(wantOut)

	if err := os.WriteFile(wantOut, bytes.Repeat([]byte("X"), len(loweredPublicationGuardText)), 0o666); err != nil {
		t.Fatal(err)
	}

	out, stderr, err = runPublish()
	if err != nil {
		t.Fatalf("reuse publication: %v, stderr=%q, want success replacing %s", err, stderr, wantOut)
	}
	if out != wantOut {
		t.Fatalf("reuse out = %q, want %q", out, wantOut)
	}
	wantContents(wantOut)
}
