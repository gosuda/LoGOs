// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/modload"
	"cmd/internal/buildid"
	"cmd/internal/objabi"

	"golang.org/x/mod/module"
)

const explainCacheVersion = "logos-explain-cache/1"

type explainOutcome string

const (
	outcomeBypass     explainOutcome = "bypass"
	outcomeInstalled  explainOutcome = "installed"
	outcomeLinkHit    explainOutcome = "link-hit"
	outcomeTestHit    explainOutcome = "test-hit"
	outcomeHit        explainOutcome = "hit"
	outcomeAbsent     explainOutcome = "absent"
	outcomeMissing    explainOutcome = "missing"
	outcomeIncomplete explainOutcome = "incomplete"
	outcomeInvalidID  explainOutcome = "invalid-id"
)

var explainOutcomeNames = []explainOutcome{
	outcomeBypass, outcomeInstalled, outcomeLinkHit, outcomeTestHit,
	outcomeHit, outcomeAbsent, outcomeMissing, outcomeIncomplete, outcomeInvalidID,
}

var explainGroups = []string{"policy", "toolchain", "flags", "paths", "sources", "deps", "stamps"}

type explainRecord struct {
	Key       string            `json:"key"`
	Action    string            `json:"action"`
	Outcome   explainOutcome    `json:"outcome"`
	Auxiliary bool              `json:"auxiliary,omitzero"`
	Groups    map[string]string `json:"groups"`
}

type explainTrace struct {
	Version string          `json:"version"`
	Records []explainRecord `json:"records"`
}

var explainState struct {
	sync.Mutex
	file    string
	loader  *modload.Loader
	inputs  map[cache.ActionID]map[string]string
	records map[string]explainRecord
}

func explainEnabled() bool { return explainState.file != "" }

type explainFlag struct{}

func (explainFlag) String() string { return explainState.file }

func (explainFlag) Set(v string) error {
	if v == "" {
		return fmt.Errorf("trace file name is empty")
	}
	if !explainEnabled() {
		base.AtExit(explainFlush)
	}
	explainState.file = v
	return nil
}

type explainGroupsHash map[string]hash.Hash

func newExplainGroups() explainGroupsHash {
	g := make(explainGroupsHash, len(explainGroups))
	for _, name := range explainGroups {
		g[name] = sha256.New()
	}
	io.WriteString(g["toolchain"], objabi.StripExperiment(runtime.Version()))
	return g
}

func (g explainGroupsHash) digests() map[string]string {
	out := make(map[string]string, len(g))
	for name, h := range g {
		out[name] = hex.EncodeToString(h.Sum(nil))
	}
	return out
}

type actionHash struct {
	raw    *cache.Hash
	groups explainGroupsHash
}

func newActionHash(name string) actionHash {
	h := actionHash{raw: cache.NewHash(name)}
	if explainEnabled() {
		h.groups = newExplainGroups()
	}
	return h
}

func (h actionHash) group(name string) io.Writer {
	if h.groups == nil {
		return h.raw
	}
	return io.MultiWriter(h.raw, h.groups[name])
}

func (h actionHash) recordTool(name, id string) {
	if h.groups != nil {
		fmt.Fprintf(h.groups["toolchain"], "%s %q\n", name, id)
	}
}

func (h actionHash) sum() cache.ActionID {
	id := h.raw.Sum()
	if h.groups != nil {
		digests := h.groups.digests()
		explainState.Lock()
		if explainState.inputs == nil {
			explainState.inputs = make(map[cache.ActionID]map[string]string)
		}
		explainState.inputs[id] = digests
		explainState.Unlock()
	}
	return id
}

type explainCacheLookup struct {
	cache.Cache
	indexed bool
}

func (c *explainCacheLookup) Get(id cache.ActionID) (cache.Entry, error) {
	e, err := c.Cache.Get(id)
	c.indexed = err == nil
	return e, err
}

func explainLookup(c cache.Cache, id cache.ActionID) (string, explainOutcome, error) {
	lookup := &explainCacheLookup{Cache: c}
	file, _, err := cache.GetFile(lookup, id)
	switch {
	case err == nil:
		return file, outcomeHit, nil
	case errors.Is(err, cache.ErrVerifyMode):
		return "", outcomeBypass, err
	case !lookup.indexed:
		return "", outcomeAbsent, err
	case errors.Is(err, os.ErrNotExist):
		return "", outcomeMissing, err
	default:
		return "", outcomeIncomplete, err
	}
}

func explainImportPath(s string) bool {
	return !strings.HasPrefix(s, "_/") && module.CheckImportPath(s) == nil
}

func explainNamedFiles(dir string) string {
	dir = filepath.Clean(dir)
	name := "local\x00" + dir
	ld := explainState.loader
	if ld == nil || ld.MainModules == nil {
		return name
	}
	var root string
	for _, m := range ld.MainModules.Versions() {
		base := ld.MainModules.ModRoot(m)
		if len(base) <= len(root) {
			continue
		}
		if rel, err := filepath.Rel(base, dir); err == nil && filepath.IsLocal(rel) {
			root = base
			name = "module\x00" + m.Path + "\x00" + filepath.ToSlash(rel)
		}
	}
	return name
}

func explainKey(a *Action) string {
	mode := a.Mode
	var name string
	switch mode {
	case "preprocess PGO profile":
		mode = "pgo"
		name = a.Actor.(*pgoActor).input
	case "go build -buildmode=shared":
		mode = "link-shared"
		name = filepath.Base(a.Target)
	default:
		if p := a.Package; p.Internal.CmdlineFiles {
			name = explainNamedFiles(p.Dir) + "\x00" + p.Desc()
			break
		}
		name = a.Package.Desc()
		if explainImportPath(name) {
			return mode + " " + name
		}
	}
	return fmt.Sprintf("%s #%x", mode, sha256.Sum256([]byte(name)))
}

func (b *Builder) explainRecordAction(a *Action, key string, outcome explainOutcome) {
	var groups map[string]string
	if p, ok := a.Actor.(*pgoActor); ok {
		g := newExplainGroups()
		fmt.Fprintf(g["toolchain"], "preprofile %s\n", b.toolID("preprofile"))
		fmt.Fprintf(g["sources"], "input %q\n", b.fileHash(p.input))
		groups = g.digests()
	}
	explainState.Lock()
	defer explainState.Unlock()
	if groups == nil {
		groups = explainState.inputs[a.actionID]
	}
	if explainState.records == nil {
		explainState.records = make(map[string]explainRecord)
	}
	explainState.records[key] = explainRecord{
		Key:     key,
		Action:  buildid.HashToString(a.actionID),
		Outcome: outcome,
		Groups:  groups,
	}
}

func explainAuxiliary(a *Action) {
	key := explainKey(a)
	explainState.Lock()
	defer explainState.Unlock()
	r := explainState.records[key]
	r.Auxiliary = true
	explainState.records[key] = r
}

func explainCheckTargets(actions []*Action) {
	file := explainState.file
	info, err := os.Lstat(file)
	if err == nil {
		if !info.Mode().IsRegular() {
			explainState.file = ""
			base.Fatalf("logos: refusing to overwrite cache explain destination")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		explainState.file = ""
		base.Fatalf("logos: cannot inspect cache explain destination")
	}
	parent, _ := os.Stat(filepath.Dir(file))
	for _, a := range actions {
		if a.Target == "" {
			continue
		}
		if info != nil {
			if target, err := os.Stat(a.Target); err == nil && os.SameFile(info, target) {
				explainState.file = ""
				base.Fatalf("logos: cache explain destination conflicts with build output")
			}
		}
		if filepath.Base(file) == filepath.Base(a.Target) {
			dir, _ := os.Stat(filepath.Dir(a.Target))
			if filepath.Clean(file) == filepath.Clean(a.Target) || os.SameFile(parent, dir) {
				explainState.file = ""
				base.Fatalf("logos: cache explain destination conflicts with build output")
			}
		}
	}
}

func writeExplainTrace(file string, data []byte) error {
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return errors.Join(err, f.Close())
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return os.ErrExist
	}
	if _, err := readExplainTrace(file); err != nil {
		return err
	}
	if info.Mode().Perm()&0222 == 0 {
		return os.ErrPermission
	}
	old, err := os.OpenFile(file, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	opened, err := old.Stat()
	if err = errors.Join(err, old.Close()); err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return os.ErrExist
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".explain-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		current, statErr := os.Lstat(file)
		if statErr != nil || !os.SameFile(info, current) {
			err = os.ErrExist
		} else {
			err = os.Rename(f.Name(), file)
		}
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func explainFlush() {
	if !explainEnabled() {
		return
	}
	explainState.Lock()
	t := explainTrace{Version: explainCacheVersion, Records: make([]explainRecord, 0, len(explainState.records))}
	for _, r := range explainState.records {
		t.Records = append(t.Records, r)
	}
	explainState.Unlock()
	slices.SortFunc(t.Records, func(x, y explainRecord) int { return strings.Compare(x.Key, y.Key) })
	data, err := json.MarshalIndent(t, "", "\t")
	if err == nil {
		err = writeExplainTrace(explainState.file, append(data, '\n'))
	}
	if err != nil {
		base.Errorf("logos: cannot write cache explain trace")
	}
}

func explainValidDigest(s string) bool {
	var digest [sha256.Size]byte
	if len(s) != 2*len(digest) {
		return false
	}
	_, err := hex.Decode(digest[:], []byte(s))
	return err == nil
}

func explainValidKey(key string) bool {
	mode, name, ok := strings.Cut(key, " ")
	if !ok {
		return false
	}
	switch mode {
	case "build", "link":
		if explainImportPath(name) {
			return true
		}
	case "pgo", "link-shared":
	default:
		return false
	}
	return strings.HasPrefix(name, "#") && explainValidDigest(name[1:])
}

func (r explainRecord) validFingerprints() bool {
	if len(r.Action) != len(buildid.HashToString(cache.ActionID{})) || strings.ContainsAny(r.Action, "\r\n") {
		return false
	}
	if _, err := base64.RawURLEncoding.DecodeString(r.Action); err != nil {
		return false
	}
	if len(r.Groups) != len(explainGroups) {
		return false
	}
	for _, name := range explainGroups {
		if !explainValidDigest(r.Groups[name]) {
			return false
		}
	}
	return true
}

func readExplainTrace(file string) (explainTrace, error) {
	var t explainTrace
	data, err := os.ReadFile(file)
	if err != nil {
		return t, fmt.Errorf("cannot read cache explain trace")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&t) != nil || dec.Decode(new(any)) != io.EOF || t.Records == nil {
		return explainTrace{}, fmt.Errorf("malformed cache explain trace")
	}
	if t.Version != explainCacheVersion {
		return explainTrace{}, fmt.Errorf("unsupported trace version")
	}
	seen := make(map[string]bool, len(t.Records))
	for i, r := range t.Records {
		if !explainValidKey(r.Key) || seen[r.Key] || !slices.Contains(explainOutcomeNames, r.Outcome) {
			return explainTrace{}, fmt.Errorf("invalid cache explain record %d", i+1)
		}
		seen[r.Key] = true
		if !r.validFingerprints() {
			return explainTrace{}, fmt.Errorf("record %d: malformed fingerprint", i+1)
		}
	}
	return t, nil
}

func (r explainRecord) observed() string {
	if r.Auxiliary {
		return string(r.Outcome) + "+auxiliary"
	}
	return string(r.Outcome)
}

func explainCompare(old, cur explainTrace) []string {
	prior := make(map[string]explainRecord, len(old.Records))
	for _, r := range old.Records {
		prior[r.Key] = r
	}
	var lines []string
	for _, r := range cur.Records {
		p, ok := prior[r.Key]
		delete(prior, r.Key)
		switch {
		case !ok:
			lines = append(lines, fmt.Sprintf("%s: no prior action; observed %s", r.Key, r.observed()))
		case p.Action != r.Action:
			lines = append(lines, fmt.Sprintf("%s: action changed; %s; observed %s", r.Key, explainFirstGroup(p, r), r.observed()))
		case p.observed() != r.observed():
			lines = append(lines, fmt.Sprintf("%s: same action; outcome %s -> %s", r.Key, p.observed(), r.observed()))
		default:
			lines = append(lines, fmt.Sprintf("%s: unchanged (%s)", r.Key, r.observed()))
		}
	}
	for _, r := range old.Records {
		if _, ok := prior[r.Key]; ok {
			lines = append(lines, fmt.Sprintf("%s: absent from new trace", r.Key))
		}
	}
	return lines
}

func explainFirstGroup(old, cur explainRecord) string {
	for _, g := range explainGroups {
		if old.Groups[g] != cur.Groups[g] {
			return "first changed group " + g
		}
	}
	return "no recorded group changed"
}

func logosAddExplainFlag(cmd *base.Command) {
	if !cfg.Logos {
		return
	}
	cmd.Flag.Var(explainFlag{}, "explain-cache", "")
}

// CmdExplainCache implements "logos explain-cache old-trace new-trace".
var CmdExplainCache = &base.Command{
	UsageLine: "logos explain-cache old-trace new-trace",
	Short:     "compare two local cache explain traces",
	Long: `
Explain-cache compares two traces that a LoGOs build wrote with
-explain-cache, and prints one line per action. A trace holds action IDs,
package names, outcome names and digests of grouped inputs. It holds no
file contents, environment values, flag values or absolute paths. The
command reads only the two files it is given and writes nothing.
`,
	Run: runExplainCache,
}

func runExplainCache(ctx context.Context, cmd *base.Command, args []string) {
	if len(args) != 2 {
		base.Fatalf("usage: logos explain-cache old-trace new-trace")
	}
	old, err := readExplainTrace(args[0])
	if err != nil {
		base.Fatal(err)
	}
	cur, err := readExplainTrace(args[1])
	if err != nil {
		base.Fatal(err)
	}
	for _, line := range explainCompare(old, cur) {
		fmt.Println(line)
	}
}
