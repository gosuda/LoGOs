// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && !cmd_go_bootstrap

package work

import (
	"bytes"
	"context"
	"errors"
	"internal/testenv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"cmd/go/internal/cfg"
)

const overlapSource = "package producer\n//go:noinline\nfunc Probe(x int) int { return x + 42 }\n"

type overlapBuild struct {
	dir, cache, out string
}

func TestCanOverlapCompilesRejectsCacheProg(t *testing.T) {
	t.Setenv("GODEBUG", "goexportoverlap=1")
	oldCmdName, oldToolchain := cfg.CmdName, cfg.BuildToolchainName
	oldMode, oldP := cfg.BuildBuildmode, cfg.BuildP
	oldN, oldCover, oldLinkshared := cfg.BuildN, cfg.BuildCover, cfg.BuildLinkshared
	oldToolexec, oldLogos := cfg.BuildToolexec, cfg.Logos
	oldActiongraph, oldCacheprog := cfg.DebugActiongraph, cfg.GOCACHEPROG
	t.Cleanup(func() {
		cfg.CmdName, cfg.BuildToolchainName = oldCmdName, oldToolchain
		cfg.BuildBuildmode, cfg.BuildP = oldMode, oldP
		cfg.BuildN, cfg.BuildCover, cfg.BuildLinkshared = oldN, oldCover, oldLinkshared
		cfg.BuildToolexec, cfg.Logos = oldToolexec, oldLogos
		cfg.DebugActiongraph, cfg.GOCACHEPROG = oldActiongraph, oldCacheprog
	})
	cfg.CmdName, cfg.BuildToolchainName = "build", "gc"
	cfg.BuildBuildmode, cfg.BuildP = "default", 2
	cfg.BuildN, cfg.BuildCover, cfg.BuildLinkshared = false, false, false
	cfg.BuildToolexec, cfg.Logos = nil, false
	cfg.DebugActiongraph, cfg.GOCACHEPROG = "", ""
	b := new(Builder)
	if !b.canOverlapCompiles() {
		t.Fatal("overlap rejected without GOCACHEPROG")
	}
	cfg.GOCACHEPROG = "cacheprog"
	if b.canOverlapCompiles() {
		t.Fatal("overlap accepted an external cache whose requests cannot use the build cancellation context")
	}
}

func TestExportOverlap(t *testing.T) {
	if runtime.Compiler != "gc" {
		t.Skip("requires the gc SSA backend")
	}
	testenv.MustHaveGoBuild(t)
	for _, mode := range []string{"success", "object-error", "input-restored", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			b := newOverlapBuild(t)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			b.runBlocked(ctx, t, mode)
			b.checkRetry(ctx, t, mode)
		})
	}
}

func newOverlapBuild(t *testing.T) overlapBuild {
	dir := t.TempDir()
	b := overlapBuild{dir, t.TempDir(), filepath.Join(dir, "consumer.a")}
	for _, sub := range []string{"producer", "consumer", "ssa/example.org/overlap"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	b.write(t, "go.mod", "module example.org/overlap\n\ngo 1.27\n")
	b.write(t, "producer/p.go", overlapSource)
	b.write(t, "consumer/c.go", `package consumer
import "example.org/overlap/producer"
func Probe(x int) int { return producer.Probe(x) }
`)
	for _, pkg := range []string{"producer", "consumer"} {
		gate := filepath.Join(dir, "ssa", pkg)
		if err := unix.Mkfifo(gate, 0600); err != nil {
			t.Fatal(err)
		}
		for _, abi := range []string{"0", "1"} {
			name := filepath.Join(dir, "ssa/example.org/overlap/"+pkg+".Probe,"+abi+".html")
			if err := os.Symlink(gate, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	return b
}

func (b overlapBuild) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(b.dir, name), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func (b overlapBuild) command(ctx context.Context, t *testing.T, parallel, out string) *exec.Cmd {
	cache := b.cache
	if parallel == "1" {
		cache = t.TempDir()
	}
	return b.commandWithCache(ctx, t, parallel, cache, out)
}

func (b overlapBuild) commandWithCache(ctx context.Context, t *testing.T, parallel, cache, out string) *exec.Cmd {
	cmd := testenv.CommandContext(t, ctx, testenv.GoToolPath(t), "build", "-x", "-p="+parallel, "-o", out, "./consumer")
	cmd.Dir = b.dir
	testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, "GOROOT="+testenv.GOROOT(t), "GOENV=off", "GOFLAGS=", "GOWORK=off",
		"GOTOOLCHAIN=local", "GOPROXY=off", "CGO_ENABLED=0", "GOCACHEPROG=", "GOCACHE="+cache,
		"GOSSAFUNC=Probe", "GOSSADIR="+filepath.Join(b.dir, "ssa"), "GODEBUG=goexportoverlap=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return cmd
}

func (b overlapBuild) runBlocked(ctx context.Context, t *testing.T, mode string) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	log, err := os.Create(filepath.Join(b.dir, "trace"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd := b.command(ctx, t, "4", b.out)
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		err = cmd.Wait()
		close(done)
	}()
	defer func() {
		cancel(nil)
		<-done
	}()

	b.drainSSA(ctx, t, "consumer")
	b.requireUnpublished(t)
	// The producer compiler is blocked opening its SSA gate, the consumer
	// already ran against the early export, and cancelling must discard
	// the consumer without publishing either package.
	if mode == "cancel" {
		// Interrupt the go command directly so its SIGINT handler
		// closes base.Interrupted, cancels early contexts, and
		// kills the compiler blocked on the producer SSA gate;
		// the process-group SIGKILL Cancel is only a backstop
		// if the build does not exit promptly.
		if err := syscall.Kill(cmd.Process.Pid, syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("cancelled build did not exit promptly within 10s\n%s", b.trace(t))
		}
		b.requireNoLeakedProcess(t, cmd.Process.Pid)
		b.requireWorkDirRemoved(t)
		exitErr, ok := errors.AsType[*exec.ExitError](err)
		if !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("cancelled build exit = %v, want exit status 1 from in-process interrupt handling\n%s", err, b.trace(t))
		}
		if n := strings.Count(b.trace(t), " -p example.org/overlap/producer "); n != 1 {
			t.Fatalf("got %d producer invocations, want one\n%s", n, b.trace(t))
		}
		if n := strings.Count(b.trace(t), " -p example.org/overlap/consumer "); n != 1 {
			t.Fatalf("got %d consumer invocations, want one\n%s", n, b.trace(t))
		}
		b.requireUnpublished(t)
		return
	}
	b.injectFault(t, mode, b.producerObject(t))
	b.drainSSA(ctx, t, "producer")
	<-done
	if n := strings.Count(b.trace(t), " -p example.org/overlap/producer "); n != 1 {
		t.Fatalf("got %d producer invocations, want one\n%s", n, b.trace(t))
	}
	if mode == "success" {
		if err != nil {
			t.Fatalf("parallel build: %v\n%s", err, b.trace(t))
		}
		return
	}
	want := "can't create"
	if mode == "input-restored" {
		want = "input changed during build:"
	}
	if err == nil || !strings.Contains(b.trace(t), want) {
		t.Fatalf("wanted %q, got %v\n%s", want, err, b.trace(t))
	}
	b.requireUnpublished(t)
}

func (b overlapBuild) drainSSA(ctx context.Context, t *testing.T, pkg string) {
	t.Helper()
	path := filepath.Join(b.dir, "ssa", pkg)
	keeper, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer keeper.Close()
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	stop := context.AfterFunc(ctx, func() { keeper.Close() })
	defer stop()
	var header [6]byte
	_, err = io.ReadFull(reader, header[:])
	keeper.Close()
	if err != nil || string(header[:]) != "<html>" {
		t.Fatalf("no %s SSA backend output: %v\n%s", pkg, err, b.trace(t))
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		t.Fatal(err)
	}
}

func (b overlapBuild) trace(t *testing.T) string {
	t.Helper()
	log, err := os.ReadFile(filepath.Join(b.dir, "trace"))
	if err != nil {
		t.Fatal(err)
	}
	return string(log)
}

func (b overlapBuild) workDir(t *testing.T) string {
	t.Helper()
	for line := range strings.Lines(b.trace(t)) {
		if dir, ok := strings.CutPrefix(line, "WORK="); ok {
			return strings.TrimSpace(dir)
		}
	}
	t.Fatalf("no WORK= line in trace:\n%s", b.trace(t))
	return ""
}

func (b overlapBuild) producerObject(t *testing.T) string {
	t.Helper()
	trace := b.trace(t)
	var object string
	for line := range strings.Lines(trace) {
		if !strings.Contains(line, " -p example.org/overlap/producer ") || !strings.Contains(line, " -exportpipe ") {
			continue
		}
		if _, rest, ok := strings.Cut(line, " -linkobj "); ok {
			name, _, _ := strings.Cut(rest, " ")
			object, _ = strings.CutPrefix(strings.Trim(name, `"`), "$WORK/")
		}
	}
	if !filepath.IsLocal(object) {
		t.Fatalf("no split producer command:\n%s", trace)
	}
	return filepath.Join(b.workDir(t), object)
}

func (b overlapBuild) requireWorkDirRemoved(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(b.workDir(t)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("work dir not removed: stat = %v\n%s", err, b.trace(t))
	}
}

func (b overlapBuild) requireNoLeakedProcess(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(-pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("leaked process group %d: kill(-pid, 0) = %v\n%s", pid, err, b.trace(t))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (b overlapBuild) requireUnpublished(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(b.out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("consumer published without a successful producer: stat = %v", err)
	}
}

func (b overlapBuild) injectFault(t *testing.T, mode, object string) {
	switch mode {
	case "object-error":
		if err := os.Mkdir(object, 0700); err != nil {
			t.Fatal(err)
		}
	case "input-restored":
		b.write(t, "producer/p.go", strings.Replace(overlapSource, "42", "99", 1))
		b.write(t, "replacement", overlapSource)
		if err := os.Rename(filepath.Join(b.dir, "replacement"), filepath.Join(b.dir, "producer/p.go")); err != nil {
			t.Fatal(err)
		}
	}
}

func (b overlapBuild) checkRetry(ctx context.Context, t *testing.T, mode string) {
	if err := os.RemoveAll(filepath.Join(b.dir, "ssa")); err != nil {
		t.Fatal(err)
	}
	retry, err := b.command(ctx, t, "4", "retry.a").CombinedOutput()
	if err != nil {
		t.Fatalf("retry: %v\n%s", err, retry)
	}
	for _, pkg := range []string{"producer", "consumer"} {
		compiled := bytes.Contains(retry, []byte(" -p example.org/overlap/"+pkg+" "))
		if compiled != (mode != "success") {
			t.Fatalf("unexpected cache reuse for %s after %s:\n%s", pkg, mode, retry)
		}
	}
	if log, err := b.command(ctx, t, "1", "plain.a").CombinedOutput(); err != nil || bytes.Contains(log, []byte(" -exportpipe ")) {
		t.Fatalf("serial build: %v\n%s", err, log)
	}
	if log, err := b.commandWithCache(ctx, t, "4", t.TempDir(), "reference.a").CombinedOutput(); err != nil {
		t.Fatalf("reference build: %v\n%s", err, log)
	}
	read := func(path string) []byte {
		t.Helper()
		archive, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return archive
	}
	want := read(filepath.Join(b.dir, "reference.a"))
	if !bytes.Equal(read(filepath.Join(b.dir, "retry.a")), want) || mode == "success" && !bytes.Equal(read(b.out), want) {
		t.Fatal("parallel output differs from fresh-cache same-mode build")
	}
}
