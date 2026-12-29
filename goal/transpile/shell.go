// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"go/token"
	"regexp"
	"strconv"
	"strings"

	"cogentcore.org/lab/goal/transpile/goalparser"
)

// commandDef matches the start of the definition of a command.
var commandDef = regexp.MustCompile(`^command[ \t]+[^\s{}()]+[ \t]*\{`)

// lineKind returns what the given line outside of math mode is, which starts
// a statement: Go code or a command (see [goalparser.Config.Line]). It is
// a guess from its first words, as a command has no syntax of its own.
func lineKind(line string) (goalparser.LineKind, int) {
	toks := TokensFromString(line)
	n := len(toks)
	if n == 0 {
		return goalparser.GoCode, 0
	}
	words, end, err := execWords(line)
	end = len(strings.TrimRight(line[:end], " \t\r"))
	if err != nil {
		if goalparser.IsGoTokens(line) { // as with a rune '\'' or a [ closed on another line
			return goalparser.GoCode, 0
		}
		return goalparser.Shell, end
	}
	if commandDef.MatchString(line) {
		return goalparser.DefineCommand, 0
	}
	if len(words) > 0 && isShell(toks, words) {
		return goalparser.Shell, end
	}
	if toks[0].Tok == token.LBRACE && toks.RightMatching() == n-1 {
		return goalparser.GoBraces, 0
	}
	return goalparser.GoCode, 0
}

// isShell returns whether the given tokens and words of a line that starts a
// statement outside of math mode are those of a command.
func isShell(toks Tokens, words []execWord) bool {
	t0 := toks[0]
	switch t0.Tok {
	case token.TYPE, token.IMPORT, token.VAR, token.CONST:
		return false
	}
	if envPrefixed(words) {
		return true
	}
	var t1 token.Token
	if len(toks) > 1 {
		t1 = toks[1].Tok
	}
	_, pathToks := toks.Path(true)
	switch {
	case t0.Tok == token.ILLEGAL || t0.Tok == token.LBRACK:
		return true
	case t0.Tok == token.LBRACE:
		return false
	case t0.IsGo():
		return t0.Tok == token.GO && !toks.Contains(token.LPAREN) // go build
	case lastTok(toks) == token.INC || lastTok(toks) == token.DEC:
		return false
	case t0.Tok == token.IDENT && (t1 == token.COLON || t1 == token.DEFINE || t1 == token.ASSIGN || sendStmt(toks)):
		return pathToks > 0
	case pathToks > 0 || t0.Tok == token.STRING:
		return true
	case t0.Tok != token.IDENT || !ExecWordIsCommand(words[0].text):
		return false
	}
	return len(words) == 1 || words[0].text == "set" || !toks.IsAssignExpr()
}

// lastTok returns the last token of the given tokens that is not a comment,
// or [token.ILLEGAL] if there is none.
func lastTok(toks Tokens) token.Token {
	for i := len(toks) - 1; i >= 0; i-- {
		if toks[i].Tok != token.COMMENT {
			return toks[i].Tok
		}
	}
	return token.ILLEGAL
}

// sendStmt returns whether the given tokens of a line start with a Go send
// statement: an operand of names and selectors, followed by <-.
func sendStmt(toks Tokens) bool {
	for i, t := range toks {
		switch t.Tok {
		case token.IDENT, token.PERIOD:
		case token.ARROW:
			return i > 0
		default:
			return false
		}
	}
	return false
}

// envAssignRE matches a NAME=value word of a command.
var envAssignRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// envAssignWord returns the name and value of the given word of a command
// if it is a NAME=value assignment of an environment variable, as in
// bash: FOO=bar cmd. Its value must be quoted if it has any of ( [ { , in
// it, which are those of Go code, as in x=f(a, b).
func envAssignWord(f string) (name, value string, ok bool) {
	loc := envAssignRE.FindStringIndex(f)
	if loc == nil {
		return "", "", false
	}
	name, value = f[:loc[1]-1], f[loc[1]:]
	if value != "" && value[0] != '"' && value[0] != '\'' && value[0] != '`' && strings.ContainsAny(value, "([{,") {
		return "", "", false
	}
	return name, value, true
}

// envPrefixed returns whether the given words of a line are a command with
// NAME=value assignments of environment variables before it, as in bash:
// FOO=bar cmd args.
func envPrefixed(words []execWord) bool {
	i := 0
	for i < len(words) {
		if _, _, ok := envAssignWord(words[i].text); !ok {
			break
		}
		i++
	}
	if i == 0 || i >= len(words) {
		return false
	}
	w := words[i].text
	return !strings.ContainsAny(w[:1], "{;|&<>") && ExecWordIsCommand(w)
}

////////  Generating commands

// shellStmt generates a statement that is a command.
func (gn *generator) shellStmt(x *goalparser.ShellStmt) {
	gn.commands(x.Text, x.From, false)
	gn.usedText(x.From, x.To)
}

// shellExpr generates the output of a command, as in $ls -l$.
func (gn *generator) shellExpr(x *goalparser.ShellExpr) {
	gn.commands(x.Text, x.Dollar+1, true)
	gn.usedText(x.Pos(), x.End())
}

// commands generates the calls that run the given commands, at the given
// position in the source, or that return their output.
func (gn *generator) commands(code string, pos token.Pos, isOutput bool) {
	words, _, err := execWords(code)
	if we, ok := err.(*WordsError); ok {
		gn.addError(pos+token.Pos(we.Pos), we.Msg)
		return
	}
	cmds := splitCommands(words)
	// The output of a pipe or list of commands ($a | b$, $a; b$) is that of
	// the last one (unlike bash, which outputs those of all of a list), but
	// they are statements, so they are wrapped in a func that returns it,
	// which is an expression.
	isFunc := isOutput && len(cmds) > 1
	if isFunc {
		gn.emit("func() string { ")
	}
	for i, cmd := range cmds {
		if i > 0 {
			gn.emit("; ")
		}
		if isFunc && i == len(cmds)-1 {
			gn.emit("return ")
		}
		gn.command(cmd, pos, isOutput)
	}
	if isFunc {
		gn.emit(" }()")
	}
}

// splitCommands returns the words of each of the commands in the given words,
// which are separated by ; or a pipe, which is the last word of its command.
func splitCommands(words []execWord) (cmds [][]execWord) {
	start := 0
	for i := 0; i < len(words); i++ {
		switch f := words[i].text; {
		case f == "{":
			i += 2
		case f[0] == '|':
			cmds = append(cmds, words[start:i+1])
			start = i + 1
		case f == ";":
			cmds = append(cmds, words[start:i])
			start = i + 1
		}
	}
	if start < len(words) {
		cmds = append(cmds, words[start:])
	}
	return cmds
}

// command generates the call that runs the command of the given words of the
// code at the given position in the source, or that returns its output.
func (gn *generator) command(words []execWord, pos token.Pos, isOutput bool) {
	fun := "Run"
	if isOutput {
		fun = "Output"
	}
	if len(words) > 0 && words[0].text == "[" {
		fun += "ErrOK"
		words = words[1:]
	}
	n := len(words)
	for i := 0; i < n; i++ {
		switch f := words[i].text; {
		case f == "{":
			i += 2
		case f == "&" || f[0] == '|':
			fun = "Start"
		}
	}
	gn.emit("goalrun." + fun + "(")
	isStart := true // before the command, for NAME=value words
	nargs := 0
	arg := func(w execWord) {
		if nargs > 0 {
			gn.emit(", ")
		}
		nargs++
		gn.moveTo(pos + token.Pos(w.start))
	}
	for i := 0; i < n; i++ {
		w := words[i]
		f := w.text
		if isStart {
			if name, value, ok := envAssignWord(f); ok && i < n-1 {
				arg(w)
				gn.emit("goalrun.EnvVar(" + strconv.Quote(name) + ", " + execWordCode(value) + ")")
				continue
			}
			isStart = f == "["
		}
		switch f {
		case "[", "]", "&":
		case "{": // embedded Go
			if i+2 >= n || words[i+2].text != "}" {
				gn.addError(pos+token.Pos(w.start), "missing closing } of the Go expression in the command")
				i = n
				break
			}
			arg(words[i+1])
			gn.embedded(pos+token.Pos(words[i+1].end), false)
			i += 2
		default:
			arg(w)
			gn.emit(execWordCode(f))
		}
	}
	gn.emit(")")
}

// embedded generates the Go code from the current position to the given one,
// which is not in the syntax tree, as it is in a command.
func (gn *generator) embedded(end token.Pos, math bool) {
	conf := parserConfig(math)
	conf.Start = gn.at
	conf.Line = func(string) (goalparser.LineKind, int) { return goalparser.GoCode, 0 }
	f := goalparser.Parse(gn.src[:offset(end)], conf)
	prev, prevMath := gn.file, gn.math
	gn.file = f
	gn.stmtList(f.Stmts)
	gn.file, gn.math = prev, prevMath
	gn.copyTo(end)
}

// execWordCode returns the Go expression of the given word of a command.
// Words with a $ outside of single quotes have their environment variables
// expanded when they run (see goal.Goal.Expand), but not the values of Go
// expressions, which are passed as is.
func execWordCode(f string) string {
	code := ""
	switch {
	case f == "":
		return `""`
	case f[0] == '"' || f[0] == '`':
		code = f
	case len(f) > 1 && f[0] == '\'' && f[len(f)-1] == '\'': // literal, as in bash
		code = strconv.Quote(f[1 : len(f)-1])
	default:
		code = strconv.Quote(f)
	}
	if strings.Contains(f, "$") && f[0] != '\'' {
		return "goalrun.Expand(" + code + ")"
	}
	return code
}
