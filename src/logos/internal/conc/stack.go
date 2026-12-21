// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package conc

import (
	"iter"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
)

// maxStackDump bounds the text of one dump of all goroutines, and with
// it the time for which the dump stops the program. A goroutine that
// the bounded dump does not hold gives a finding without its frame.
const maxStackDump = 8 << 20

// toolchainSources is the directory prefix of the source files of the
// toolchain, as this binary records them. It is empty when the binary
// records no directory, as in a -trimpath build; the monitor then
// uses the executable's recorded module or package path instead. It
// is set once at initialization and never reassigned. The background
// leak goroutine reads the production classifier concurrently, so tests
// must not replace it; they build an explicit sourceClassifier value
// instead.
var toolchainSources = func() string {
	const self = "logos/internal/conc/stack.go"
	_, file, _, _ := runtime.Caller(0)
	root, found := strings.CutSuffix(file, self)
	if !found {
		return ""
	}
	return root
}()

type trimmedSources struct {
	main, pkg string
	// nested holds the file prefixes of nested dependencies in the
	// form this binary records them, each ending in "/".
	nested []string
}

// sourceClassifier decides whether a file in a stack trace was written
// by the user. A sourceClassifier is immutable after construction, so
// it can be shared safely; productionClassifier is the immutable
// instance retained as the default.
type sourceClassifier struct {
	prefix  string
	sources trimmedSources
}

func (c sourceClassifier) written(file string) bool {
	if c.prefix != "" {
		return !strings.HasPrefix(file, c.prefix)
	}
	return c.sources.owns(file)
}

var productionClassifier = sync.OnceValue(func() sourceClassifier {
	info, _ := debug.ReadBuildInfo()
	return sourceClassifier{prefix: toolchainSources, sources: sourcesOfBuildInfo(info)}
})

func sourcesOfBuildInfo(info *debug.BuildInfo) trimmedSources {
	s := trimmedSources{main: moduleOfBuildInfo(info)}
	if info != nil {
		s.pkg = strings.TrimSuffix(info.Path, ".test")
	}
	if s.main != "" {
		for _, dep := range info.Deps {
			if dep == nil {
				continue
			}
			eff := dep
			if dep.Replace != nil {
				eff = dep.Replace
			}
			if strings.HasPrefix(dep.Path, s.main+"/") || strings.HasPrefix(eff.Path, s.main+"/") {
				if len(eff.Version) >= 2 && eff.Version[0] == 'v' && '0' <= eff.Version[1] && eff.Version[1] <= '9' {
					s.nested = append(s.nested, eff.Path+"@"+eff.Version+"/")
				} else {
					if dep.Path != "" {
						s.nested = append(s.nested, dep.Path+"/")
					}
					if eff.Path != dep.Path && eff.Path != "" {
						s.nested = append(s.nested, eff.Path+"/")
					}
				}
			}
		}
	}
	return s
}

// moduleOfBuildInfo returns the main module path recorded in info.
// The main module's path is authoritative. The path of the main
// package is a fallback only for a test binary, whose path carries
// a ".test" suffix; without that suffix it identifies no module.
func moduleOfBuildInfo(info *debug.BuildInfo) string {
	if info == nil {
		return ""
	}
	if info.Main.Path != "" {
		return info.Main.Path
	}
	if strings.HasSuffix(info.Path, ".test") {
		return strings.TrimSuffix(info.Path, ".test")
	}
	return ""
}

func inModule(file, module string) bool {
	if module == "" {
		return false
	}
	rest, ok := strings.CutPrefix(file, module)
	if !ok {
		return false
	}
	if encoded, versioned := strings.CutPrefix(rest, "@"); versioned {
		version, name, found := strings.Cut(encoded, "/")
		return found && len(version) >= 2 && version[0] == 'v' &&
			'0' <= version[1] && version[1] <= '9' && name != "" && !strings.Contains(version, "@")
	}
	return len(rest) > 1 && rest[0] == '/'
}

// Nested dependencies can have either local or versioned source paths.
func (s trimmedSources) owns(file string) bool {
	// Without module metadata the executable identifies only its own package, not subpackages or dependencies.
	if s.main == "" {
		i := strings.LastIndexByte(file, '/')
		return i > 0 && i+1 < len(file) && file[:i] == s.pkg
	}
	if !inModule(file, s.main) {
		return false
	}
	for _, prefix := range s.nested {
		if strings.HasPrefix(file, prefix) {
			return false
		}
	}
	return true
}

// outsideToolchain reports whether the user wrote file. It uses the
// immutable production classifier, retained as the default classifier.
// With a recorded toolchainSources prefix, it is a file outside that
// prefix. A trimmed build records no such prefix, so a file counts
// only when it is under the main module or, without module metadata,
// directly in the main package.
func outsideToolchain(file string) bool {
	return productionClassifier().written(file)
}

// goroutineStack is the text of one goroutine in a dump of the runtime.
type goroutineStack struct {
	id uint64
	// state is the wait state without the wait time, as "chan receive".
	state string
	// frames holds two lines per frame, innermost first: the function,
	// then a tab and the position. The frame that started the goroutine
	// is not part of it.
	frames string
}

func allStacks() string {
	for size := 1 << 16; ; size *= 2 {
		buf := make([]byte, size)
		if n := runtime.Stack(buf, true); n < size || size >= maxStackDump {
			return string(buf[:n])
		}
	}
}

// stacksOf reads a dump of all goroutines, in the form of runtime.Stack.
func stacksOf(dump string) iter.Seq[goroutineStack] {
	return func(yield func(goroutineStack) bool) {
		for block := range strings.SplitSeq(dump, "\n\n") {
			head, body, _ := strings.Cut(block, "\n")
			number, isGoroutine := strings.CutPrefix(head, "goroutine ")
			if !isGoroutine {
				continue
			}
			number, rest, _ := strings.Cut(number, " ")
			id, err := strconv.ParseUint(number, 10, 64)
			if err != nil {
				continue
			}
			_, state, _ := strings.Cut(rest, "[")
			state, _, _ = strings.Cut(state, "]")
			state, _, _ = strings.Cut(state, ",")
			frames, _, _ := strings.Cut(body, "\ncreated by ")
			if !yield(goroutineStack{id: id, state: state, frames: frames}) {
				return
			}
		}
	}
}

// innermost returns the innermost frame of the goroutine whose file the
// user wrote.
func (s goroutineStack) innermost(written func(file string) bool) (position, bool) {
	for line := range strings.SplitSeq(s.frames, "\n") {
		file, isPosition := strings.CutPrefix(line, "\t")
		if !isPosition {
			continue
		}
		file, _, _ = strings.Cut(file, " +0x")
		colon := strings.LastIndexByte(file, ':')
		if colon < 0 || !written(file[:colon]) {
			continue
		}
		number, err := strconv.Atoi(file[colon+1:])
		if err != nil {
			continue
		}
		return position{file: file[:colon], line: number}, true
	}
	return position{}, false
}
