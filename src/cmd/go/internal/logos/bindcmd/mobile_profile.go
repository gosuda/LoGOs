// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import "fmt"

type mobileProfile string

const (
	mobileProfileNone      mobileProfile = "none"
	mobileProfileApp       mobileProfile = "app"
	mobileProfileExtension mobileProfile = "extension"
)

const (
	mobileAppMaxProcs       = 4
	mobileAppMemLimit       = 256 << 20 // 256 MiB
	mobileExtensionMaxProcs = 2
	mobileExtensionMemLimit = 24 << 20 // 24 MiB Jetsam-safe extension ceiling
)

func parseMobileProfile(raw string) (mobileProfile, error) {
	switch raw {
	case "", string(mobileProfileApp):
		return mobileProfileApp, nil
	case string(mobileProfileExtension):
		return mobileProfileExtension, nil
	case string(mobileProfileNone):
		return mobileProfileNone, nil
	default:
		return "", fmt.Errorf("unsupported -mobile-profile %q; expected none, app, or extension", raw)
	}
}

func (p mobileProfile) limits() (maxProcs int, memLimit int64) {
	switch p {
	case mobileProfileApp:
		return mobileAppMaxProcs, mobileAppMemLimit
	case mobileProfileExtension:
		return mobileExtensionMaxProcs, mobileExtensionMemLimit
	default:
		return 0, 0
	}
}

const goBridgeNativeLogCPreamble = `#cgo android LDFLAGS: -llog
#include <stdint.h>
#include <stdlib.h>
#if defined(__ANDROID__)
#include <android/log.h>
static void _logos_native_log(int level, const char *tag, const char *msg) {
	int prio = ANDROID_LOG_INFO;
	if (level < 0) {
		prio = ANDROID_LOG_DEBUG;
	} else if (level >= 8) {
		prio = ANDROID_LOG_ERROR;
	} else if (level >= 4) {
		prio = ANDROID_LOG_WARN;
	}
	__android_log_write(prio, tag, msg);
}
#elif defined(__APPLE__)
#include <os/log.h>
static void _logos_native_log(int level, const char *tag, const char *msg) {
	(void)tag;
	os_log_type_t kind = OS_LOG_TYPE_INFO;
	if (level < 0) {
		kind = OS_LOG_TYPE_DEBUG;
	} else if (level >= 8) {
		kind = OS_LOG_TYPE_ERROR;
	} else if (level >= 4) {
		kind = OS_LOG_TYPE_DEFAULT;
	}
	os_log_with_type(OS_LOG_DEFAULT, kind, "%{public}s", msg);
}
#else
static void _logos_native_log(int level, const char *tag, const char *msg) {
	(void)level;
	(void)tag;
	(void)msg;
}
#endif`

const goBridgeTrimMemoryRuntime = `
func _logosTrimMemory() []byte {
	runtime.GC()
	debug.FreeOSMemory()
	return []byte{0}
}
`

const goBridgeMobileProfileRuntime = `
var _logosNativeLogHook func(level slog.Level, tag, msg string)

func _logosApplyMobileProfile(maxProcs int, memLimit int64) {
	if maxProcs > 0 && os.Getenv("GOMAXPROCS") == "" {
		if runtime.GOMAXPROCS(0) > maxProcs {
			runtime.GOMAXPROCS(maxProcs)
		}
	}
	if memLimit > 0 && os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(memLimit)
	}
}

func _logosDefaultSlogLevel() slog.Level {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LOGOS_LOG_LEVEL"))) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func _logosInstallDefaultSlog(tag string) {
	if log.Writer() != os.Stderr {
		return
	}
	cleanTag := strings.ReplaceAll(tag, "\x00", "")
	if cleanTag == "" {
		cleanTag = "Go"
	}
	tagZ := make([]byte, len(cleanTag)+1)
	copy(tagZ, cleanTag)
	slog.SetDefault(slog.New(&_logosSlogHandler{
		tag:      cleanTag,
		tagZ:     tagZ,
		minLevel: _logosDefaultSlogLevel(),
	}))
}

type _logosSlogHandler struct {
	tag          string
	tagZ         []byte
	minLevel     slog.Level
	prefix       string
	preformatted string
}

func (h *_logosSlogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.minLevel
}

func (h *_logosSlogHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	if h.preformatted != "" {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(h.preformatted)
	}
	r.Attrs(func(a slog.Attr) bool {
		_logosAppendAttr(&b, h.prefix, a)
		return true
	})
	line := strings.ReplaceAll(b.String(), "\x00", " ")
	if hook := _logosNativeLogHook; hook != nil {
		hook(r.Level, h.tag, line)
		return nil
	}
	msgZ := make([]byte, len(line)+1)
	copy(msgZ, line)
	C._logos_native_log(
		C.int(r.Level),
		(*C.char)(unsafe.Pointer(unsafe.SliceData(h.tagZ))),
		(*C.char)(unsafe.Pointer(unsafe.SliceData(msgZ))),
	)
	return nil
}

func (h *_logosSlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	var b strings.Builder
	b.WriteString(h.preformatted)
	for _, a := range attrs {
		_logosAppendAttr(&b, h.prefix, a)
	}
	if b.Len() == len(h.preformatted) {
		return h
	}
	next := *h
	next.preformatted = strings.TrimPrefix(b.String(), " ")
	return &next
}

func (h *_logosSlogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.prefix = h.prefix + name + "."
	return &next
}

func _logosAppendAttr(b *strings.Builder, prefix string, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	if a.Value.Kind() == slog.KindGroup {
		attrs := a.Value.Group()
		if len(attrs) == 0 {
			return
		}
		groupPrefix := prefix
		if a.Key != "" {
			groupPrefix += a.Key + "."
		}
		for _, sub := range attrs {
			_logosAppendAttr(b, groupPrefix, sub)
		}
		return
	}
	key := prefix + a.Key
	if key == "" {
		return
	}
	if b.Len() > 0 {
		b.WriteByte(' ')
	}
	b.WriteString(_logosFormatSlogToken(key))
	b.WriteByte('=')
	b.WriteString(_logosFormatSlogValue(a.Value))
}

func _logosFormatSlogValue(v slog.Value) string {
	switch v.Kind() {
	case slog.KindTime:
		return _logosFormatSlogToken(v.Time().Format(time.RFC3339Nano))
	case slog.KindInt64:
		return strconv.FormatInt(v.Int64(), 10)
	case slog.KindUint64:
		return strconv.FormatUint(v.Uint64(), 10)
	case slog.KindFloat64:
		return strconv.FormatFloat(v.Float64(), 'g', -1, 64)
	case slog.KindBool:
		return strconv.FormatBool(v.Bool())
	default:
		return _logosFormatSlogToken(v.String())
	}
}

func _logosFormatSlogToken(s string) string {
	if s == "" {
		return "\"\""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c == '"' || c == '=' || c == '\\' || c == 0x7f {
			return strconv.Quote(s)
		}
	}
	return s
}
`
