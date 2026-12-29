# Design of the Goal transpiler

The transpiler parses all of the given Goal code into one syntax tree, and writes the Go code for it by copying the source, except for the parts that only Goal has.

1. `goalparser.Parse` parses a file, or a part of one, such as a line that is typed in the interactive shell. It has nodes for commands, `$ls$`, `#a * b#` etc. (`goalparser/nodes.go`), and records which statements are in math mode.
2. The `generator` goes through the tree in the order of the source, and writes the Go code of each node (`generate.go`: all statements, and Go code, `shell.go`: commands, `tensorfs.go`: `cd`, `ls` etc. in math mode, `math.go`: math mode).
3. The `State` keeps the lines of Go code, with a map to the columns of the source, and the lines of a statement that is not complete yet (`state.go`, `brackets.go`).

## The parser

`goalparser/parser.go` is the parser of the Go standard library, with a small number of changes, each of which is marked with a `goal:` comment. All of the other code for Goal is in other files:

* `goal.go`: where a statement starts, the parser decides what it is: a command, a statement of math mode, or a Go statement. This is the only place where this is decided. Outside of math mode, `lineKind` (`shell.go`) says whether a line is a command: this is a heuristic, on the tokens of the line, as `ls -l` could be Go code. `goal.go` also parses the expressions that Goal adds.
* `scanner.go`: the Go scanner, which can move to another position, as after a command, and which finds the `#`, `##` and `$` of Goal.
* `errors.go`: an error ends the innermost statement that it is in, which becomes a `BadStmt`. The statements in its blocks, and those after it, are parsed as usual, so that code that is being typed is transpiled except for the statement with the error.

Math mode is a property of a statement:

* `##` changes the mode of the lines after it, also inside of a block or a function literal.
* `#` at the start of a statement is for that statement, except for the lines of the blocks in it, such as the body of a function literal that is an arg.

### Updating to a later version of Go

`parser.go` is from Go 1.27.2. To update it, merge the changes between that version and the new one, where `$OLD` and `$NEW` are the `GOROOT` of each (`go env GOROOT`):

```bash
git merge-file goal/transpile/goalparser/parser.go $OLD/src/go/parser/parser.go $NEW/src/go/parser/parser.go
```

Then:

* Fix the conflicts, if any, keeping the lines with `goal:` comments.
* If Go has a new kind of statement or expression node, add it to `goNode` in `generate.go`, or to `mathNode` or `expr` in `math.go`, if Goal has something to change in it: other nodes are copied, with the nodes in them.
* Change the version in the comment at the start of `parser.go`, and here.
* Run the tests. `TestGoStdlib` tests that code of the standard library has the same syntax tree as with the Go parser of the version of Go that runs it.

The parser does not use `resolver.go` and `interface.go` of `go/parser`: it does not resolve names, and has its own `Parse` function. The license of the Go code is in `goalparser/LICENSE-GO`.

## The Go code

The `output` (`output.go`) is at a position in the source, and the generator moves it forward: `copyTo` copies the source up to a position, `skipTo` leaves it out, except for its comments and line breaks, and `emit` adds code. So:

* Go code is the same as in the source, with its spaces and comments.
* Each line of source has one line of Go code. A line break that is skipped, or that is where Go would end the statement, is added at the next place where Go can have one.
* Each byte of the Go code has the column of the source that it is copied from or added at, for the positions of errors, and for the editor (`gocode.go`).

A method of the generator for a node starts with the output at the start of the node, and ends with it at its end.

## Math mode

One function, `generator.node`, goes through the statements of both modes. It copies a node, with the nodes in it, except for the few that `goNode` or `mathNode` change. Math mode has these files:

* `math.go`: the statements and expressions.
* `mathcalls.go`: the function calls, with their args converted to the types of the params.
* `mathfuncs.go`: the tables of the functions for the names of NumPy and for the operators.
* `mathtypes.go`: what is known about the types of expressions. It does not generate any code.
* `mathnames.go`: what is known about the variables.

### Types

Math mode does not know the types of all variables, as there is no type checking. `mathnames.go` and `mathtypes.go` have what is known from the code: whether a variable is a tensor or a Go value, and its type if it is a basic one. In math mode, a variable that is not known is taken to be a tensor in `a * b`, with `tensor.ToTensor`, which also takes Go values.

A real type checker (`go/types`) could replace this. The syntax tree has the standard Go nodes for all Go code, so that it could be checked after replacing the nodes that only Goal has. It would take the place of most of `mathtypes.go` and `mathnames.go`.

## Interactive use

`State.TranspileCode` can be called with one line at a time. If the source ends in a statement that is not complete (`File.Incomplete`), or with open brackets, its lines are kept, and are parsed again along with the next line. `State.TotalDepth` is then more than 0. The errors, and the names that the code defines, are only added when it is complete.

## Stages

This replaced a transpiler that worked on one line at a time. It was done in these stages:

1. The parser, from that of Go, with tests against the Go parser.
2. The generator for Go code and commands, and then that of math mode.
3. Comparing the Go code of the old and new versions, ignoring spaces, for all tests, the `.goal` files and the code blocks of the docs in this repository, and 141 Go files of Cogent and lab as `##` math code, until each difference was explained.
4. Removing the old version.
