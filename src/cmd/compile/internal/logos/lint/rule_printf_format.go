// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"fmt"
	"go/constant"
	"strconv"
	"strings"
	"unicode/utf8"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// printfFormat checks constant formats in .lgo source. It checks argument
// counts, indexes, and %w outside fmt.Errorf. It reports an unknown verb
// only for a predeclared basic operand or an untyped constant.
// If ejection emits the call, the go vet printf check in this GOROOT must
// also report it. The rule may be silent on other printf defects.
var printfFormat = Rule{
	ID:    "slop::printf_format",
	Group: Slop,
	Check: checkPrintfFormat,
}

var printfFormatFuncs = map[string]int{
	"fmt.Printf":  0,
	"fmt.Sprintf": 0,
	"fmt.Errorf":  0,
	"fmt.Fprintf": 1,
	"fmt.Appendf": 1,

	"log.Printf": 0,
	"log.Fatalf": 0,
	"log.Panicf": 0,

	"(*log.Logger).Printf": 0,
	"(*log.Logger).Fatalf": 0,
	"(*log.Logger).Panicf": 0,
}

type printfCheck struct {
	pass     *Pass
	findings map[syntax.Pos]Diagnostic
}

func checkPrintfFormat(pass *Pass) {
	if pass.Info == nil {
		return
	}
	c := printfCheck{pass: pass}
	for _, file := range pass.Files {
		c.visit(file, file, pass.Info)
	}
	if len(pass.Info.LogosCtInst) != 0 {
		files := make(map[*syntax.PosBase]*syntax.File, len(pass.Files))
		for _, file := range pass.Files {
			files[file.Pos().FileBase()] = file
		}
		for _, inst := range pass.Info.LogosCtInst {
			if file := files[inst.Decl.Pos().FileBase()]; file != nil {
				c.visit(file, inst.Decl.Body, inst.Info)
			}
		}
	}
	for _, d := range c.findings {
		pass.Report(d)
	}
}

func (c *printfCheck) visit(file *syntax.File, root syntax.Node, info *types2.Info) {
	syntax.Inspect(root, func(n syntax.Node) bool {
		if stmt, ok := n.(syntax.Stmt); ok && info.LogosConstIfDead[stmt] {
			return false
		}
		if captured := printfCapturedCall(n); captured != nil {
			c.visitCallOperands(file, captured, info)
			return false
		}
		switch n := n.(type) {
		case *syntax.ConstForStmt:
			if loop := info.LogosConstFor[n]; loop != nil {
				for _, iteration := range loop.Iterations {
					if iteration != nil {
						c.visit(file, n.Body, iteration)
					}
				}
			}
			return false
		case *syntax.CallExpr:
			c.record(file, n, info)
		}
		return true
	})
}

func printfCapturedCall(n syntax.Node) syntax.Expr {
	switch n := n.(type) {
	case *syntax.CallStmt:
		if n.Tok == syntax.Go {
			return n.Call
		}
	case *syntax.ErrdeferStmt:
		return n.Call
	case *syntax.ScopeDeferStmt:
		return n.Call
	}
	return nil
}

func (c *printfCheck) visitCallOperands(file *syntax.File, expr syntax.Expr, info *types2.Info) {
	expr = syntax.Unparen(expr)
	if attempt, ok := expr.(*syntax.TryExpr); ok {
		expr = syntax.Unparen(attempt.X)
	}
	if call, ok := expr.(*syntax.CallExpr); ok {
		c.visit(file, call.Fun, info)
		for _, arg := range call.ArgList {
			c.visit(file, arg, info)
		}
	}
}

func (c *printfCheck) record(file *syntax.File, call *syntax.CallExpr, info *types2.Info) {
	msg := printfCallMisuse(info, call)
	if msg == "" {
		return
	}
	pos := syntax.StartPos(call)
	if prev, ok := c.findings[pos]; ok && msg >= prev.Message {
		return
	}
	if c.findings == nil {
		c.findings = make(map[syntax.Pos]Diagnostic)
	}
	c.findings[pos] = Diagnostic{Pos: pos, End: c.pass.CallEnd(file, call), Message: msg}
}

func printfCallee(info *types2.Info, fun syntax.Expr) (*types2.Func, bool) {
	var id *syntax.Name
	var selection *types2.Selection
	switch fun := syntax.Unparen(fun).(type) {
	case *syntax.Name:
		id = fun
	case *syntax.SelectorExpr:
		id, selection = fun.Sel, info.Selections[fun]
	case *syntax.OptSelectExpr:
		id = fun.Sel
	default:
		return nil, false
	}
	fn, _ := info.Uses[id].(*types2.Func)
	return fn, selection != nil && selection.Kind() == types2.MethodExpr
}

func printfCallMisuse(info *types2.Info, call *syntax.CallExpr) string {
	fn, methodExpr := printfCallee(info, call.Fun)
	if fn == nil || fn.Pkg() == nil {
		return ""
	}
	if path := fn.Pkg().Path(); path != "fmt" && path != "log" {
		return ""
	}
	name := fn.FullName()
	formatIdx, ok := printfFormatFuncs[name]
	if !ok {
		return ""
	}
	if methodExpr {
		formatIdx++
	}
	if formatIdx >= len(call.ArgList) {
		return ""
	}
	format, ok := printfFormatString(info, call.ArgList[formatIdx])
	if !ok {
		return ""
	}
	c := printfCall{name: name, args: call.ArgList[formatIdx+1:], info: info, ellipsis: call.HasDots}
	return c.misuse(format)
}

func printfFormatString(info *types2.Info, e syntax.Expr) (string, bool) {
	var value constant.Value
	if info.Types != nil {
		value = info.Types[e].Value
	} else {
		value = e.GetTypeInfo().Value
	}
	if value == nil || value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(value), true
}

type printfCall struct {
	name     string
	args     []syntax.Expr
	info     *types2.Info
	ellipsis bool
}

func (c printfCall) misuse(format string) string {
	if !strings.Contains(format, "%") {
		if c.hasOperands() {
			return c.name + " call has arguments but no formatting directives"
		}
		return ""
	}
	used, indexed, finding := c.checkDirectives(format)
	if finding != "" || c.ellipsis || indexed || used >= int64(len(c.args)) {
		return finding
	}
	return fmt.Sprintf("%s call needs %s but has %s", c.name, countPrintfArgs(used), countPrintfArgs(int64(len(c.args))))
}

func (c printfCall) hasOperands() bool {
	if len(c.args) == 0 {
		return false
	}
	if !c.ellipsis {
		return true
	}
	lit, ok := syntax.Unparen(c.args[len(c.args)-1]).(*syntax.CompositeLit)
	return len(c.args) > 1 || ok && len(lit.ElemList) != 0
}

func (c printfCall) checkDirectives(format string) (used int64, indexed bool, finding string) {
	var next int64
	operandsUncertain := false
	for {
		i := strings.IndexByte(format, '%')
		if i < 0 {
			return used, indexed, finding
		}
		op, err := parsePrintfOp(format[i:], next)
		if err != nil {
			return 0, false, c.name + " " + err.Error()
		}
		format = format[i+len(op.text):]
		if op.verb != '%' {
			next = op.arg + 1
		}
		used = max(used, op.used)
		indexed = indexed || op.indexed
		if finding != "" || operandsUncertain {
			continue
		}
		finding = c.opMisuse(op)
		operandsUncertain = c.ellipsis && op.used != 0
	}
}

func (c printfCall) opMisuse(op printfOp) string {
	if op.verb == 'w' && c.name != "fmt.Errorf" {
		return c.name + " does not support error-wrapping directive %w"
	}
	if c.ellipsis {
		return ""
	}
	argc := int64(len(c.args))
	for _, ref := range op.stars[:op.nstars] {
		if ref >= argc {
			return c.missing(op.text, ref, argc)
		}
	}
	return c.verbMisuse(op, argc)
}

func (c printfCall) verbMisuse(op printfOp, argc int64) string {
	if op.verb == '%' {
		return ""
	}
	if op.arg >= argc {
		return c.missing(op.text, op.arg, argc)
	}
	if !isPrintfVerb(op.verb) && printfBasicOperand(c.info.TypeOf(c.args[op.arg])) {
		return fmt.Sprintf("%s format %s has unknown verb %c", c.name, op.text, op.verb)
	}
	return ""
}

func (c printfCall) missing(directive string, ref, argc int64) string {
	return fmt.Sprintf("%s format %s reads arg #%d, but call has %s", c.name, directive, ref+1, countPrintfArgs(argc))
}

func printfBasicOperand(t types2.Type) bool {
	for {
		switch typ := types2.Unalias(t).(type) {
		case *types2.ConstView:
			t = typ.Elem
		case *types2.ReadonlyDescendants:
			t = typ.Elem
		case *types2.Basic:
			return typ.Info()&types2.IsConstType != 0
		default:
			return false
		}
	}
}

func countPrintfArgs(n int64) string {
	if n == 1 {
		return "1 arg"
	}
	return strconv.FormatInt(n, 10) + " args"
}

func isPrintfVerb(v rune) bool {
	switch v {
	case '%', 'b', 'c', 'd', 'e', 'E', 'f', 'F', 'g', 'G',
		'o', 'O', 'p', 'q', 's', 't', 'T', 'U', 'v', 'w', 'x', 'X':
		return true
	}
	return false
}

type printfOp struct {
	text    string
	verb    rune
	arg     int64
	used    int64
	stars   [2]int64
	nstars  int
	indexed bool
}

func parsePrintfOp(rest string, next int64) (printfOp, error) {
	c := printfCursor{rest: rest, pos: 1, arg: next}
	for c.pos < len(rest) && strings.IndexByte("#0+- ", rest[c.pos]) >= 0 {
		c.pos++
	}
	if err := c.modifiers(); err != nil {
		return printfOp{}, err
	}
	if c.pos == len(rest) {
		return printfOp{}, fmt.Errorf("format %s is missing verb at end of string", rest)
	}
	verb, size := utf8.DecodeRuneInString(rest[c.pos:])
	c.op.text = rest[:c.pos+size]
	c.op.verb = verb
	c.op.arg = c.arg
	if verb != '%' {
		c.op.used = max(c.op.used, c.arg+1)
	}
	return c.op, nil
}

type printfCursor struct {
	rest    string
	pos     int
	arg     int64
	pending bool
	op      printfOp
}

func (c *printfCursor) modifiers() error {
	if err := c.index(); err != nil {
		return err
	}
	c.size()
	if c.pos < len(c.rest) && c.rest[c.pos] == '.' {
		c.pos++
		if err := c.index(); err != nil {
			return err
		}
		c.size()
	}
	if !c.pending {
		return c.index()
	}
	return nil
}

func (c *printfCursor) index() error {
	if c.pos >= len(c.rest) || c.rest[c.pos] != '[' {
		return nil
	}
	c.pos++
	end := strings.IndexByte(c.rest[c.pos:], ']')
	if end < 0 {
		return fmt.Errorf("format %s is missing closing ]", c.rest)
	}
	digits := c.rest[c.pos : c.pos+end]
	n, err := strconv.ParseUint(digits, 10, 31)
	if err != nil || n == 0 {
		return fmt.Errorf("format has invalid argument index [%s]", digits)
	}
	c.pos += end + 1
	c.arg = int64(n) - 1
	c.pending = true
	c.op.indexed = true
	return nil
}

func (c *printfCursor) size() {
	if c.pos < len(c.rest) && c.rest[c.pos] == '*' {
		c.op.stars[c.op.nstars] = c.arg
		c.op.nstars++
		c.arg++
		c.op.used = max(c.op.used, c.arg)
		c.pending = false
		c.pos++
		return
	}
	for c.pos < len(c.rest) && c.rest[c.pos] >= '0' && c.rest[c.pos] <= '9' {
		c.pos++
	}
}
