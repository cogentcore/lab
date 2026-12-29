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

Math mode needs to know which values are tensors. It has two sources for that:

* The types of Go, from `go/types`, if `State.Types` is set, as `goal build`, `goalls` and the interpreter do. It is used as it is, without changes to it.
* What is known from the code only, in `mathnames.go` and `mathtypes.go`: whether a variable is a tensor or a Go value, and its type if it is a basic one. This is for what has no known type, and for all code without `State.Types`. A variable that is not known is taken to be a tensor in `a * b`, with `tensor.ToTensor`, which also takes Go values.

`typescope.go` finds the types:

* The types of the declarations of the package, without the bodies of its functions, are those of Go (`NewTypes`).
* `typeScope` has the variables at the current position. Their types are from checking the Go code that is generated for the statement that declares them, so they are right in math mode too.
* `generator.typeOf` has the type of an expression: the parts that only math mode has, such as an operator with a tensor, have rules there, and `types.CheckExpr` has the types of all others.

`typecode.go` has what they decide:

* An expression that Go allows as it is (`isGoCode`) is copied. So an operator on two values of Go is that of Go, as `a / b` of two ints, and a range over a slice has the values of Go. The exceptions are `==` of tensors, and expressions of only literals, which are tensors.
* An operator that Go does not have for the types, as for an int and a float64, or a slice and a number, is that of tensors.
* `len(x)` is an int, for a tensor too.
* An index that Go does not have for the type, as the name of a column of a table, is that of math mode.
* A value is converted to the type of the variable or param that it is for, if that is a basic type or `tensor.Tensor`. A tensor that is assigned to a variable of a basic type has to have one value, which `tensor.SetVar` checks.

`State.TypeLog` gets the type of each expression, for `TestTypes` in `typeload`, which checks that those of variables are those of the compiler, for the `.goal` files here and in the directories of `GOAL_TYPE_DIRS`.

### Types in the interpreter

An interpreter gets the code in parts, which can use what those before them declared, and can declare it again with another type. So there is no package to check:

* `State` keeps the declarations of the code so far, with their types.
* `typedecls.go` declares the imports, types, methods and generic functions of each part before its other code, by checking those of the part together, as they can use each other. A method of a type of an earlier part is added to it. If a method is declared again with another type, what has its type is not known anymore, as a type of `go/types` can not change.
* The packages that code can use without an import are given to `State.UseTypes`: those of the symbols of the interpreter. The command that compiles the code blocks of the docs, `contentcode` of Cogent Core, also calls it.
* A package without types, as those of the GUI, is the one that the type checker makes for an import with an error. What is in it is not known, but is not an error, so the other fields of a struct with a field of one of its types are known. Its values are converted at run time.

### Types on the web

Edited code of the docs runs in the browser, where goscript has compiled the transpiler to JavaScript. `go/types` works there, with the same results. The types of the packages have to come from somewhere else than the go command:

* Not from the symbols of the interpreter with `reflect`: in goscript, the methods of generic types have the wrong types, such as `any` for the result of `Float64.Value`, and it does not have generic functions and untyped constants anywhere.
* The export data of the packages (`gcexportdata`), which is embedded in `mvmlab/tensortypes`, has the same types on all platforms. It is 70 KB compressed for the packages of `tensorsymbols`, the main ones of the standard library, and the base packages of Cogent Core. The interpreter uses it on all platforms. `go generate` there makes it again, which its test asks for when the exported declarations of the packages change. The types of other packages, such as those of the GUI, are not known, so their values are converted at run time.

So `NewTypes` takes an importer. `typeload` has that of the go command, in its own package, as it is not for the web.

## Interactive use

`State.TranspileCode` can be called with one line at a time. If the source ends in a statement that is not complete (`File.Incomplete`), or with open brackets, its lines are kept, and are parsed again along with the next line. `State.TotalDepth` is then more than 0. The errors, and the names that the code defines, are only added when it is complete.

## Stages

This replaced a transpiler that worked on one line at a time. It was done in these stages:

1. The parser, from that of Go, with tests against the Go parser.
2. The generator for Go code and commands, and then that of math mode.
3. Comparing the Go code of the old and new versions, ignoring spaces, for all tests, the `.goal` files and the code blocks of the docs in this repository, and 141 Go files of Cogent and lab as `##` math code, until each difference was explained.
4. Removing the old version.
