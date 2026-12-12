// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syntax

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const corpusRootEnv = "LOGOS_CORPUS_ROOT"

type corpusKind string

const (
	corpusKindGo    corpusKind = "go"
	corpusKindLogos corpusKind = "lgo"
	corpusKindWalk  corpusKind = "walk"
)

type corpusCounts struct {
	Accepted int
	Rejected int
}

type corpusFailure struct {
	Path   string
	Kind   corpusKind
	Errors []string
}

type corpusReport struct {
	Root     string
	Go       corpusCounts
	Logos    corpusCounts
	Failures []corpusFailure
}

func resolveCorpusRoot() (string, bool, error) {
	root, ok := os.LookupEnv(corpusRootEnv)
	if !ok {
		return "", false, nil
	}
	if strings.TrimSpace(root) == "" {
		return "", true, fmt.Errorf("%s is set but empty", corpusRootEnv)
	}
	return root, true, nil
}

func classifyCorpusPath(path string) (corpusKind, Mode, bool) {
	switch filepath.Ext(path) {
	case ".go":
		return corpusKindGo, CheckBranches, true
	case ".lgo":
		return corpusKindLogos, CheckBranches | LogosMode, true
	default:
		return "", 0, false
	}
}

func (r *corpusReport) recordFailure(path string, kind corpusKind, msgs ...string) {
	switch kind {
	case corpusKindGo:
		r.Go.Rejected++
	case corpusKindLogos:
		r.Logos.Rejected++
	}
	r.Failures = append(r.Failures, corpusFailure{
		Path:   path,
		Kind:   kind,
		Errors: msgs,
	})
}

func (r *corpusReport) totalSources() int {
	return r.Go.Accepted + r.Go.Rejected + r.Logos.Accepted + r.Logos.Rejected
}

func parseCorpusFile(path string, mode Mode) []string {
	var errs []string
	file, err := ParseFile(path, func(e error) {
		errs = append(errs, e.Error())
	}, nil, mode)
	if len(errs) == 0 && err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) == 0 && file == nil {
		errs = append(errs, "parser returned nil AST without error")
	}
	return errs
}

func (r *corpusReport) visitEntry(path string, d fs.DirEntry, err error) error {
	if err != nil {
		if path == r.Root {
			return fmt.Errorf("read corpus root %q: %w", r.Root, err)
		}
		kind, _, ok := classifyCorpusPath(path)
		if !ok {
			kind = corpusKindWalk
		}
		r.recordFailure(path, kind, err.Error())
		return nil
	}
	if d.Type()&fs.ModeSymlink != 0 {
		kind, _, ok := classifyCorpusPath(path)
		if !ok {
			kind = corpusKindWalk
		}
		r.recordFailure(path, kind, "symlink is not allowed in corpus")
		return nil
	}
	if d.IsDir() {
		return nil
	}
	kind, mode, ok := classifyCorpusPath(path)
	if !ok {
		return nil
	}
	if !d.Type().IsRegular() {
		r.recordFailure(path, kind, fmt.Sprintf("non-regular source entry (%s)", d.Type()))
		return nil
	}
	if errs := parseCorpusFile(path, mode); len(errs) > 0 {
		r.recordFailure(path, kind, errs...)
		return nil
	}
	switch kind {
	case corpusKindGo:
		r.Go.Accepted++
	case corpusKindLogos:
		r.Logos.Accepted++
	}
	return nil
}

func walkLogosCorpus(root string) (corpusReport, error) {
	report := corpusReport{Root: root}
	if strings.TrimSpace(root) == "" {
		return report, fmt.Errorf("%s is empty", corpusRootEnv)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return report, fmt.Errorf("stat corpus root %q: %w", root, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return report, fmt.Errorf("corpus root %q is a symlink", root)
	}
	if !info.IsDir() {
		return report, fmt.Errorf("corpus root %q is not a directory", root)
	}
	if err := filepath.WalkDir(root, report.visitEntry); err != nil {
		return report, err
	}
	if report.totalSources() == 0 && len(report.Failures) == 0 {
		return report, fmt.Errorf("corpus root %q contains no .go or .lgo source files", root)
	}
	return report, nil
}

func TestLogosSourceCorpus(t *testing.T) {
	root, set, err := resolveCorpusRoot()
	if !set {
		t.Skipf("%s is unset", corpusRootEnv)
	}
	if err != nil {
		t.Fatal(err)
	}
	report, err := walkLogosCorpus(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("corpus root=%s go(accepted=%d rejected=%d) lgo(accepted=%d rejected=%d)",
		report.Root, report.Go.Accepted, report.Go.Rejected, report.Logos.Accepted, report.Logos.Rejected)
	for _, failure := range report.Failures {
		t.Errorf("%s [%s]: %s", failure.Path, failure.Kind, strings.Join(failure.Errors, "; "))
	}
}

func writeCorpusFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func requireCorpusSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatalf("symlink %s -> %s: %v", link, target, err)
	}
}

func assertFailurePaths(t *testing.T, failures []corpusFailure, wantPaths []string) {
	t.Helper()
	got := make([]string, len(failures))
	for i, f := range failures {
		got[i] = f.Path
	}
	want := slices.Clone(wantPaths)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("failing paths = %q, want %q", got, want)
	}
}

func TestLogosSourceCorpusEnvContract(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		t.Setenv(corpusRootEnv, "")
		if err := os.Unsetenv(corpusRootEnv); err != nil {
			t.Fatal(err)
		}
		root, set, err := resolveCorpusRoot()
		if set || root != "" || err != nil {
			t.Fatalf("resolveCorpusRoot() = (%q, %v, %v), want (\"\", false, nil)", root, set, err)
		}
	})

	t.Run("explicitly_empty", func(t *testing.T) {
		t.Setenv(corpusRootEnv, "")
		_, set, err := resolveCorpusRoot()
		if !set || err == nil {
			t.Fatalf("resolveCorpusRoot() = (_, %v, %v), want set=true and non-nil error", set, err)
		}
	})

	t.Run("whitespace_only", func(t *testing.T) {
		t.Setenv(corpusRootEnv, " \t\n ")
		_, set, err := resolveCorpusRoot()
		if !set || err == nil {
			t.Fatalf("resolveCorpusRoot() = (_, %v, %v), want set=true and non-nil error", set, err)
		}
	})

	t.Run("populated", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv(corpusRootEnv, dir)
		root, set, err := resolveCorpusRoot()
		if !set || err != nil || root != dir {
			t.Fatalf("resolveCorpusRoot() = (%q, %v, %v), want (%q, true, nil)", root, set, err, dir)
		}
	})
}

func TestLogosSourceCorpusWalkerPositiveControls(t *testing.T) {
	validGo := `package sample

func sum(xs []int) int {
	errdefer := 0
loop:
	for _, x := range xs {
		if x < 0 {
			break loop
		}
		errdefer += x
	}
	return errdefer
}
`
	nativeLogos := `package native

type User struct {
	Name string
}

func fetch() (*User?, error) {
	return nil, nil
}

func cleanup() error {
	return nil
}

func label(fallback string) (string, error) {
	errdefer cleanup()?
	u := fetch()?
	name := u?.Name ?? fallback
	return $"user={name}", nil
}
`

	t.Run("mixed_standalone_directory", func(t *testing.T) {
		root := t.TempDir()
		writeCorpusFile(t, filepath.Join(root, "go_proj", "valid.go"), validGo)
		writeCorpusFile(t, filepath.Join(root, "logos_proj", "plain_go.lgo"), validGo)
		writeCorpusFile(t, filepath.Join(root, "logos_proj", "native.lgo"), nativeLogos)
		writeCorpusFile(t, filepath.Join(root, "logos_proj", "UPSTREAM.md"), "metadata\n")
		writeCorpusFile(t, filepath.Join(root, "LICENSE"), "MIT\n")

		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		if len(report.Failures) != 0 {
			t.Fatalf("unexpected failures: %+v", report.Failures)
		}
		wantGo := corpusCounts{Accepted: 1, Rejected: 0}
		wantLogos := corpusCounts{Accepted: 2, Rejected: 0}
		if report.Go != wantGo {
			t.Fatalf("Go counts = %+v, want %+v", report.Go, wantGo)
		}
		if report.Logos != wantLogos {
			t.Fatalf("Logos counts = %+v, want %+v", report.Logos, wantLogos)
		}
	})

	t.Run("go_only_corpus", func(t *testing.T) {
		root := t.TempDir()
		writeCorpusFile(t, filepath.Join(root, "proj", "main.go"), validGo)

		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		if len(report.Failures) != 0 {
			t.Fatalf("unexpected failures: %+v", report.Failures)
		}
		if report.Go != (corpusCounts{Accepted: 1}) || report.Logos != (corpusCounts{}) {
			t.Fatalf("counts = go:%+v lgo:%+v, want go:{1 0} lgo:{0 0}", report.Go, report.Logos)
		}
	})

	t.Run("logos_only_corpus", func(t *testing.T) {
		root := t.TempDir()
		writeCorpusFile(t, filepath.Join(root, "proj", "native.lgo"), nativeLogos)

		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		if len(report.Failures) != 0 {
			t.Fatalf("unexpected failures: %+v", report.Failures)
		}
		if report.Go != (corpusCounts{}) || report.Logos != (corpusCounts{Accepted: 1}) {
			t.Fatalf("counts = go:%+v lgo:%+v, want go:{0 0} lgo:{1 0}", report.Go, report.Logos)
		}
	})
}

func TestLogosSourceCorpusWalkerNegativeControls(t *testing.T) {
	t.Run("empty_root_string", func(t *testing.T) {
		if _, err := walkLogosCorpus(""); err == nil {
			t.Fatal("walkLogosCorpus(\"\") succeeded, want error")
		}
	})

	t.Run("missing_root", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		if _, err := walkLogosCorpus(missing); err == nil {
			t.Fatalf("walkLogosCorpus(%q) succeeded, want error", missing)
		}
	})

	t.Run("regular_file_root", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "single.go")
		writeCorpusFile(t, file, "package p\n")
		if _, err := walkLogosCorpus(file); err == nil {
			t.Fatalf("walkLogosCorpus(%q) succeeded on non-directory, want error", file)
		}
	})

	t.Run("directory_without_sources", func(t *testing.T) {
		root := t.TempDir()
		writeCorpusFile(t, filepath.Join(root, "README.md"), "no sources\n")
		if _, err := walkLogosCorpus(root); err == nil {
			t.Fatalf("walkLogosCorpus(%q) succeeded with zero source files, want error", root)
		}
	})

	t.Run("unreadable_root", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "locked")
		writeCorpusFile(t, filepath.Join(root, "ok.go"), "package p\n")
		if err := os.Chmod(root, 0); err != nil {
			t.Fatalf("chmod 0 %s: %v", root, err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(root, 0o755); err != nil {
				t.Logf("restore mode on %s: %v", root, err)
			}
		})
		if _, err := os.ReadDir(root); err == nil {
			t.Skip("filesystem permits reading mode 0000 directory")
		}
		if _, err := walkLogosCorpus(root); err == nil {
			t.Fatalf("walkLogosCorpus(%q) succeeded on unreadable root, want error", root)
		}
	})

	t.Run("unreadable_source_file", func(t *testing.T) {
		root := t.TempDir()
		writeCorpusFile(t, filepath.Join(root, "ok.go"), "package p\n")
		locked := filepath.Join(root, "locked.lgo")
		writeCorpusFile(t, locked, "package p\n")
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatalf("chmod 0 %s: %v", locked, err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(locked, 0o644); err != nil {
				t.Logf("restore mode on %s: %v", locked, err)
			}
		})
		if f, err := os.Open(locked); err == nil {
			if cerr := f.Close(); cerr != nil {
				t.Logf("close %s: %v", locked, cerr)
			}
			t.Skip("filesystem permits reading mode 0000 file")
		}
		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		if report.Go != (corpusCounts{Accepted: 1}) || report.Logos != (corpusCounts{Rejected: 1}) {
			t.Fatalf("counts = go:%+v lgo:%+v, want go:{1 0} lgo:{0 1}", report.Go, report.Logos)
		}
		assertFailurePaths(t, report.Failures, []string{locked})
	})

	t.Run("symlink_root", func(t *testing.T) {
		base := t.TempDir()
		realRoot := filepath.Join(base, "real")
		writeCorpusFile(t, filepath.Join(realRoot, "ok.go"), "package p\n")
		linkRoot := filepath.Join(base, "link")
		requireCorpusSymlink(t, realRoot, linkRoot)
		if _, err := walkLogosCorpus(linkRoot); err == nil {
			t.Fatalf("walkLogosCorpus(%q) succeeded on symlink root, want error", linkRoot)
		}
	})

	t.Run("symlink_entries", func(t *testing.T) {
		base := t.TempDir()
		root := filepath.Join(base, "corpus")
		outside := filepath.Join(base, "outside")
		okGo := filepath.Join(root, "ok.go")
		writeCorpusFile(t, okGo, "package p\n")
		writeCorpusFile(t, filepath.Join(outside, "ext.lgo"), "package p\n")

		linkFile := filepath.Join(root, "linked.go")
		linkDir := filepath.Join(root, "linked_dir")
		requireCorpusSymlink(t, okGo, linkFile)
		requireCorpusSymlink(t, outside, linkDir)

		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		if report.Go != (corpusCounts{Accepted: 1, Rejected: 1}) || report.Logos != (corpusCounts{}) {
			t.Fatalf("counts = go:%+v lgo:%+v, want go:{1 1} lgo:{0 0}", report.Go, report.Logos)
		}
		assertFailurePaths(t, report.Failures, []string{linkFile, linkDir})
	})

	t.Run("logos_feature_rejected_in_go_file", func(t *testing.T) {
		root := t.TempDir()
		badGo := filepath.Join(root, "native_in_go.go")
		writeCorpusFile(t, badGo, "package p\n\nfunc f(x int?) int { return x ?? 0 }\n")

		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		if report.Go != (corpusCounts{Rejected: 1}) || report.Logos != (corpusCounts{}) {
			t.Fatalf("counts = go:%+v lgo:%+v, want go:{0 1} lgo:{0 0}", report.Go, report.Logos)
		}
		assertFailurePaths(t, report.Failures, []string{badGo})
	})

	t.Run("parse_and_branch_errors_by_kind", func(t *testing.T) {
		root := t.TempDir()
		writeCorpusFile(t, filepath.Join(root, "good.go"), "package p\n\nfunc ok() int { return 1 }\n")
		badGoSyntax := filepath.Join(root, "bad_syntax.go")
		writeCorpusFile(t, badGoSyntax, "package p\n\nfunc broken( {}\n")
		badGoBranch := filepath.Join(root, "bad_branch.go")
		writeCorpusFile(t, badGoBranch, "package p\n\nfunc f() {\nunused:\n\t_ = 1\n}\n")

		writeCorpusFile(t, filepath.Join(root, "good.lgo"), "package p\n\nfunc ok(x int?) int { return x ?? 1 }\n")
		badLogosSyntax := filepath.Join(root, "bad_syntax.lgo")
		writeCorpusFile(t, badLogosSyntax, "package p\n\nfunc f(x int??) {}\n")
		badLogosBranch := filepath.Join(root, "bad_branch.lgo")
		writeCorpusFile(t, badLogosBranch, "package p\n\nfunc f() {\n\tbreak\n}\n")

		report, err := walkLogosCorpus(root)
		if err != nil {
			t.Fatalf("walkLogosCorpus(%q): %v", root, err)
		}
		wantGo := corpusCounts{Accepted: 1, Rejected: 2}
		wantLogos := corpusCounts{Accepted: 1, Rejected: 2}
		if report.Go != wantGo || report.Logos != wantLogos {
			t.Fatalf("counts = go:%+v lgo:%+v, want go:%+v lgo:%+v", report.Go, report.Logos, wantGo, wantLogos)
		}
		assertFailurePaths(t, report.Failures, []string{
			badGoBranch,
			badGoSyntax,
			badLogosBranch,
			badLogosSyntax,
		})
	})
}
