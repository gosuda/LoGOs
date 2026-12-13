// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"bytes"
	"flag"
	"fmt"
	"internal/testenv"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func BenchmarkFreezeDynamicMap1024(b *testing.B) {
	src := make(map[int]int, 1024)
	for i := range 1024 {
		src[i] = 3*i + 1
	}
	b.ReportAllocs()
	var got *map[int]int
	for b.Loop() {
		got = Freeze(&src)
	}
	if !maps.Equal(*got, src) {
		b.Fatal("frozen map lost entries")
	}
	delete(src, 0)
	if (*got)[0] != 1 {
		b.Fatal("frozen map aliases source")
	}
}

func BenchmarkFreezeDynamicBytes(b *testing.B) {
	full := make([]byte, 64<<10)
	for i := range full {
		full[i] = byte(i)
	}
	src := full[:1024]
	b.SetBytes(int64(len(full)))
	b.ReportAllocs()
	var got *[]byte
	for b.Loop() {
		got = Freeze(&src)
	}
	if len(*got) != len(src) || cap(*got) != cap(src) || !bytes.Equal((*got)[:cap(src)], full) {
		b.Fatal("frozen slice lost capacity or tail data")
	}
	if &(*got)[0] == &src[0] {
		b.Fatal("frozen slice aliases source")
	}
}

func BenchmarkFixedWidthLookup(b *testing.B) {
	var src strings.Builder
	src.WriteString("package probe\n\nconst big = map[string]int{\n")
	for i, key := range constBenchKeys() {
		fmt.Fprintf(&src, "%q: %d,\n", key, i+1)
	}
	src.WriteString("}\nfunc Probe(k string) (int, bool) { v, ok := big[k]; return v, ok }\n")
	dir := ejectLookupBench(b, src.String(), `package probe

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkHit(b *testing.B) {
	keys := make([]string, 1000)
	for i := range keys {
		keys[i] = fmt.Sprintf("k%05d", i)
		if v, ok := Probe(keys[i]); !ok || v != i+1 {
			b.Fatalf("hit %q = %d, %v", keys[i], v, ok)
		}
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		Probe(keys[i%len(keys)])
		i++
	}
}

func BenchmarkMiss(b *testing.B) {
	key := strings.Repeat("m", 256)
	if v, ok := Probe(key); ok || v != 0 {
		b.Fatalf("miss = %d, %v", v, ok)
	}
	b.ReportAllocs()
	for b.Loop() {
		Probe(key)
	}
}
`)
	b.Run("hit", func(b *testing.B) { runLookupBench(b, dir, "BenchmarkHit") })
	b.Run("miss", func(b *testing.B) { runLookupBench(b, dir, "BenchmarkMiss") })
}

func ejectLookupBench(b *testing.B, src, bench string) string {
	b.Helper()
	testenv.MustHaveGoBuild(b)
	logos := filepath.Join(filepath.Dir(testenv.GoToolPath(b)), "logos")
	if runtime.GOOS == "windows" {
		logos += ".exe"
	}
	dir := b.TempDir()
	out := filepath.Join(dir, "out")
	for name, data := range map[string]string{"go.mod": "module example.com/probe\n\ngo 1.27\n", "probe.lgo": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	cmd := testenv.Command(b, logos, "eject", "-o", out)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	if output, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("logos eject: %v\n%s", err, output)
	}
	if err := os.WriteFile(filepath.Join(out, "probe_test.go"), []byte(bench), 0o600); err != nil {
		b.Fatal(err)
	}
	return out
}

func runLookupBench(b *testing.B, dir, name string) {
	b.Helper()
	b.ReportAllocs()
	duration := flag.Lookup("test.benchtime").Value.String()
	cmd := testenv.Command(b, testenv.GoToolPath(b), "test", "-run=^$", "-bench=^"+name+"$", "-benchmem", "-benchtime="+duration, "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.Fatalf("ejected benchmark: %v\n%s", err, out)
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) < 8 || !strings.HasPrefix(fields[0], name) || fields[3] != "ns/op" {
			continue
		}
		for i := 2; i < len(fields); i += 2 {
			value, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(value, fields[i+1])
		}
		return
	}
	b.Fatalf("missing %s result:\n%s", name, out)
}
