// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package eject

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"cmd/go/internal/base"
)

// publishInTargetRename moves one top-level staged entry into a pre-existing
// writable destination when the destination's parent directory is not writable.
// Tests replace it to inject mid-publish faults.
var publishInTargetRename = os.Rename

// An export assembles its complete output in a private tree under the
// private root mkdirEjectStaging created beside (or, when the parent
// directory is unwritable, inside) the destination, formats it there, and
// only then publishes it into place. A failure anywhere before or during
// publication leaves the destination untouched, so the same command
// retries at once with no cleanup.
type ejectPublication struct {
	out, requestedOut, logical, physical, private, tree string
	target, install, staged                             string
	original, owner, parent                             os.FileInfo
	parentPath                                          string
	inTarget                                            bool
}

// publishing is the publication being assembled, or nil outside assembly.
// Diagnostics map the private tree back to the destination while it is set.
var publishing *ejectPublication

// ejectPlacement resolves one destination to the paths its publication
// manages. abs is the lexical absolute destination; target is the final
// destination, resolved through symlinks when it already exists; install
// is the first component the rename creates (the destination itself when
// it exists); parent is that component's existing directory and parentDir
// its resolved form; suffix is the part of target below install, which
// the staged tree mirrors so one rename publishes the whole destination.
type ejectPlacement struct {
	abs, target, install string
	parentPath           string
	parentDir            string
	suffix               string
	parent               os.FileInfo
}

// ejectPlacementFor resolves out, whose entry state checkEjectOut
// recorded in original (nil when the destination did not exist).
func ejectPlacementFor(out string, original os.FileInfo) ejectPlacement {
	abs, err := filepath.Abs(out)
	if err != nil {
		base.Fatalf("logos eject: %s: %v", out, err)
	}
	place := ejectPlacement{abs: abs, target: abs}
	if original != nil {
		place.target = resolveEjectPath(abs)
	}
	// Stage missing ancestors too: one rename publishes the first absent
	// component, and no new parent is visible during the source walk.
	place.install = place.target
	parent := filepath.Dir(place.install)
	for {
		place.parent, err = os.Stat(parent)
		if err == nil {
			break
		} else if original != nil || !os.IsNotExist(err) || filepath.Dir(parent) == parent {
			base.Fatalf("logos eject: %s: %v", out, err)
		}
		place.install = parent
		parent = filepath.Dir(parent)
	}
	place.parentPath = parent
	place.parentDir, err = filepath.EvalSymlinks(parent)
	if err != nil {
		base.Fatalf("logos eject: %s: %v", out, err)
	}
	place.suffix = strings.TrimPrefix(place.target, place.install)
	place.install = filepath.Join(place.parentDir, filepath.Base(place.install))
	place.target = place.install + place.suffix
	return place
}

func resolveEjectPath(path string) string {
	for range 40 {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		volume := filepath.VolumeName(path)
		parts := strings.Split(path[len(volume):], string(filepath.Separator))
		cur := volume + string(filepath.Separator)
		changed := false
		for i, part := range parts {
			if part == "" {
				continue
			}
			cur = filepath.Join(cur, part)
			fi, err := os.Lstat(cur)
			if err != nil {
				break
			}
			if runtime.GOOS != "windows" || fi.Mode()&os.ModeIrregular == 0 {
				continue
			}
			target, err := os.Readlink(cur)
			if err != nil {
				break
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(cur), target)
			}
			path = filepath.Join(target, filepath.Join(parts[i+1:]...))
			changed = true
			break
		}
		if !changed {
			return path
		}
	}
	return path
}

// beginPublication opens the private tree the running export assembles
// under private, the root mkdirEjectStaging created beside (or inside) the
// destination. It rechecks the destination and requires the private root
// to still sit in the directory that receives the publication, so an ancestor
// created or retargeted while the export ran is refused, never adopted.
func beginPublication(out, requestedOut string, original os.FileInfo, private string) *ejectPublication {
	logical, err := filepath.Abs(requestedOut)
	if err != nil {
		base.Fatalf("logos eject: %s: %v", requestedOut, err)
	}
	physical, err := filepath.Abs(out)
	if err != nil {
		base.Fatalf("logos eject: %s: %v", out, err)
	}
	resolvedLogical, err := physicalPath(logical)
	if err != nil || resolvedLogical != physical {
		logical = physical
	}
	owner, err := os.Lstat(private)
	if err != nil {
		base.Fatalf("logos eject: %s: %v", out, err)
	}
	p := &ejectPublication{
		out:          filepath.Clean(requestedOut),
		requestedOut: requestedOut,
		logical:      logical,
		physical:     physical,
		original:     original,
		private:      private,
		owner:        owner,
	}
	p.recheck()
	place := ejectPlacementFor(out, original)
	p.target, p.install = place.target, place.install
	p.parent, p.parentPath = place.parent, place.parentPath
	switch filepath.Dir(private) {
	case place.parentDir:
	case place.target:
		if original == nil {
			base.Fatalf("logos eject: %s: destination parent changed", out)
		}
		p.inTarget = true
	default:
		base.Fatalf("logos eject: %s: destination parent changed", out)
	}
	p.staged = filepath.Join(private, "tree")
	p.tree = p.staged + place.suffix
	publishing = p
	return p
}

func (p *ejectPublication) recheck() {
	physical, err := physicalPath(p.requestedOut)
	if err != nil {
		base.Fatalf("logos eject: %s: %v", p.out, err)
	}
	if physical != p.physical {
		base.Fatalf("logos eject: %s: destination parent changed", p.out)
	}
	current := checkEjectOutAllowingPrivate(p.requestedOut, p.private, p.owner)
	if current == nil && p.original == nil {
		return
	}
	if current == nil || p.original == nil || !os.SameFile(current, p.original) {
		base.Fatalf("logos eject: %s: destination changed", p.out)
	}
}

func (p *ejectPublication) publish() {
	if fi, err := os.Lstat(p.private); err != nil || !os.SameFile(fi, p.owner) {
		base.Fatalf("logos eject: %s: staging directory changed", p.out)
	}
	if fi, err := os.Stat(p.parentPath); err != nil || !os.SameFile(fi, p.parent) {
		base.Fatalf("logos eject: %s: destination parent changed", p.out)
	}
	for dir := p.tree; dir != p.private; dir = filepath.Dir(dir) {
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
			base.Fatalf("logos eject: %s: staged output is not a directory", p.out)
		}
	}
	if p.inTarget {
		p.recheck()
		if fi, err := os.Lstat(p.target); err != nil || !os.SameFile(fi, p.original) {
			base.Fatalf("logos eject: %s: destination changed", p.out)
		}
		p.publishInTarget()
		return
	}
	if p.original != nil {
		if err := os.Chmod(p.tree, p.original.Mode().Perm()); err != nil {
			base.Fatalf("logos eject: %s: %v", p.out, ejectDiagnostic(err.Error()))
		}
	}
	p.recheck()
	if p.original != nil {
		fi, err := os.Lstat(p.target)
		if err != nil || !os.SameFile(fi, p.original) {
			base.Fatalf("logos eject: %s: destination changed", p.out)
		}
		if err := os.Remove(p.target); err != nil {
			base.Fatalf("logos eject: %s: %v", p.out, err)
		}
	}
	if p.install != p.target {
		if _, err := os.Lstat(p.install); err == nil {
			base.Fatalf("logos eject: %s: destination parent changed", p.out)
		} else if !os.IsNotExist(err) {
			base.Fatalf("logos eject: %s: %v", p.out, err)
		}
	}
	if err := os.Rename(p.staged, p.install); err != nil {
		if p.original != nil {
			if restore := os.Mkdir(p.target, p.original.Mode().Perm()); restore != nil && !os.IsExist(restore) {
				base.Errorf("logos eject: %s: restore empty directory: %v", p.out, restore)
			}
		}
		base.Fatalf("logos eject: %s: publish: %v", p.out, ejectDiagnostic(err.Error()))
	}
}

func (p *ejectPublication) publishInTarget() {
	entries, err := os.ReadDir(p.tree)
	if err != nil {
		base.Fatalf("logos eject: %s: publish: %v", p.out, ejectDiagnostic(err.Error()))
	}
	privateBase := filepath.Base(p.private)
	moved := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == privateBase {
			_ = os.RemoveAll(p.private)
			base.Fatalf("logos eject: %s: publish: entry %q collides with staging directory", p.out, name)
		}
		src := filepath.Join(p.tree, name)
		dst := filepath.Join(p.target, name)
		if err := publishInTargetRename(src, dst); err != nil {
			for i := len(moved) - 1; i >= 0; i-- {
				if rmErr := os.RemoveAll(moved[i]); rmErr != nil {
					base.Errorf("logos eject: %s: rollback: %v", p.out, ejectDiagnostic(rmErr.Error()))
				}
			}
			_ = os.RemoveAll(p.private)
			base.Fatalf("logos eject: %s: publish: %v", p.out, ejectDiagnostic(err.Error()))
		}
		moved = append(moved, dst)
	}
	if err := os.RemoveAll(p.private); err != nil {
		base.Fatalf("logos eject: %s: cleanup: %v", p.out, ejectDiagnostic(err.Error()))
	}
}

func ejectDiagnostic(text string) string {
	if publishing == nil {
		return text
	}
	if filepath.Separator == '\\' {
		text = strings.ReplaceAll(text, strings.ReplaceAll(publishing.tree, "\\", "\\\\"), strings.ReplaceAll(publishing.out, "\\", "\\\\"))
	}
	text = strings.ReplaceAll(text, publishing.tree, publishing.out)
	return strings.ReplaceAll(text, publishing.staged, publishing.install)
}

func publishedPath(path string) string {
	if publishing != nil {
		if path == publishing.tree {
			return publishing.logical
		}
		if suffix, ok := strings.CutPrefix(path, publishing.tree+string(filepath.Separator)); ok {
			return filepath.Join(publishing.logical, suffix)
		}
	}
	return path
}
