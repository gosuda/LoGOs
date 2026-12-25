// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/help"
	"cmd/go/internal/logos/bindcmd"
	"cmd/go/internal/logos/conccmd"
	"cmd/go/internal/logos/contextcmd"
	"cmd/go/internal/logos/eject"
	"cmd/go/internal/logos/lintcmd"
	"cmd/go/internal/logos/lsp"
	"cmd/go/internal/logos/next"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/work"
)

func ConfigureCommand(cmd *base.Command) {
	cmd.UsageLine = "logos"
	cmd.Long = "Logos is a tool for managing LoGOs source code."
	dropFmt(cmd)
	for _, sub := range cmd.Commands {
		rebrandUsageLine(sub)
	}
	bindcmd.Register(cmd)
	contextcmd.Register(cmd)
	conccmd.Register(cmd)
	eject.Register(cmd)
	lintcmd.Register(cmd)
	lsp.Register(cmd)
	next.Register(cmd)
	// Name derivation uses words before " [" so lookup and help agree on "explain-cache".
	if rest, ok := strings.CutPrefix(work.CmdExplainCache.UsageLine, "logos explain-cache "); ok && rest != "" && !strings.HasPrefix(rest, "[") {
		work.CmdExplainCache.UsageLine = "logos explain-cache [" + rest + "]"
	}
	cmd.Commands = append(cmd.Commands, work.CmdExplainCache)
	addPedanticFlag(cmd.Lookup("build"))
	addPedanticFlag(cmd.Lookup("lint"))
	addPedanticFlag(cmd.Lookup("list"))
	addPedanticFlag(cmd.Lookup("lsp"))
	addJSONDiagnosticsFlag(cmd.Lookup("build"))
	addJSONDiagnosticsFlag(cmd.Lookup("lint"))
	addJSONDiagnosticsFlag(cmd.Lookup("test"))
	addBuildHelp(cmd.Lookup("build"))
	restateDefaultGOPATH()
}

// restateDefaultGOPATH makes the help texts that state the default GOPATH
// name the default of the logos command, the LoGOs directory in the home
// directory.
func restateDefaultGOPATH() {
	help.HelpGopath.Long = strings.Replace(help.HelpGopath.Long, `to a subdirectory named "go" in the user's home directory
($HOME/go on Unix, %USERPROFILE%\go on Windows),
unless that directory holds a Go distribution.
Run "go env GOPATH"`, `to a subdirectory named "LoGOs" in the user's home directory
($HOME/LoGOs on Unix, %USERPROFILE%\LoGOs on Windows),
unless that directory holds the running toolchain, the rule the go
command applies to $HOME/go.
A direct logos invocation exports its effective GOPATH to its children.
The go command keeps its own default even when it automatically switches
to LoGOs mode. A program that calls logos by name starts a new invocation.
Run "logos env GOPATH"`, 1)
	help.HelpGopath.Long = strings.Replace(help.HelpGopath.Long, "The module cache is stored in the directory specified by\nGOPATH/pkg/mod.", "A checkout at $HOME/LoGOs from an earlier install is the default GOPATH of a new toolchain installed elsewhere: its bin receives the installed commands and its pkg/mod receives the module cache. Move that checkout, or set GOPATH, before you install or clean.\n\nThe module cache is stored in the directory specified by\nGOPATH/pkg/mod.", 1)
	help.HelpEnvironment.Long = strings.Replace(help.HelpEnvironment.Long, "See: 'go help gopath'.", "See: 'logos help gopath'.", 1)
	work.CmdInstall.Long = strings.Replace(work.CmdInstall.Long, "$HOME/go/bin", "$HOME/LoGOs/bin", 1)
}

func addPedanticFlag(cmd *base.Command) {
	if cmd == nil {
		return
	}
	if cmd.Flag.Lookup("pedantic") == nil {
		cmd.Flag.Var(settings.PedanticFlag(&settings.CommandLine), "pedantic", "")
	}
	addHelp(cmd, "-pedantic", "\n\t-pedantic\n\t\tenable pedantic diagnostics (logos builds only).\n")
}

func addJSONDiagnosticsFlag(cmd *base.Command) {
	if cmd == nil {
		return
	}
	if cmd.Flag.Lookup("json-diagnostics") == nil {
		cmd.Flag.BoolVar(&settings.CommandLine.JSON, "json-diagnostics", false, "")
	}
	addHelp(cmd, "-json-diagnostics", "\n\t-json-diagnostics\n\t\tprint each compiler and lint diagnostic as one JSON object\n\t\tper line on stderr (logos builds only).\n")
}

func addBuildHelp(cmd *base.Command) {
	if cmd == nil {
		return
	}
	addHelp(cmd, "-explain-cache", "\n\t-explain-cache file\n\t\twrite cache lookup outcomes and grouped input fingerprints to file.\n\t\tUse a different file for each build, then compare two files with\n\t\t'logos explain-cache old-trace new-trace'. No history is kept by default.\n")
	addHelp(cmd, "-wasm-loader", "\n\t-wasm-loader\n\t\twrite <name>.loader.mjs, the wasm host loader, beside the output of a\n\t\tGOARCH=wasm main package when -o names a file with a .wasm suffix.\n\t\tThe default is true; -wasm-loader=false turns it off.\n")
}

func addHelp(cmd *base.Command, flag, help string) {
	if strings.Contains(cmd.Long, flag) {
		return
	}
	before, after, found := strings.Cut(cmd.Long, "\nSee also:")
	if found {
		cmd.Long = before + help + "\nSee also:" + after
		return
	}
	cmd.Long += help
}

func rebrandUsageLine(cmd *base.Command) {
	if rest, ok := strings.CutPrefix(cmd.UsageLine, "go "); ok {
		cmd.UsageLine = "logos " + rest
	}
	for _, sub := range cmd.Commands {
		rebrandUsageLine(sub)
	}
}

func ProgramName() string {
	if cfg.Logos {
		return "logos"
	}
	return "go"
}
