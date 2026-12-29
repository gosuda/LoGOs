// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Compare cmd/gofmt builds and their output on two clean, built LoGOs trees.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type build struct {
	WallNS, CPUNS, MaxRSSKiB, CacheBytes int64
}

type sample struct {
	Pair       int
	Revision   string
	Cold, Edit build
	RuntimeNS  []int64
}

func order(pair int) [2]int { return [2]int{pair % 2, 1 - pair%2} }

// Change the command's behavior without changing the checkout.
func edit(src []byte) ([]byte, error) {
	before := []byte(`flag.Bool("s", false,`)
	if bytes.Count(src, before) != 1 {
		return nil, errors.New("expected exactly one gofmt simplification flag")
	}
	return bytes.Replace(src, before, []byte(`flag.Bool("s", true,`), 1), nil
}

// Count regular file blocks once per inode, even with cache hard links.
func allocatedBytes(root string) (int64, error) {
	var total int64
	seen := make(map[[2]uint64]bool)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		s := info.Sys().(*syscall.Stat_t)
		if s.Nlink > 1 {
			key := [2]uint64{s.Dev, s.Ino}
			if seen[key] {
				return nil
			}
			seen[key] = true
		}
		total += s.Blocks * 512
		return nil
	})
	return total, err
}

func fixture() (input, normal, simplified []byte) {
	var src, want bytes.Buffer
	src.WriteString("package p\n")
	want.WriteString("package p\n\n")
	for i := range 2048 {
		fmt.Fprintf(&src, "func f%04d(x []int)[]int{return x[:len(x)]}\n", i)
		fmt.Fprintf(&want, "func f%04d(x []int) []int { return x[:len(x)] }\n", i)
	}
	return src.Bytes(), want.Bytes(), bytes.ReplaceAll(want.Bytes(), []byte(":len(x)"), []byte(":"))
}

func measure(root string) (s sample, err error) {
	tmp, err := os.MkdirTemp("", "weekly-")
	if err != nil {
		return s, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	cache := filepath.Join(tmp, "cache")
	bin := filepath.Join(tmp, "gofmt")
	env := []string{
		"GOROOT=" + root, "GOCACHE=" + cache, "HOME=" + tmp, "TMPDIR=" + tmp,
		"PATH=" + filepath.Join(root, "bin") + ":/usr/bin:/bin",
		"GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off",
		"CGO_ENABLED=0", "GOMAXPROCS=4",
	}
	compile := func(overlay string) (build, error) {
		args := []string{"build", "-p=4", "-trimpath", "-o", bin}
		if overlay != "" {
			args = append(args, "-overlay", overlay)
		}
		cmd := exec.Command(filepath.Join(root, "bin/go"), append(args, "cmd/gofmt")...)
		cmd.Dir, cmd.Env, cmd.Stderr = tmp, env, os.Stderr
		start := time.Now()
		if err := cmd.Run(); err != nil {
			return build{}, fmt.Errorf("build gofmt: %w", err)
		}
		b := build{WallNS: time.Since(start).Nanoseconds()}
		ps := cmd.ProcessState
		b.CPUNS = (ps.UserTime() + ps.SystemTime()).Nanoseconds()
		b.MaxRSSKiB = ps.SysUsage().(*syscall.Rusage).Maxrss
		n, err := allocatedBytes(cache)
		b.CacheBytes = n
		return b, err
	}
	input, normal, simplified := fixture()
	run := func(want []byte) (int64, error) {
		cmd := exec.Command(bin)
		cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stderr = tmp, env, bytes.NewReader(input), os.Stderr
		start := time.Now()
		out, err := cmd.Output()
		elapsed := time.Since(start).Nanoseconds()
		if err != nil {
			return 0, fmt.Errorf("run gofmt: %w", err)
		}
		if !bytes.Equal(out, want) {
			return 0, errors.New("gofmt output mismatch")
		}
		return elapsed, nil
	}
	s.Cold, err = compile("")
	if err != nil {
		return s, err
	}
	if _, err := run(normal); err != nil {
		return s, fmt.Errorf("cold: %w", err)
	}
	for range 5 {
		ns, err := run(normal)
		if err != nil {
			return s, err
		}
		s.RuntimeNS = append(s.RuntimeNS, ns)
	}

	path := filepath.Join(root, "src/cmd/gofmt/gofmt.go")
	src, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	changed, err := edit(src)
	if err != nil {
		return s, err
	}
	replacement := filepath.Join(tmp, "edit.go")
	if err := os.WriteFile(replacement, changed, 0600); err != nil {
		return s, err
	}
	overlay := filepath.Join(tmp, "overlay.json")
	data, err := json.Marshal(map[string]map[string]string{"Replace": {path: replacement}})
	if err != nil {
		return s, err
	}
	if err := os.WriteFile(overlay, data, 0600); err != nil {
		return s, err
	}
	s.Edit, err = compile(overlay)
	if err != nil {
		return s, err
	}
	if _, err := run(simplified); err != nil {
		return s, fmt.Errorf("edit: %w", err)
	}
	return s, nil
}

func git(root string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func main() {
	pairs := flag.Int("pairs", 8, "positive even pair count")
	flag.Parse()
	if flag.NArg() != 2 || *pairs < 2 || *pairs%2 != 0 {
		log.Fatal("usage: measure [-pairs even] OLD_GOROOT NEW_GOROOT")
	}
	var root, sha, tree [2]string
	for i, arg := range flag.Args() {
		abs, err := filepath.Abs(arg)
		if err != nil {
			log.Fatal(err)
		}
		root[i], err = filepath.EvalSymlinks(abs)
		if err != nil {
			log.Fatal(err)
		}
		if git(root[i], "status", "--porcelain") != "" {
			log.Fatalf("dirty checkout: %s", arg)
		}
		sha[i] = git(root[i], "rev-parse", "HEAD")
		tree[i] = git(root[i], "rev-parse", "HEAD:src/cmd/gofmt")
	}
	if sha[0] == sha[1] || tree[0] != tree[1] {
		log.Fatal("need distinct revisions with identical cmd/gofmt source trees")
	}
	enc := json.NewEncoder(os.Stdout)
	for pair := range *pairs {
		for _, i := range order(pair) {
			s, err := measure(root[i])
			if err != nil {
				log.Fatalf("pair %d, %s: %v", pair+1, sha[i], err)
			}
			s.Pair, s.Revision = pair+1, sha[i]
			if err := enc.Encode(s); err != nil {
				log.Fatal(err)
			}
		}
	}
}
