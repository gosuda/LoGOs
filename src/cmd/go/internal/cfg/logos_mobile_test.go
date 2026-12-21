// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"cmd/internal/quoted"
)

func TestMobileCompilerResolution(t *testing.T) {
	for _, tc := range []struct{ arch, sdk, clangArch string }{
		{"amd64", "iphonesimulator", "x86_64"},
		{"arm64", "iphoneos", "arm64"},
		{"arm", "", ""},
	} {
		if sdk, arch := iosSDK(tc.arch); sdk != tc.sdk || arch != tc.clangArch {
			t.Errorf("ios/%s: got %q %q, want %q %q", tc.arch, sdk, arch, tc.sdk, tc.clangArch)
		}
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("ANDROID_NDK_ROOT", "")
	for _, tc := range []struct{ target, host string }{
		{"ios", "linux/amd64"},
		{"ios", "darwin/arm64"},
		{"android", "linux/amd64"},
		{"linux", "linux/amd64"},
	} {
		if got := mobileCompiler(tc.target, "arm64", tc.host, "cc"); got != "" {
			t.Errorf("%s on %s without an SDK: got %q", tc.target, tc.host, got)
		}
	}
}

func TestMobileNDKCompiler(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("NDK discovery requires a Linux or Darwin host")
	}
	testenv.MustHaveSymlink(t)
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("need a C compiler executable for the NDK layout")
	}
	root := filepath.Join(t.TempDir(), `NDK "release"`)
	t.Setenv("ANDROID_NDK_HOME", root)
	t.Setenv("ANDROID_NDK_ROOT", "")
	for _, tc := range []struct{ host, arch, kind, wrapper string }{
		{"linux/amd64", "arm64", "cc", "aarch64-linux-android21-clang"},
		{"linux/amd64", "arm64", "c++", "aarch64-linux-android21-clang++"},
		{"linux/amd64", "amd64", "cc", "x86_64-linux-android21-clang"},
		{"linux/amd64", "386", "cc", "i686-linux-android21-clang"},
		{"linux/amd64", "arm", "cc", "armv7a-linux-androideabi21-clang"},
		{"darwin/arm64", "arm64", "cc", "aarch64-linux-android21-clang"},
	} {
		hostOS, _, _ := strings.Cut(tc.host, "/")
		bin := filepath.Join(root, "toolchains", "llvm", "prebuilt", hostOS+"-x86_64", "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(bin, tc.wrapper)
		if err := os.Symlink(cc, want); err != nil {
			t.Fatal(err)
		}
		cmd := mobileCompiler("android", tc.arch, tc.host, tc.kind)
		if args, err := quoted.Split(cmd); err != nil || !slices.Equal(args, []string{want}) {
			t.Errorf("%s/%s %s: got %q (%v), want one argument %q", tc.host, tc.arch, tc.kind, cmd, err, want)
		}
	}
	for _, host := range []string{"linux/arm64", "windows/amd64", "freebsd/amd64"} {
		if got := mobileCompiler("android", "arm64", host, "cc"); got != "" {
			t.Errorf("unsupported host %s: got %q", host, got)
		}
	}
	t.Setenv("ANDROID_NDK_HOME", t.TempDir())
	if got := mobileCompiler("android", "arm64", "linux/amd64", "cc"); got != "" {
		t.Errorf("missing NDK wrapper: got %q", got)
	}
}

func TestMobilePackagesLoad(t *testing.T) {
	goTool := testenv.GoToolPath(t)
	dir := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum"} {
		text, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src", "cmd", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "go.mod" {
			text = []byte(strings.Replace(string(text), "module cmd", "module example.com/probe", 1))
		}
		if err := os.WriteFile(filepath.Join(dir, name), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sdk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"probe.go":            mobilePackagesProbe,
		"sdk/go.mod":          "module example.com/sdk\n\ngo 1.27\n",
		"sdk/logos.toml":      "[build]\ncgo = \"forbid\"\n",
		"sdk/api_android.lgo": "//go:build android && arm64\n\npackage sdk\nfunc Platform(n *int?) int { return 1 }\n",
		"sdk/api_ios.lgo":     "//go:build ios && arm64\n\npackage sdk\nfunc Platform(n uint32) string { return \"ios\" }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Dir(goTool)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOENV", "off")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOOS", runtime.GOOS)
	t.Setenv("GOARCH", runtime.GOARCH)
	t.Setenv("GOPACKAGESDRIVER", "off")
	cmd := testenv.Command(t, goTool, "build", "-mod=readonly", "-o", filepath.Join(dir, "probe"+ExeSuffix), ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		if strings.Contains(string(out), "module lookup disabled by GOPROXY=off") {
			t.Skipf("pinned go/packages modules not cached: %s", out)
		}
		t.Fatalf("building go/packages probe: %v\n%s", err, out)
	}
	cmd = testenv.Command(t, filepath.Join(dir, "probe"+ExeSuffix))
	cmd.Dir = filepath.Join(dir, "sdk")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOARCH=arm64", "GOCACHE="+filepath.Join(dir, "cache"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("loading SDK through go/packages: %v\n%s", err, out)
	}
}

const mobilePackagesProbe = `package main

import (
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

func main() {
	for _, target := range []string{"android", "ios"} {
		if err := os.Setenv("GOOS", target); err != nil { log.Fatal(err) }
		var files []string
		var signature types.Type
		for attempt := range 2 {
			pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, ".")
			if err != nil || len(pkgs) != 1 || packages.PrintErrors(pkgs) != 0 {
				log.Fatalf("%s load %d: %v (%d packages)", target, attempt, err, len(pkgs))
			}
			p := pkgs[0]
			fn := p.Types.Scope().Lookup("Platform")
			if p.PkgPath != "example.com/sdk" || fn == nil || len(p.Syntax) != 1 || len(p.CompiledGoFiles) != 1 || !strings.HasSuffix(p.CompiledGoFiles[0], "api_"+target+".go") {
				log.Fatalf("%s: missing Platform or wrong package: %s %v", target, p.PkgPath, p.CompiledGoFiles)
			}
			if attempt != 0 && (!slices.Equal(files, p.CompiledGoFiles) || !types.Identical(signature, fn.Type())) {
				log.Fatalf("%s: warm load changed files or signature", target)
			}
			if attempt == 0 {
				for _, compiled := range p.CompiledGoFiles {
					resolved := compiled
					if !filepath.IsAbs(resolved) {
						resolved = filepath.Join(p.Dir, resolved)
					}
					info, err := os.Lstat(resolved)
					if err != nil { log.Fatal(err) }
					if !info.Mode().IsRegular() {
						log.Fatalf("%s: CompiledGoFiles entry %q (%s) is not a regular file: %v", target, compiled, resolved, info.Mode())
					}
					if runtime.GOOS != "windows" {
						victim, err := os.CreateTemp(filepath.Dir(resolved), "victim-*")
						if err != nil { log.Fatal(err) }
						victimPath := victim.Name()
						if _, err := victim.Write(make([]byte, info.Size())); err != nil { log.Fatal(err) }
						if err := victim.Close(); err != nil { log.Fatal(err) }
						if err := os.Remove(resolved); err != nil { log.Fatal(err) }
						if err := os.Symlink(filepath.Base(victimPath), resolved); err != nil { log.Fatal(err) }
					}
				}
			}
			files, signature = p.CompiledGoFiles, fn.Type()
		}
		cmd := exec.Command("go", "list", "-export", "-f", "{{.Export}}", ".")
		cmd.Env = append(os.Environ(), "GOCACHE="+os.Getenv("GOCACHE")+"-clean-"+target)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil { log.Fatal(err) }
		imp := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
			return os.Open(strings.TrimSpace(string(out)))
		})
		pkg, err := imp.Import("example.com/sdk")
		if err != nil { log.Fatal(err) }
		want := pkg.Scope().Lookup("Platform").Type()
		if !types.Identical(signature, want) { log.Fatalf("%s: got %v, want %v", target, signature, want) }
	}
}
`
