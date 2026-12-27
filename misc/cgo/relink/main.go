// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Run on native Linux with the toolchain under test first on PATH:
//
//	go run misc/cgo/relink/main.go -n 12 > relink.csv
//
// Use -cc for a single compiler executable. Build the cgo archives once.
// Each round runs cmd/link on identical archives in three modes. Compare
// external and internal for wall time. Only traced uses a wrapper. Its
// driver columns sum wall times including failed probes but excluding
// wrapper startup. Zero counts in other modes mean no instrumentation.
// This measures neither go build nor call latency.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const fixture = `package main
// static int plus(int a, int b) { return a + b; }
import "C"

func main() { println(C.plus(40, 2)) }
`

func main() {
	if trace := os.Getenv("LOGOS_RELINK_TRACE"); trace != "" {
		driver(trace)
		return
	}
	n := flag.Int("n", 12, "rounds after warmup (a multiple of 6 balances order)")
	cc := flag.String("cc", "gcc", "native C compiler executable")
	flag.Parse()
	if *n < 1 || flag.NArg() != 0 || runtime.GOOS != "linux" {
		log.Fatal("need native Linux and a positive round count")
	}
	if err := run(*n, *cc); err != nil {
		log.Fatal(err)
	}
}

// driver runs as -extld. Pass through the real driver's output and status.
// Classify the linker's input files, not flags shared by multiple commands.
func driver(trace string) {
	kind := "other"
	for _, arg := range os.Args[1:] {
		switch filepath.Base(arg) {
		case "trivial.c":
			kind = "probe"
		case "go.o":
			kind = "final"
		}
	}
	cmd := exec.Command(os.Getenv("CC"), os.Args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	start := time.Now()
	err := cmd.Run()
	ns := time.Since(start).Nanoseconds()
	f, openErr := os.OpenFile(trace, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if openErr != nil {
		log.Fatal(openErr)
	}
	_, writeErr := fmt.Fprintln(f, kind, ns)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		log.Fatal(err)
	}
	if err != nil {
		if cmd.ProcessState == nil {
			log.Fatal(err)
		}
		os.Exit(cmd.ProcessState.ExitCode())
	}
}

func run(n int, cc string) error {
	cc, err := exec.LookPath(cc)
	if err != nil {
		return err
	}
	cc, err = filepath.Abs(cc)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "relink-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(fixture), 0600); err != nil {
		return err
	}
	env := append(os.Environ(), "GOCACHE="+filepath.Join(dir, "cache"), "CC="+cc,
		"CGO_ENABLED=1", "GOENV=off", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GOCACHEPROG=",
		"GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	tool := exec.Command("go", "env", "GOTOOLDIR", "GOVERSION")
	tool.Dir, tool.Env, tool.Stderr = dir, env, os.Stderr
	metadata, err := tool.Output()
	if err != nil {
		return fmt.Errorf("locate linker: %w", err)
	}
	toolDir, version, ok := strings.Cut(strings.TrimSuffix(string(metadata), "\n"), "\n")
	if !ok || !filepath.IsAbs(toolDir) {
		return fmt.Errorf("unexpected go env output %q", metadata)
	}
	link := filepath.Join(toolDir, "link")
	list := exec.Command("go", "list", "-deps", "-export", "-f",
		"{{if .Export}}packagefile {{.ImportPath}}={{.Export}}{{end}}", "main.go")
	list.Dir, list.Env, list.Stderr = dir, env, os.Stderr
	cfg, err := list.Output()
	if err != nil {
		return fmt.Errorf("build cgo archives: %w", err)
	}
	var archive string
	for line := range strings.Lines(string(cfg)) {
		if path, ok := strings.CutPrefix(line, "packagefile command-line-arguments="); ok {
			archive = strings.TrimSuffix(path, "\n")
		}
	}
	if archive == "" {
		return errors.New("missing main archive")
	}
	if err := os.WriteFile(filepath.Join(dir, "importcfg"), cfg, 0600); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%s %s/%s link=%s cc=%s\n", version, runtime.GOOS, runtime.GOARCH, link, cc)
	fmt.Println("round,mode,link_ns,probes,probe_ns,finals,final_ns,other,other_ns,bytes")
	// Each mode runs twice at each position per six measured rounds.
	orders := [...][3]string{
		{"internal", "external", "traced"}, {"traced", "external", "internal"},
		{"external", "traced", "internal"}, {"internal", "traced", "external"},
		{"traced", "internal", "external"}, {"external", "internal", "traced"},
	}
	for i := 0; i <= n; i++ {
		for _, mode := range orders[i%len(orders)] {
			name := fmt.Sprintf("%d-%s", i, mode)
			out := filepath.Join(dir, name)
			linkMode, extld, linkEnv := mode, cc, env
			if mode == "traced" {
				linkMode, extld = "external", self
				linkEnv = append(env, "LOGOS_RELINK_TRACE="+out+".log")
			}
			cmd := exec.Command(link, "-importcfg=importcfg", "-linkmode="+linkMode,
				fmt.Sprintf("-extld=%q", extld), "-o", out, archive)
			cmd.Dir, cmd.Env, cmd.Stderr = dir, linkEnv, os.Stderr
			start := time.Now()
			err := cmd.Run()
			ns := time.Since(start).Nanoseconds()
			if err != nil {
				return fmt.Errorf("link %s: %w", name, err)
			}
			if err := report(i, mode, out, ns); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

func report(i int, mode, out string, ns int64) error {
	got, err := exec.Command(out).CombinedOutput()
	if err != nil || string(got) != "42\n" {
		return fmt.Errorf("expected 42, got %q (error %v)", got, err)
	}
	info, err := os.Stat(out)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(out + ".log")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	type calls struct{ count, ns int64 }
	var probe, final, other calls
	categories := map[string]*calls{"probe": &probe, "final": &final, "other": &other}
	for line := range bytes.Lines(data) {
		var kind string
		var elapsed int64
		if _, err := fmt.Sscan(string(line), &kind, &elapsed); err != nil {
			return err
		}
		c := categories[kind]
		if c == nil {
			return fmt.Errorf("unknown driver invocation %q", kind)
		}
		c.count++
		c.ns += elapsed
	}
	if mode == "traced" && final.count != 1 || mode != "traced" && len(data) != 0 {
		return fmt.Errorf("unexpected driver trace %q", data)
	}
	if i > 0 {
		fmt.Printf("%d,%s,%d,%d,%d,%d,%d,%d,%d,%d\n", i, mode, ns, probe.count, probe.ns,
			final.count, final.ns, other.count, other.ns, info.Size())
	}
	return os.Remove(out)
}
