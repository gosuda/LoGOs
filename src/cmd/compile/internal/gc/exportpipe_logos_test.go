// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && gc

package gc_test

import (
	"bytes"
	"context"
	"errors"
	"go/build"
	"internal/testenv"
	"internal/txtar"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestExportPipe(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	t.Run("no-reader", func(t *testing.T) {
		ctx, cmd := exportPipeProducer(t)
		out, err := cmd.CombinedOutput()
		if context.Cause(ctx) != nil || err == nil || !bytes.Contains(out, []byte("can't signal export pipe ready")) {
			t.Fatalf("missing reader: %v (context: %v)\n%s", err, context.Cause(ctx), out)
		}
		requireAbsent(t, "p.a")
		requireAbsent(t, "p.o")
	})
	t.Run("preserve-linkobj", func(t *testing.T) {
		sentinel := []byte("preexisting linkobj sentinel\n")
		ctx, cmd := exportPipeProducer(t)
		if err := os.WriteFile("p.o", sentinel, 0600); err != nil {
			t.Fatal(err)
		}
		out, err := cmd.CombinedOutput()
		if context.Cause(ctx) != nil || err == nil || !bytes.Contains(out, []byte("can't signal export pipe ready")) {
			t.Fatalf("early signal failure must preserve preexisting p.o: %v (context: %v)\n%s", err, context.Cause(ctx), out)
		}
		requireAbsent(t, "p.a")
		got, err := os.ReadFile("p.o")
		if err != nil {
			t.Fatalf("preexisting p.o removed or unreadable: %v", err)
		}
		if !bytes.Equal(got, sentinel) {
			t.Fatalf("preexisting p.o changed: got %q, want %q", got, sentinel)
		}
	})
	t.Run("success", func(t *testing.T) {
		ctx, cmd, log := importWhileBackendBlocked(t)
		drainSSA(ctx, t)
		if err := cmd.Wait(); err != nil {
			t.Fatalf("producer: %v\n%s", err, log)
		}
		requireSerialFile(t, "p.a")
		requireSerialFile(t, "p.o")
	})
	t.Run("object-error", func(t *testing.T) {
		ctx, cmd, log := importWhileBackendBlocked(t)
		if err := os.Mkdir("p.o", 0700); err != nil {
			t.Fatal(err)
		}
		drainSSA(ctx, t)
		err := cmd.Wait()
		if context.Cause(ctx) != nil || err == nil || !bytes.Contains(log.Bytes(), []byte("can't create p.o")) {
			t.Fatalf("object failure: %v (context: %v)\n%s", err, context.Cause(ctx), log)
		}
		requireAbsent(t, "p.a")
	})
}

func importWhileBackendBlocked(t *testing.T) (context.Context, *exec.Cmd, *bytes.Buffer) {
	t.Helper()
	ctx, cmd := exportPipeProducer(t)
	if err := os.Mkdir("serial", 0700); err != nil {
		t.Fatal(err)
	}
	// Serial reference in the same symbol-index mode, without -exportpipe.
	serial := exportCompiler(ctx, t, "-p", "p", "-o", "serial/p.a", "-linkobj", "serial/p.o", "-earlysymidx", "p.go")
	if out, err := serial.CombinedOutput(); err != nil {
		t.Fatalf("serial producer: %v\n%s", err, out)
	}
	want := compileImporter(ctx, t, "serial")
	log := startWithSSAGate(ctx, t, cmd)
	requireSerialFile(t, "p.a")
	if got := compileImporter(ctx, t, "."); !bytes.Equal(got, want) {
		t.Fatalf("importer diagnostics differ: early:\n%s\nserial:\n%s", got, want)
	}
	requireSerialFile(t, "main.a")
	requireAbsent(t, "p.o")
	return ctx, cmd, log
}

func exportPipeProducer(t *testing.T) (context.Context, *exec.Cmd) {
	t.Helper()
	src, err := txtar.ParseFile("../../testdata/script/exportpipe_symidx.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, f := range src.Files {
		if f.Name != "p.go" && f.Name != "main.go" {
			continue
		}
		if err := os.WriteFile(f.Name, f.Data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Mkfifo("ready", 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeoutCause(t.Context(), 20*time.Second, errors.New("compiler export handoff timed out"))
	t.Cleanup(cancel)
	return ctx, exportCompiler(ctx, t, "-p", "p", "-o", "p.a", "-linkobj", "p.o", "-exportpipe", "ready", "p.go")
}

func exportCompiler(ctx context.Context, t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	cmd := testenv.CommandContext(t, ctx, filepath.Join(build.ToolDir, "compile"), args...)
	testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, "GOSSAFUNC=", "GOSSADIR=")
	cmd.Cancel = func() error { return cmd.Process.Kill() }
	return cmd
}

func compileImporter(ctx context.Context, t *testing.T, path string) []byte {
	t.Helper()
	cmd := exportCompiler(ctx, t, "-p", "main", "-m", "-I", path, "-o", path+"/main.a", "main.go")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("import from %s: %v\n%s", path, err, out)
	}
	return out
}

func requireSerialFile(t *testing.T, name string) {
	t.Helper()
	want, err := os.ReadFile("serial/" + name)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from serial build (early %d bytes, serial %d)", name, len(got), len(want))
	}
}

func requireAbsent(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no %s, stat: %v", name, err)
	}
}

func startWithSSAGate(ctx context.Context, t *testing.T, cmd *exec.Cmd) *bytes.Buffer {
	t.Helper()
	if err := unix.Mkfifo("ssa.html", 0600); err != nil {
		t.Fatal(err)
	}
	r, hold := exportPipeReader(ctx, t, "ready")
	cmd.Env = append(cmd.Env, "GOSSAFUNC=Probe")
	log := new(bytes.Buffer)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
			t.Log(log.String())
		}
	})
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil || b[0] != '\n' {
		t.Fatalf("readiness byte: %q, %v", b, err)
	}
	hold.Close()
	if n, err := r.Read(b[:]); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF after readiness, got %d bytes, %v", n, err)
	}
	return log
}

func drainSSA(ctx context.Context, t *testing.T) {
	t.Helper()
	ssa, hold := exportPipeReader(ctx, t, "ssa.html")
	var b [1]byte
	if _, err := io.ReadFull(ssa, b[:]); err != nil {
		t.Fatalf("no SSA output: %v", err)
	}
	hold.Close()
	if _, err := io.Copy(io.Discard, ssa); err != nil {
		t.Fatal(err)
	}
}

func exportPipeReader(ctx context.Context, t *testing.T, path string) (r, hold *os.File) {
	t.Helper()
	bootstrap, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer bootstrap.Close()
	hold, err = os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hold.Close() })
	r, err = os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	context.AfterFunc(ctx, func() { hold.Close() })
	return r, hold
}
