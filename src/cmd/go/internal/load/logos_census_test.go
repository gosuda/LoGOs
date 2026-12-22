// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"context"
	"errors"
	"internal/testenv"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"cmd/go/internal/cfg"
	"cmd/go/internal/modinfo"
	"cmd/go/internal/modload"

	"golang.org/x/mod/module"
)

func TestScanModuleKindsDuplicateSiblings(t *testing.T) {
	const modPath = "example.com/m"
	const duplicate = "correctness::duplicate_stem_filename"
	const mixedPackage = "correctness::mixed_package"
	tests := []struct {
		name       string
		files      map[string]string
		plainGo    bool
		selectedGo bool
		importErr  string
		scanErr    string
		wantGo     []string
		wantLogos  []string
	}{
		{
			name: "canonical_alias",
			files: map[string]string{
				"sibling/x.lgo":        "package sibling\n",
				"sibling/x.\U0001f4dc": "package sibling\n",
			},
			importErr: duplicate,
			wantLogos: []string{modPath + "/good", modPath + "/sibling"},
		},
		{
			name: "alias_alias",
			files: map[string]string{
				"sibling/x.\u26a1":     "package sibling\n",
				"sibling/x.\U0001f4dc": "package sibling\n",
			},
			importErr: duplicate,
			wantLogos: []string{modPath + "/good", modPath + "/sibling"},
		},
		{
			name: "variation_alias",
			files: map[string]string{
				"sibling/x.\u26a1":       "package sibling\n",
				"sibling/x.\u26a1\ufe0f": "package sibling\n",
			},
			importErr: duplicate,
			wantLogos: []string{modPath + "/good", modPath + "/sibling"},
		},
		{
			name: "external_test_alias",
			files: map[string]string{
				"sibling/x_test.lgo":        "package sibling_test\n",
				"sibling/x_test.\U0001f4dc": "package sibling_test\n",
			},
			importErr: duplicate,
			wantLogos: []string{modPath + "/good", modPath + "/sibling"},
		},
		{
			name: "duplicate_kind_still_mixes_module",
			files: map[string]string{
				"sibling/x.lgo":        "package sibling\n",
				"sibling/x.\U0001f4dc": "package sibling\n",
			},
			selectedGo: true,
			importErr:  duplicate,
			wantGo:     []string{modPath + "/good"},
			wantLogos:  []string{modPath + "/sibling"},
		},
		{
			name: "malformed_header_still_fails",
			files: map[string]string{
				"sibling/x.lgo":        "package\n",
				"sibling/x.\U0001f4dc": "package sibling\n",
			},
			importErr: "expected 'IDENT'",
			scanErr:   "expected 'IDENT'",
		},
		{
			name: "mixed_package_still_fails",
			files: map[string]string{
				"sibling/x.lgo":        "package sibling\n",
				"sibling/x.\U0001f4dc": "package sibling\n",
				"sibling/z.go":         "package sibling\n",
			},
			importErr: mixedPackage,
			scanErr:   mixedPackage,
		},
		{
			name: "plain_go_ignores_alias_siblings",
			files: map[string]string{
				"sibling/x.lgo":        "package sibling\n",
				"sibling/x.\U0001f4dc": "package sibling\n",
			},
			plainGo:    true,
			selectedGo: true,
			importErr:  "no buildable Go source files",
			wantGo:     []string{modPath + "/good"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if os.Getenv("GO_LOGOS_CENSUS_CHILD") != "1" {
				// A fresh process fixes the working directory before cfg, fsys,
				// module discovery, and cached build tags observe it.
				root := t.TempDir()
				files := maps.Clone(tt.files)
				files["go.mod"] = "module " + modPath + "\n\ngo 1.27\n"
				selected := "good/p.lgo"
				if tt.selectedGo {
					selected = "good/p.go"
				}
				files[selected] = "package good\n"
				for name, source := range files {
					path := filepath.Join(root, filepath.FromSlash(name))
					if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(source), 0o666); err != nil {
						t.Fatal(err)
					}
				}
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				cmd := testenv.CommandContext(t, ctx, testenv.Executable(t), "-test.run=^TestScanModuleKindsDuplicateSiblings$/^"+tt.name+"$", "-test.v")
				cmd.Dir = root
				cmd.Env = append(cmd.Environ(),
					"GO_LOGOS_CENSUS_CHILD=1", "GO111MODULE=on", "GOWORK=off",
					"GOENV=off", "GOFLAGS=", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("census subprocess: %v\n%s", err, out)
				}
				return
			}

			cfg.Logos = !tt.plainGo
			cfg.BuildContext.ToolTags = slices.DeleteFunc(slices.Clone(cfg.BuildContext.ToolTags), func(tag string) bool { return tag == "logos" })
			if cfg.Logos {
				cfg.BuildContext.ToolTags = append(cfg.BuildContext.ToolTags, "logos")
			}
			cfg.BuildContext.CgoEnabled = false
			ld := modload.NewLoader()
			modload.LoadModFile(ld, t.Context())
			if !ld.MainModules.Contains(modPath) {
				t.Fatal("test module was not loaded")
			}

			// Normal package selection must retain its local error. The census
			// may ignore only a duplicate-stem error with complete file kinds.
			if _, err := cfg.BuildContext.ImportDir("sibling", 0); err == nil || !strings.Contains(err.Error(), tt.importErr) {
				t.Fatalf("selected sibling error = %v, want %q", err, tt.importErr)
			}
			g := &moduleKinds{
				goPkgs:    make(map[string]bool),
				logosPkgs: make(map[string]bool),
				module:    module.Version{Path: modPath},
				carrier:   &Package{PackagePublic: PackagePublic{ImportPath: modPath + "/good"}},
			}
			if tt.selectedGo {
				g.goPkgs[modPath+"/good"] = true
			} else {
				g.logosPkgs[modPath+"/good"] = true
			}
			err := scanModuleKinds(t.Context(), ld, g)
			if tt.scanErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.scanErr) || !strings.Contains(err.Error(), "classifying package "+modPath+"/sibling in module "+modPath+":") {
					t.Fatalf("scanModuleKinds error = %v, want sibling classification error containing %q", err, tt.scanErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("scanModuleKinds rejected a classifiable sibling: %v", err)
			}
			if got := slices.Sorted(maps.Keys(g.goPkgs)); !slices.Equal(got, tt.wantGo) {
				t.Errorf("Go packages = %q, want %q", got, tt.wantGo)
			}
			if got := slices.Sorted(maps.Keys(g.logosPkgs)); !slices.Equal(got, tt.wantLogos) {
				t.Errorf("loGo/s packages = %q, want %q", got, tt.wantLogos)
			}
			reportMixedModule(modPath, g)
			if len(tt.wantGo) != 0 && len(tt.wantLogos) != 0 {
				if g.carrier.Error == nil || !g.carrier.Incomplete || !strings.Contains(g.carrier.Error.Error(), "correctness::mixed_module") {
					t.Fatalf("mixed module error = %v, incomplete = %v; want mixed_module rejection", g.carrier.Error, g.carrier.Incomplete)
				}
			} else if g.carrier.Error != nil || g.carrier.Incomplete {
				t.Fatalf("pure module error = %v, incomplete = %v; want no error", g.carrier.Error, g.carrier.Incomplete)
			}
		})
	}
}

func TestLogosConfigErrorClaimCarriers(t *testing.T) {
	oldLogos := cfg.Logos
	cfg.Logos = true
	t.Cleanup(func() { cfg.Logos = oldLogos })

	const (
		modPath      = "example.com/configclaim"
		priorPos     = "prior.go:1:1"
		priorMsg     = "prior load error"
		configPrefix = "logos.toml:2:9:"
	)

	for _, tt := range []struct {
		name     string
		configAt int
		build    func(root string, mod *modinfo.ModulePublic) ([]*Package, []error)
	}{
		{
			name:     "prior_error_then_ordinary",
			configAt: 1,
			build: func(root string, mod *modinfo.ModulePublic) ([]*Package, []error) {
				priorErr := errors.New(priorMsg)
				pkgs := []*Package{
					{
						ImportPath: modPath + "/p" + strconv.Itoa(0),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(0)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
						Error:      &PackageError{Pos: priorPos, Err: priorErr},
						Incomplete: true,
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(1),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(1)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(2),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(2)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
				}
				return pkgs, []error{priorErr, nil, nil}
			},
		},
		{
			name:     "prior_error_then_nogo",
			configAt: 1,
			build: func(root string, mod *modinfo.ModulePublic) ([]*Package, []error) {
				priorErr := errors.New(priorMsg)
				pkgs := []*Package{
					{
						ImportPath: modPath + "/p" + strconv.Itoa(0),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(0)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
						Error:      &PackageError{Pos: priorPos, Err: priorErr},
						Incomplete: true,
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(1),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(1)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(2),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(2)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
				}
				noGoErr := &NoGoError{Package: pkgs[1]}
				pkgs[1].Error = &PackageError{Err: noGoErr}
				pkgs[1].Incomplete = true
				return pkgs, []error{priorErr, noGoErr, nil}
			},
		},
		{
			name:     "ordinary_eligible_first",
			configAt: 0,
			build: func(root string, mod *modinfo.ModulePublic) ([]*Package, []error) {
				pkgs := []*Package{
					{
						ImportPath: modPath + "/p" + strconv.Itoa(0),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(0)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(1),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(1)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(2),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(2)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
				}
				noGoErr := &NoGoError{Package: pkgs[1]}
				pkgs[1].Error = &PackageError{Err: noGoErr}
				pkgs[1].Incomplete = true
				return pkgs, []error{nil, noGoErr, nil}
			},
		},
		{
			name:     "nogo_eligible_first",
			configAt: 0,
			build: func(root string, mod *modinfo.ModulePublic) ([]*Package, []error) {
				pkgs := []*Package{
					{
						ImportPath: modPath + "/p" + strconv.Itoa(0),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(0)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(1),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(1)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
					{
						ImportPath: modPath + "/p" + strconv.Itoa(2),
						Dir:        filepath.Join(root, "p"+strconv.Itoa(2)),
						Module:     mod,
						GoFiles:    []string{"p.go"},
					},
				}
				noGoErr := &NoGoError{Package: pkgs[0]}
				pkgs[0].Error = &PackageError{Err: noGoErr}
				pkgs[0].Incomplete = true
				return pkgs, []error{noGoErr, nil, nil}
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "logos.toml"), []byte("[build]\narena = yes\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			mod := &modinfo.ModulePublic{Path: modPath, Main: true, Dir: root}
			pkgs, sentinels := tt.build(root, mod)
			for _, p := range pkgs {
				checkLogosConfig(nil, p)
			}
			configCarriers := 0
			for i, p := range pkgs {
				msg := ""
				if p.Error != nil && p.Error.Err != nil {
					msg = p.Error.Err.Error()
				}
				gotConfig := strings.HasPrefix(msg, configPrefix)
				if gotConfig {
					configCarriers++
				}
				if i == tt.configAt {
					if !gotConfig {
						t.Errorf("carrier %d error = %v, want config error at %s", i, p.Error, configPrefix)
					} else if !strings.Contains(msg, `key "arena"`) {
						t.Errorf("carrier %d config error = %q, want key %q", i, msg, "arena")
					}
					if !p.Incomplete {
						t.Errorf("carrier %d Incomplete = false, want true after config error", i)
					}
					continue
				}
				switch sentinels[i].(type) {
				case nil:
					if p.Error != nil {
						t.Errorf("carrier %d error = %v, want nil", i, p.Error)
					}
					if p.Incomplete {
						t.Errorf("carrier %d Incomplete = true, want false", i)
					}
				case *NoGoError:
					if p.Error == nil || p.Error.Err != sentinels[i] {
						t.Errorf("carrier %d error = %v, want preserved NoGoError", i, p.Error)
					}
					if !p.Incomplete {
						t.Errorf("carrier %d Incomplete = false, want true from NoGoError", i)
					}
				default:
					if p.Error == nil || p.Error.Err != sentinels[i] || p.Error.Pos != priorPos || p.Error.Err.Error() != priorMsg {
						t.Errorf("carrier %d error = %+v, want preserved prior load error at %s: %s", i, p.Error, priorPos, priorMsg)
					}
					if !p.Incomplete {
						t.Errorf("carrier %d Incomplete = false, want true from prior error", i)
					}
				}
			}
			if configCarriers != 1 {
				t.Errorf("carriers with config error = %d, want exactly 1", configCarriers)
			}
		})
	}
}
