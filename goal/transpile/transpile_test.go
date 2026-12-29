// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"strings"
	"testing"

	_ "cogentcore.org/lab/stats/metric"
	_ "cogentcore.org/lab/stats/stats"
	_ "cogentcore.org/lab/tensor/tmath"
	"github.com/stretchr/testify/assert"
)

// transpileLine transpiles the given line of code, returning that of the line.
func transpileLine(st *State, line string) string {
	st.TranspileCode(line)
	return st.Lines[len(st.Lines)-1]
}

type exIn struct {
	i string
	e string
}

type wexIn struct {
	i     string
	isErr bool
	e     []string
}

// these are more general tests of full-line statements of various forms
func TestExecWords(t *testing.T) {
	tests := []wexIn{
		{`ls`, false, []string{`ls`}},
		{`cat "be"`, false, []string{`cat`, `"be"`}},
		{`cat "be`, true, []string{`cat`, `"be`}},
		{`cat "be a thing"`, false, []string{`cat`, `"be a thing"`}},
		{`cat "{be \"a\" thing}"`, false, []string{`cat`, `"{be \"a\" thing}"`}},
		{`cat {vals[1:10]}`, false, []string{`cat`, `{`, `vals[1:10]`, `}`}},
		{`cat {myfunc(vals[1:10], "test", false)}`, false, []string{`cat`, `{`, `myfunc(vals[1:10],"test",false)`, `}`}},
		{`cat vals[1:10]`, false, []string{`cat`, `vals[1:10]`}},
		{`cat vals...`, false, []string{`cat`, `vals...`}},
		{`[cat vals...]`, false, []string{`[`, `cat`, `vals...`, `]`}},
		{`[cat vals...]; ls *.tsv`, false, []string{`[`, `cat`, `vals...`, `]`, `;`, `ls`, `*.tsv`}},
		{`cat vals... | grep -v "b"`, false, []string{`cat`, `vals...`, `|`, `grep`, `-v`, `"b"`}},
		{`cat vals...>&file.out`, false, []string{`cat`, `vals...`, `>&`, `file.out`}},
		{`cat vals...>&@0:file.out`, false, []string{`cat`, `vals...`, `>&`, `@0:file.out`}},
		{`./"Cogent Code"`, false, []string{`./"Cogent Code"`}},
		{`Cogent\ Code`, false, []string{`Cogent Code`}},
		{`./Cogent\ Code`, false, []string{`./Cogent Code`}},
		// comments have no words, and their quotes are not quotes
		{`mlr = 1 // don't use sig deriv`, false, []string{`mlr`, `=`, `1`}},
		{`// the neuron's index`, false, nil},
		{`ls // the "a`, false, []string{`ls`}},
		{`curl http://example.com/a`, false, []string{`curl`, `http://example.com/a`}},
		{`echo "// don't"`, false, []string{`echo`, `"// don't"`}},
	}
	for _, test := range tests {
		o, err := ExecWords(test.i)
		assert.Equal(t, test.e, o)
		if err != nil {
			if !test.isErr {
				t.Error("should not have been an error:", test.i)
			}
		} else if test.isErr {
			t.Error("was supposed to be an error:", test.i)
		}
	}
}

// Paths tests the Path() code
func TestPaths(t *testing.T) {
	// logx.UserLevel = slog.LevelDebug
	tests := []exIn{
		{`fmt.Println("hi")`, `fmt.Println`},
		{"./goal -i", `./goal`},
		{"main.go", `main.go`},
		{"cogent/", `cogent/`},
		{`./"Cogent Code"`, `./\"Cogent Code\"`},
		{`Cogent\ Code`, ``},
		{`./Cogent\ Code`, `./Cogent Code`},
		{"./ios-deploy", `./ios-deploy`},
		{"ios_deploy/sub", `ios_deploy/sub`},
		{"C:/ios_deploy/sub", `C:/ios_deploy/sub`},
		{"..", `..`},
		{"../another/dir/to/go_to", `../another/dir/to/go_to`},
		{"../an-other/dir/", `../an-other/dir/`},
		{"https://google.com/search?q=hello%20world#body", `https://google.com/search?q=hello%20world#body`},
	}
	for _, test := range tests {
		toks := TokensFromString(test.i)
		p, _ := toks.Path(false)
		assert.Equal(t, test.e, p)
	}
}

// these are more general tests of full-line statements of various forms
func TestTranspile(t *testing.T) {
	// logx.UserLevel = slog.LevelDebug
	tests := []exIn{
		{"ls", `goalrun.Run("ls")`},
		{"mlr = 1 // don't use sig deriv", `mlr = 1 // don't use sig deriv`},
		{"$ls -la$", `goalrun.Run("ls", "-la")`},
		{`# x, y := get("Mean"), get(n + "/SEM") #`, `x, y := tensor.Tensor(tensorfs.Get("Mean")), tensor.Tensor(tensorfs.Get(tmath.Add(tensor.ToTensor(n), tensor.NewStringScalar("/SEM"))))`},
		{`# z := 1 # // one`, `z := tensor.Tensor(tensor.NewIntScalar(1)) // one`},
		{`m, se := # get("Mean"), get(n + "/SEM") #`, `m, se := tensorfs.Get("Mean"), tensorfs.Get(tmath.Add(tensor.ToTensor(n), tensor.NewStringScalar("/SEM")))`},
		{"ls -la", `goalrun.Run("ls", "-la")`},
		{"chmod +x file", `goalrun.Run("chmod", "+x", "file")`},
		{"ls --help", `goalrun.Run("ls", "--help")`},
		{"ls go", `goalrun.Run("ls", "go")`},
		{"cd go", `goalrun.Run("cd", "go")`},
		{`var name string`, `var name string`},
		{`name = "test"`, `name = "test"`},
		{`echo {name}`, `goalrun.Run("echo", name)`},
		{`echo "testing"`, `goalrun.Run("echo", "testing")`},
		{`number := 1.23`, `number := 1.23`},
		{`res1, res2 := FunTwoRet()`, `res1, res2 := FunTwoRet()`},
		{`res1, res2, res3 := FunThreeRet()`, `res1, res2, res3 := FunThreeRet()`},
		{`println("hi")`, `println("hi")`},
		{`fmt.Println("hi")`, `fmt.Println("hi")`},
		{`for i := 0; i < 3; i++ { fmt.Println(i, "\n")`, `for i := 0; i < 3; i++ { fmt.Println(i, "\n")`},
		{"for i, v := range $ls -la$ {", `for i, v := range goalrun.Output("ls", "-la") {`},
		{"x := $ls | grep go$", `x := func() string { goalrun.Start("ls", "|"); return goalrun.Output("grep", "go") }()`},
		{"x := $cd sub; ls$", `x := func() string { goalrun.Output("cd", "sub"); return goalrun.Output("ls") }()`},
		{`// todo: fixit`, `// todo: fixit`},
		{"$go build$", `goalrun.Run("go", "build")`},
		{"{go build()}", `go build()`},
		{"go build", `goalrun.Run("go", "build")`},
		{"go build()", `go build()`},
		{"go build &", `goalrun.Start("go", "build")`},
		{"[mkdir subdir]", `goalrun.RunErrOK("mkdir", "subdir")`},
		{"set something hello-1", `goalrun.Run("set", "something", "hello-1")`},
		{"set something = hello", `goalrun.Run("set", "something", "=", "hello")`},
		{`set something = "hello"`, `goalrun.Run("set", "something", "=", "hello")`},
		{`set something=hello`, `goalrun.Run("set", "something=hello")`},
		{`set "something=hello"`, `goalrun.Run("set", "something=hello")`},
		{`set something="hello"`, `goalrun.Run("set", "something=\"hello\"")`},
		{`add-path /opt/sbin /opt/homebrew/bin`, `goalrun.Run("add-path", "/opt/sbin", "/opt/homebrew/bin")`},
		{`cat file > test.out`, `goalrun.Run("cat", "file", ">", "test.out")`},
		{`cat file | grep -v exe > test.out`, `goalrun.Start("cat", "file", "|"); goalrun.Run("grep", "-v", "exe", ">", "test.out")`},
		{`cd sub; pwd; ls -la`, `goalrun.Run("cd", "sub"); goalrun.Run("pwd"); goalrun.Run("ls", "-la")`},
		{`cd sub; [mkdir sub]; ls -la`, `goalrun.Run("cd", "sub"); goalrun.RunErrOK("mkdir", "sub"); goalrun.Run("ls", "-la")`},
		{`cd sub; mkdir names[4]`, `goalrun.Run("cd", "sub"); goalrun.Run("mkdir", "names[4]")`},
		{"ls -la > test.out", `goalrun.Run("ls", "-la", ">", "test.out")`},
		{"ls > test.out", `goalrun.Run("ls", ">", "test.out")`},
		{"ls -la >test.out", `goalrun.Run("ls", "-la", ">", "test.out")`},
		{"ls -la >> test.out", `goalrun.Run("ls", "-la", ">>", "test.out")`},
		{"ls -la >& test.out", `goalrun.Run("ls", "-la", ">&", "test.out")`},
		{"ls -la >>& test.out", `goalrun.Run("ls", "-la", ">>&", "test.out")`},
		{"ls | grep ev", `goalrun.Start("ls", "|"); goalrun.Run("grep", "ev")`},
		{"@1 ls -la", `goalrun.Run("@1", "ls", "-la")`},
		{"git switch main", `goalrun.Run("git", "switch", "main")`},
		{"git checkout 123abc", `goalrun.Run("git", "checkout", "123abc")`},
		{"go get cogentcore.org/core@main", `goalrun.Run("go", "get", "cogentcore.org/core@main")`},
		{"ls *.go", `goalrun.Run("ls", "*.go")`},
		{"ls ??.go", `goalrun.Run("ls", "??.go")`},
		{`fmt.Println("hi")`, `fmt.Println("hi")`},
		{"goal -i", `goalrun.Run("goal", "-i")`},
		{"./goal -i", `goalrun.Run("./goal", "-i")`},
		{"cat main.go", `goalrun.Run("cat", "main.go")`},
		{"cd cogent", `goalrun.Run("cd", "cogent")`},
		{"cd cogent/", `goalrun.Run("cd", "cogent/")`},
		{"echo $PATH", `goalrun.Run("echo", goalrun.Expand("$PATH"))`},
		// only the words are expanded, not the values of Go expressions
		// NAME=value before a command sets the variable for it, as in bash
		{"KUBECONFIG=~/.kube/a.yaml kubectl get pods", `goalrun.Run(goalrun.EnvVar("KUBECONFIG", "~/.kube/a.yaml"), "kubectl", "get", "pods")`},
		{`A=1 B="x y" C='$z' D=$HOME/d env`, `goalrun.Run(goalrun.EnvVar("A", "1"), goalrun.EnvVar("B", "x y"), goalrun.EnvVar("C", "$z"), goalrun.EnvVar("D", goalrun.Expand("$HOME/d")), "env")`},
		{"x := $GOOS=linux go env GOOS$", `x := goalrun.Output(goalrun.EnvVar("GOOS", "linux"), "go", "env", "GOOS")`},
		{"ls; A=1 env", `goalrun.Run("ls"); goalrun.Run(goalrun.EnvVar("A", "1"), "env")`},
		// but not Go code
		{"x=1; y=2", `x=1; y=2`},
		{"x=f(a, b)", `x=f(a, b)`},
		// an = in a word of a command is not an assignment
		{`kubectl wait --for=condition=Ready {"pod/"+pod} --timeout=180s`, `goalrun.Run("kubectl", "wait", "--for=condition=Ready", "pod/"+pod, "--timeout=180s")`},
		{"go build -ldflags=-s", `goalrun.Run("go", "build", "-ldflags=-s")`},
		{"x[i-1], *p = 1, 2", `x[i-1], *p = 1, 2`},
		{"sh -c {script} $HOME/x", `goalrun.Run("sh", "-c", script, goalrun.Expand("$HOME/x"))`},
		{`echo "$HOME" '$HOME'`, `goalrun.Run("echo", goalrun.Expand("$HOME"), "$HOME")`},
		{`ls My\ Documents`, `goalrun.Run("ls", "My Documents")`},
		{`ls a\{b\}\\c`, `goalrun.Run("ls", "a{b}\\c")`},
		{`ls 'My Documents'`, `goalrun.Run("ls", "My Documents")`},
		{`ls 'a\b"c'`, `goalrun.Run("ls", "a\\b\"c")`},
		{`ls "a\"b"`, `goalrun.Run("ls", "a\"b")`},
		{`"./Cogent Code"`, `goalrun.Run("./Cogent Code")`},
		{`./"Cogent Code"`, `goalrun.Run("./\"Cogent Code\"")`},
		{`Cogent\ Code`, `goalrun.Run("Cogent Code")`},
		{`./Cogent\ Code`, `goalrun.Run("./Cogent Code")`},
		{`ios\ deploy -i`, `goalrun.Run("ios deploy", "-i")`},
		{"./ios-deploy -i", `goalrun.Run("./ios-deploy", "-i")`},
		{"ios_deploy -i tree_file", `goalrun.Run("ios_deploy", "-i", "tree_file")`},
		{"ios_deploy/sub -i tree_file", `goalrun.Run("ios_deploy/sub", "-i", "tree_file")`},
		{"C:/ios_deploy/sub -i tree_file", `goalrun.Run("C:/ios_deploy/sub", "-i", "tree_file")`},
		{"ios_deploy -i tree_file/path", `goalrun.Run("ios_deploy", "-i", "tree_file/path")`},
		{"ios-deploy -i", `goalrun.Run("ios-deploy", "-i")`},
		{"ios-deploy -i tree-file", `goalrun.Run("ios-deploy", "-i", "tree-file")`},
		{"ios-deploy -i tree-file/path/here", `goalrun.Run("ios-deploy", "-i", "tree-file/path/here")`},
		{"cd ..", `goalrun.Run("cd", "..")`},
		{"cd ../another/dir/to/go_to", `goalrun.Run("cd", "../another/dir/to/go_to")`},
		{"cd ../an-other/dir/", `goalrun.Run("cd", "../an-other/dir/")`},
		{"curl https://google.com/search?q=hello%20world#body", `goalrun.Run("curl", "https://google.com/search?q=hello%20world#body")`},
		{"func splitLines(str string) []string {", `splitLines := func(str string) []string {`},
		{"type Result struct {", `type Result struct {`},
		{"var Jobs *table.Table", `var Jobs *table.Table`},
		{"type Result struct { JobID string", `type Result struct { JobID string`},
		{"type Result struct { JobID string `width:\"60\"`", "type Result struct { JobID string `width:\"60\"`"},
		{"func RunInExamples(fun func()) {", "RunInExamples := func(fun func()) {"},
		{"ctr++", "ctr++"},
		{"ctr--", "ctr--"},
		{"stru.ctr++", "stru.ctr++"},
		{"stru.ctr--", "stru.ctr--"},
		{"meta += ln", "meta += ln"},
		{"var data map[string]any", "var data map[string]any"},
		// non-math-mode tensor indexing, with fixed-arity methods up to 5D:
		{"x = a[1,f(2,3)]", `x = a.Value2D(int(1), int(f(2,3)))`},
		{"x = a[1]", `x = a[1]`},
		{"x = a[f(2,3)]", `x = a[f(2,3)]`},
		{"a[1,2] = 55", `a.Set2D(55, int(1), int(2))`},
		{"a[1,2] = 55 // and that is good", `a.Set2D(55, int(1), int(2)) // and that is good`},
		{"a[1,2] += f(2,55)", `a.SetAdd2D(f(2,55), int(1), int(2))`},
		{"a[1,2] *= f(2,55)", `a.SetMul2D(f(2,55), int(1), int(2))`},
		{"a[1,2] -= b[3,4]", `a.SetSub2D(b.Value2D(int(3), int(4)), int(1), int(2))`},
		{"Data[idx, Integ] = integ", `Data.Set2D(integ, int(idx), int(Integ))`},
		{"Data[Idxs[idx, 25], Integ] = integ", `Data.Set2D(integ, int(Idxs.Value2D(int(idx), int(25))), int(Integ))`},
		{"Layers[NeuronIxs[NrnLayIndex, ni]].GatherSpikes(&Ctx[0], ni, di)", `Layers[NeuronIxs.Value2D(int(NrnLayIndex), int(ni))].GatherSpikes(&Ctx[0], ni, di)`},
		{"vm := Neurons[ni, di, Vm]", `vm := Neurons.Value3D(int(ni), int(di), int(Vm))`},
		{"if spkmax > Neurons[ni, di, CaPMax] {", `if spkmax > Neurons.Value3D(int(ni), int(di), int(CaPMax)) {`},
		{"if ach > GlobalScalars[GvACh, di] { // instant up", `if ach > GlobalScalars.Value2D(int(GvACh), int(di)) { // instant up`},
		{"atomic.AddInt32(&PoolsInt[pi, di, FBsRawInt], v)", `atomic.AddInt32(PoolsInt.ValuePtr3D(int(pi), int(di), int(FBsRawInt)), v)`},
		{"f(&ss.Net.Pools[pi, di])", `f(ss.Net.Pools.ValuePtr2D(int(pi), int(di)))`},
		{"x = ss.Net.Neurons[ni, di]", `x = ss.Net.Neurons.Value2D(int(ni), int(di))`},
		{"x = ls[li].Pools[pi, di]", `x = ls[li].Pools.Value2D(int(pi), int(di))`},
		{"x = a[1,2,3,4,5]", `x = a.Value5D(int(1), int(2), int(3), int(4), int(5))`},
		{"x = a[1,2,3,4,5,6]", `x = a.Value(int(1), int(2), int(3), int(4), int(5), int(6))`},
		{"a[1,2,3,4,5,6] /= 2", `a.SetDiv(2, int(1), int(2), int(3), int(4), int(5), int(6))`},
	}

	for _, test := range tests {
		st := NewState()
		o := transpileLine(st, test.i)
		assert.Equal(t, test.e, o, test.i)
	}
}

// tests command generation
func TestCommand(t *testing.T) {
	// logx.UserLevel = slog.LevelDebug
	tests := []exIn{
		/*		{
							`command list {
								ls -la args...
								}`,
							`goalrun.AddCommand("list", func(args ...string) {
				goalrun.Run("ls", "-la", "args...")
				})`},
						{
							`	ss.GUI.AddToolbarItem(p, egui.ToolbarItem{
						Label: "Reset RunLog",
					})
				`,
							`ss.GUI.AddToolbarItem(p, egui.ToolbarItem {
				Label: "Reset RunLog",
				} )
				`},
		*/
		{
			`#!/usr/bin/env goal
command build {
`,
			`
goalrun.AddCommand("build", func(args ...string) {
`},
	}

	for _, test := range tests {
		st := NewState()
		st.TranspileCode(test.i)
		o := st.Code()
		assert.Equal(t, test.e, o, test.i)
	}
}

// Use this for testing the current thing working on.
func TestCur(t *testing.T) {
	// logx.UserLevel = slog.LevelDebug
	tests := []exIn{
		{"# totalTime := 100", `totalTime := tensor.Tensor(tensor.NewIntScalar(100))`},
		{"# driver := zeros(100)", `driver := tensor.Tensor(tensor.NewFloat64(100))`},
		// {"type Servers keylist.List[int, *Server]", `type Servers keylist.List[int, *Server]`},
		// {"`string literal over lines todo add \n`", `todo`},
	}
	for _, test := range tests {
		st := NewState()
		st.MathRecord = false
		o := transpileLine(st, test.i)
		assert.Equal(t, test.e, o, test.i)
	}
}

// Use this for testing the current thing working on -- multi-line code.
func TestCurCode(t *testing.T) {
	// logx.UserLevel = slog.LevelDebug
	tests := []exIn{
		{`	b := 5
		//gosl:wgsl
	// a := 2
	//gosl:end`,
			`	b := 5
		//gosl:wgsl
	// a := 2
	//gosl:end`},
	}
	for _, test := range tests {
		st := NewState()
		st.MathRecord = false
		st.TranspileCode(test.i)
		o := st.Code()
		assert.Equal(t, test.e, o, test.i)
	}
}

func TestMath(t *testing.T) {
	// logx.UserLevel = slog.LevelDebug
	tests := []exIn{
		{"# x := 1", `x := tensor.Tensor(tensor.NewIntScalar(1))`},
		{`# m := dt["mass"]`, `m := tensor.Tensor(tensor.ColumnByName(dt, "mass"))`},
		{`# dt["decade"] = floor(dt["year"] / 10) * 10`, `tensor.SetColumnByName(dt, "decade", tmath.Mul(tmath.Floor(tmath.Div(tensor.ColumnByName(dt, "year"), tensor.NewIntScalar(10))), tensor.NewIntScalar(10)))`},
		{`# dt["mass"] += 1`, `tmath.AddAssign(tensor.ColumnByName(dt, "mass"), tensor.NewIntScalar(1))`},
		{`# x := dt["mass"][1:3]`, `x := tensor.Tensor(tensor.AnySlice(tensor.ColumnByName(dt, "mass"), tensor.Slice{Start: 1, Stop: 3}))`},
		{`# u := unique(dt["method"])`, `u := tensor.Tensor(tensor.Unique(tensor.ColumnByName(dt, "method")))`},
		{`# m := isin(dt["method"], ["Transit", "Imaging"])`, `m := tensor.Tensor(tmath.IsIn(tensor.ColumnByName(dt, "method"), tensor.NewStringFromValues([]string{"Transit", "Imaging"}...)))`},
		{`# w := where(x > 0, x, 0)`, `w := tensor.Tensor(tmath.Where(tmath.Greater(x, tensor.NewIntScalar(0)), x, tensor.NewIntScalar(0)))`},
		{`# c := unique_counts(x)`, `c := tensor.Tensor(tensor.UniqueCounts(x))`},
		{`# m := max(a)`, `m := tensor.Tensor(stats.Reduce(tensor.ToTensor(a), stats.StatMax))`},
		{`# m := a.max()`, `m := tensor.Tensor(stats.Reduce(tensor.ToTensor(a), stats.StatMax))`},
		{`# m := a.max(0)`, `m := tensor.Tensor(stats.Reduce(tensor.ToTensor(a), stats.StatMax, 0))`},
		{`# mm, se := get(n + "/Mean"), get(n + "/SEM")`, `mm, se := tensor.Tensor(tensorfs.Get(tmath.Add(tensor.ToTensor(n), tensor.NewStringScalar("/Mean")))), tensor.Tensor(tensorfs.Get(tmath.Add(tensor.ToTensor(n), tensor.NewStringScalar("/SEM"))))`},
		{`# sa, sb := x * 2, sem(y, 1)`, `sa, sb := tensor.Tensor(tmath.Mul(x, tensor.NewIntScalar(2))), tensor.Tensor(stats.Reduce(tensor.ToTensor(y), stats.StatSem, 1))`},
		{`# s := sum(a, 1)`, `s := tensor.Tensor(stats.Reduce(tensor.ToTensor(a), stats.StatSum, 1))`},
		{`# m := max(a, b)`, `m := tensor.Tensor(tmath.Max(tensor.ToTensor(a), tensor.ToTensor(b)))`},
		{`# m := mean(dt["mass"])`, `m := tensor.Tensor(stats.Reduce(tensor.ColumnByName(dt, "mass"), stats.StatMean))`},
		{`# h := hstack(a, b)`, `h := tensor.Tensor(tensor.HStack(a, b))`},
		{`# c := concatenate(1, a, b)`, `c := tensor.Tensor(tensor.Concatenate(1, a, b))`},
		{`# t := tile(a, 2, 3)`, `t := tensor.Tensor(tensor.Tile(tensor.ToTensor(a), 2, 3))`},
		{`# xs, ys := meshgrid(x, y)`, `xs, ys := tensor.Meshgrid(x, tensor.ToTensor(y))`},
		{`# srt := a[argsort(a[:, 0]), :]`, `srt := tensor.Tensor(tensor.AnySlice(tensor.ToTensor(a), tensor.ArgSort(tensor.AnySlice(tensor.ToTensor(a), tensor.FullAxis, 0)), tensor.FullAxis))`},
		{`# i := linalg.inv(a)`, `i := tensor.Tensor(matrix.Inverse(tensor.ToTensor(a)))`},
		{`# ix := argmax(a, 1)`, `ix := tensor.Tensor(tensor.ArgMax(tensor.ToTensor(a), 1))`},
		{`# p, l, u := linalg.lu(a)`, `p, l, u := matrix.LU(tensor.ToTensor(a))`},
		{`# q, r := linalg.qr(a)`, `q, r := matrix.QR(tensor.ToTensor(a))`},
		{`# e := eye(3)`, `e := tensor.Tensor(matrix.Identity(3))`},
		{`# c := clip(a, 0, 1)`, `c := tensor.Tensor(tmath.Clip(tensor.ToTensor(a), tensor.NewIntScalar(0), tensor.NewIntScalar(1)))`},
		{"# x := a + 1", `x := tensor.Tensor(tmath.Add(tensor.ToTensor(a), tensor.NewIntScalar(1)))`},
		{"# x = x * 4", `x = tmath.Mul(x, tensor.NewIntScalar(4))`},
		{"# a = x + y", `tensor.SetVar(&a, tmath.Add(x, tensor.ToTensor(y)))`},
		{"# a := x ** 2", `a := tensor.Tensor(tmath.Pow(x, tensor.NewIntScalar(2)))`},
		{"# a = -x", `a = tmath.Negate(x)`},
		{"# x @ a", `matrix.Mul(x, a)`},
		{"# x += 1", `tmath.AddAssign(x, tensor.NewIntScalar(1))`},
		{"# a := [1,2,3,4]", `a := tensor.Tensor(tensor.NewIntFromValues([]int{1,2,3,4}...))`},
		{"# a := [1.,2,3,4]", `a := tensor.Tensor(tensor.NewFloat64FromValues([]float64{1.,2,3,4}...))`},
		{"# a := [[1,2], [3,4]]", `a := tensor.Tensor(tensor.Reshape(tensor.NewIntFromValues([]int{1,2, 3,4}...), 2, 2))`},
		{`# U := [[1., 2.], [3., 4.]]`, `U := tensor.Tensor(tensor.Reshape(tensor.NewFloat64FromValues([]float64{1., 2., 3., 4.}...), 2, 2))`},
		{"# a.ndim", `tensor.NewIntScalar(a.NumDims())`},
		{"# ndim(a)", `tensor.NewIntScalar(a.NumDims())`},
		{"# x.shape", `tensor.NewIntFromValues(x.Shape().Sizes...)`},
		{"# x.T", `tensor.Transpose(x)`},
		{"# zeros(3, 4)", `tensor.NewFloat64(3, 4)`},
		{"# full(5.5, 3, 4)", `tensor.NewFloat64Full(5.5, 3, 4)`},
		{"# zeros(sh)", `tensor.NewFloat64(tensor.ToInts(sh)...)`},
		{"# arange(36)", `tensor.NewIntRange(36)`},
		{"# arange(36, 0, -1)", `tensor.NewIntRange(36, 0, -1)`},
		{"# linspace(0, 5, 6, true)", `tensor.NewFloat64SpacedLinear(tensor.NewIntScalar(0), tensor.NewIntScalar(5), 6, true)`},
		{"# reshape(x, 6, 6)", `tensor.Reshape(x, 6, 6)`},
		{"# reshape(x, [6, 6])", `tensor.Reshape(x, 6, 6)`},
		{"# reshape(x, sh)", `tensor.Reshape(x, tensor.ToInts(sh)...)`},
		{"# reshape(arange(36), 6, 6)", `tensor.Reshape(tensor.NewIntRange(36), 6, 6)`},
		{"# a.reshape(6, 6)", `tensor.Reshape(a, 6, 6)`},
		{"# a[1, 2]", `tensor.AnySlice(a, 1, 2)`},
		{"# a[:, 2]", `tensor.AnySlice(a, tensor.FullAxis, 2)`},
		{"# a[1:3:1, 2]", `tensor.AnySlice(a, tensor.Slice{Start: 1, Stop: 3, Step: 1}, 2)`},
		{"# a[::-1, 2]", `tensor.AnySlice(a, tensor.Slice{Step: -1}, 2)`},
		{"# a[:3, 2]", `tensor.AnySlice(a, tensor.Slice{Stop: 3}, 2)`},
		{"# a[2:, 2]", `tensor.AnySlice(a, tensor.Slice{Start: 2}, 2)`},
		{"# a[2:, 2, newaxis]", `tensor.AnySlice(a, tensor.Slice{Start: 2}, 2, tensor.NewAxis)`},
		{"# a[..., 2:]", `tensor.AnySlice(a, tensor.Ellipsis, tensor.Slice{Start: 2})`},
		{"# a[:, 2] = b", `tmath.Assign(tensor.AnySlice(a, tensor.FullAxis, 2), tensor.ToTensor(b))`},
		{"# a[:, 2] += b", `tmath.AddAssign(tensor.AnySlice(a, tensor.FullAxis, 2), tensor.ToTensor(b))`},
		{"# cos(a)", `tmath.Cos(a)`},
		{"# stats.Mean(a)", `stats.Mean(a)`},
		{"# (stats.Mean(a))", `(stats.Mean(a))`},
		{"# stats.Mean(reshape(a,36))", `stats.Mean(tensor.Reshape(a,36))`},
		{"# z = a[1:5,1:5] - stats.Mean(ra)", `tensor.SetVar(&z, tmath.Sub(tensor.AnySlice(a, tensor.Slice{Start: 1, Stop: 5},tensor.Slice{Start: 1, Stop: 5}), stats.Mean(tensor.ToTensor(ra))))`},
		{"# metric.Matrix(metric.Cosine, a)", `metric.Matrix(metric.Cosine, a)`},
		{"# a > 5", `tmath.Greater(a, tensor.NewIntScalar(5))`},
		{"# !a", `tmath.Not(a)`},
		{"# a[a > 5]", `tensor.AnySlice(a, tmath.Greater(a, tensor.NewIntScalar(5)))`},
		{"# a[a > 5].flatten()", `tensor.Flatten(tensor.AnySlice(a, tmath.Greater(a, tensor.NewIntScalar(5))))`},
		{"# a[:3, 2].copy()", `tensor.Clone(tensor.AnySlice(a, tensor.Slice{Stop: 3}, 2))`},
		{"# a[:3, 2].reshape(4,2)", `tensor.Reshape(tensor.AnySlice(a, tensor.Slice{Stop: 3}, 2), 4,2)`},
		{"# a > 5 || a < 1", `tmath.Or(tmath.Greater(a, tensor.NewIntScalar(5)), tmath.Less(a, tensor.NewIntScalar(1)))`},
		{"# fmt.Println(a)", `fmt.Println(a)`},
		{"# }", `}`},
		{"# if a[1,2] == 2 {", `if tensor.ToBool(tmath.Equal(tensor.AnySlice(a, 1,2), tensor.NewIntScalar(2))) {`},
		{"# for i := 0; i < 3; i++ {", `for i := 0; i < 3; i++ {`},
		{"# for i, v := range a {", `for i, v := range tensor.Iter(a) {`},
		{`# x := get("item")`, `x := tensor.Tensor(tensorfs.Get("item"))`},
		{`# set("item", x)`, `tensorfs.Set("item", x)`},
		{`# set("item", 5)`, `tensorfs.Set("item", tensor.NewIntScalar(5))`},
		{`fmt.Println(#zeros(3,4)#)`, `fmt.Println(tensor.NewFloat64(3,4))`},
		{"# totalTime := 100", `totalTime := tensor.Tensor(tensor.NewIntScalar(100))`},
		{"# driver := zeros(100)", `driver := tensor.Tensor(tensor.NewFloat64(100))`},
	}

	st := NewState()
	st.MathRecord = false
	for _, test := range tests {
		o := transpileLine(st, test.i)
		st.ResetDepth() // some only start a block
		assert.Equal(t, test.e, o, test.i)
	}
}

// TestMathGo tests math mode with plain Go code and Go values, in a
// sequence of lines, as math mode knows the kinds of the variables
// that the lines before declare: n and tau are Go, x is unknown,
// and a is a tensor.
func TestMathGo(t *testing.T) {
	tests := []exIn{
		{"n := 10", `n := 10`},
		{"tau := 0.5", `tau := 0.5`},
		{"x := f()", `x := f()`},
		{"##", ``},
		{"var y float64", `var y float64`},
		{"a := zeros(n)", `a := tensor.Tensor(tensor.NewFloat64(n))`},
		{"y = a[0] * tau", `tensor.SetVar(&y, tmath.Mul(tensor.AnySlice(a, 0), tensor.ToTensor(tau)))`},
		{"y += tau", `y += tau`},
		{"z := a * tau", `z := tensor.Tensor(tmath.Mul(a, tensor.ToTensor(tau)))`},
		{"c := a * x", `c := tensor.Tensor(tmath.Mul(a, tensor.ToTensor(x)))`},
		{"for i := range n {", `for i := range n {`},
		{"a[i] = i * tau", `tmath.Assign(tensor.AnySlice(a, i), tmath.Mul(tensor.ToTensor(i), tensor.ToTensor(tau)))`},
		{"a[i] = float64(i) * tau", `tmath.Assign(tensor.AnySlice(a, i), tensor.ToTensor(float64(i) * tau))`},
		{"j := i * 2 + 1", `j := i * 2 + 1`},
		{"g := i * 0.5", `g := tensor.Tensor(tmath.Mul(tensor.ToTensor(i), tensor.NewFloat64Scalar(0.5)))`},
		{"y += i", `tmath.AddAssignVar(&y, i)`},
		{"y += tau * 2", `y += tau * 2`},
		{"if i < j {", `if i < j {`},
		{"}", `}`},
		{"if i < y {", `if tensor.ToBool(tmath.Less(tensor.ToTensor(i), tensor.ToTensor(y))) {`},
		{"}", `}`},
		{"}", `}`},
		{"for i, v := range a {", `for i, v := range tensor.Iter(a) {`},
		{"for i, v := range [1., 2.] {", `for i, v := range tensor.Iter(tensor.NewFloat64FromValues([]float64{1., 2.}...)) {`},
		{"y += v", `tmath.AddAssignVar(&y, v)`}, // v is a scalar tensor of tensor.Iter
		{"}", `}`},
		{"for i := 0; i < n; i++ {", `for i := 0; i < n; i++ {`},
		{"}", `}`},
		{"for y < 10 {", `for y < 10 {`},
		{"}", `}`},
		{"for a[0] < 10 {", `for tensor.ToBool(tmath.Less(tensor.AnySlice(a, 0), tensor.NewIntScalar(10))) {`},
		{"}", `}`},
		{"switch {", `switch {`},
		{"case a[0] > 1:", `case tensor.ToBool(tmath.Greater(tensor.AnySlice(a, 0), tensor.NewIntScalar(1))):`},
		{"case y > 2: y = 0", `case y > 2: y = 0`},
		{"default:", `default:`},
		{"}", `}`},
		{"switch int(y) {", `switch int(y) {`},
		{"case 1, 2:", `case 1, 2:`},
		{"}", `}`},
		{"if y > 1 {", `if y > 1 {`},
		{"} else if a[0] > 1 {", `} else if tensor.ToBool(tmath.Greater(tensor.AnySlice(a, 0), tensor.NewIntScalar(1))) {`},
		{"} else {", `} else {`},
		{"}", `}`},
		{"k := int(a[1]) + 1", `k := tensor.ToInt(tensor.AnySlice(a, 1)) + 1`},
		{"b := float64(k) * 2", `b := float64(k) * 2`},
		{"s := []float64{1, 2}", `s := []float64{1, 2}`},
		{"s[0] = 3", `s[0] = 3`},
		{"s[1] = a[0]", `tensor.SetVar(&s[1], tensor.AnySlice(a, 0))`},
		{"s[0]++", `s[0]++`},
		{"w := s[1] * tau", `w := s[1] * tau`},
		{"q := tau", `q := tau`},
		{"q++", `q++`},
		{"x++", `tmath.AddAssignVar(&x, 1)`},
		{"x = a[0]", `tensor.SetVar(&x, tensor.AnySlice(a, 0))`},
		{"x *= 2", `tmath.MulAssignVar(&x, 2)`},
		{"##", ``},
	}
	st := NewState()
	st.MathRecord = false
	for _, test := range tests {
		o := transpileLine(st, test.i)
		assert.Equal(t, test.e, o, test.i)
	}
}

// TestMathGoFuncs tests math mode with the results of Go functions, whose
// type it does not know, struct fields, nil, and several variables, in a
// sequence of lines: a is a tensor, and best is a tensor variable.
func TestMathGoFuncs(t *testing.T) {
	tests := []exIn{
		{"##", ``},
		{"a := zeros(5)", `a := tensor.Tensor(tensor.NewFloat64(5))`},
		{"var best tensor.Tensor", `var best tensor.Tensor`},
		{"n := len(objs)", `n := tensor.Tensor(tensor.NewIntScalar(tensor.AnyLen(objs)))`},
		{"m := len(a)", `m := tensor.Tensor(tensor.NewIntScalar(a.Len()))`},
		{"root := makeTree(a)", `root := makeTree(a)`},
		{"b := root + 1", `b := tensor.Tensor(tmath.Add(tensor.ToTensor(root), tensor.NewIntScalar(1)))`},
		{"root = nil", `root = nil`},
		{"s := score(a[1:])", `s := score(tensor.AnySlice(a, tensor.Slice{Start: 1}))`},
		{"if best == nil || s > mc.Score {", `if best == nil || tensor.ToBool(tmath.Greater(tensor.ToTensor(s), tensor.ToTensor(mc.Score))) {`},
		{"if !(best != nil && a[0] > 1) {", `if !(best != nil && tensor.ToBool(tmath.Greater(tensor.AnySlice(a, 0), tensor.NewIntScalar(1)))) {`},
		{"mc.Score, best = s, clust", `mc.Score, best = s, tensor.ToTensor(clust)`},
		{"best, _ = a * 2, nil", `best, _ = tmath.Mul(a, tensor.NewIntScalar(2)), nil`},
		{"x, err := split(a * 2, 3)", `x, err := split(tmath.Mul(a, tensor.NewIntScalar(2)), 3)`},
		{"x, err = split(a[0], 3)", `x, err = split(tensor.AnySlice(a, 0), 3)`},
		{"rs := &result{}", `rs := &result{}`},
		{"d := rs.Data.max(0)", `d := tensor.Tensor(stats.Reduce(tensor.ToTensor(rs.Data), stats.StatMax, 0))`},
		{"e := rs.Data.T @ a", `e := tensor.Tensor(matrix.Mul(tensor.Transpose(tensor.ToTensor(rs.Data)), a))`},
		{"rs.Size = rs.Data.Len()", `rs.Size = rs.Data.Len()`},
		{`v := dir.Float64(nm + "_Mean")`, `v := dir.Float64(tensor.ConcatString(nm, "_Mean"))`},
		{`dir.Float64(mc.Layer + "_" + nm).Add(a)`, `dir.Float64(tensor.ConcatString(mc.Layer, "_", nm)).Add(a)`},
		{`record(a + "x", nm + x)`, `record(tmath.Add(a, tensor.NewStringScalar("x")), tmath.Add(tensor.ToTensor(nm), tensor.ToTensor(x)))`},
		{`w := get(nm + "_Mean")`, `w := tensor.Tensor(tensorfs.Get(tmath.Add(tensor.ToTensor(nm), tensor.NewStringScalar("_Mean"))))`},
		{"for _, st := range names {", `for _, st := range tensor.Iter(names) {`},
		{`record("x", ["a", "b"] + "c")`, `record("x", tmath.Add(tensor.NewStringFromValues([]string{"a", "b"}...), tensor.NewStringScalar("c")))`},
		{`fmt.Println(nm + "c")`, `fmt.Println(tmath.Add(tensor.ToTensor(nm), tensor.NewStringScalar("c")))`},
		{`record("x_" + st, a)`, `record(tensor.ConcatString("x_", st), a)`},
		{"}", `}`},
		{"sz := protos.shape[1]", `sz := tensor.Tensor(tensor.AnySlice(tensor.NewIntFromValues(tensor.ToTensor(protos).Shape().Sizes...), 1))`},
		{"##", ``},
	}
	st := NewState()
	st.MathRecord = false
	for _, test := range tests {
		o := transpileLine(st, test.i)
		assert.Equal(t, test.e, o, test.i)
	}
}

// tutorialBlock is Go code that makes plots, all in math mode, with a nested
// # expression, as in the compression tutorial of the docs.
const tutorialBlock = `##
for i := range x {
	v := U[:, i]
	fig2 := plot.New()
	pw := plotcore.NewPlot(fr).SetPlot(fig2)
	pw.Styler(func(s *styles.Style) {
		s.Min.Y.Dp(80)
	})
	plot.Styler(v, func(s *plot.Style) {
		s.Plot.Axis.On = false
		s.Range.SetMin(-0.5).SetMax(0.5)
	})
	plots.NewPointLine(fig2, v)
	plots.NewLine(fig2, #zeros(len(x))#)
}
##`

// TestMathBlock tests Go code with statements over many lines in a block of
// math mode, with the output on the same lines as the source.
func TestMathBlock(t *testing.T) {
	tests := []exIn{
		{tutorialBlock, `
for i := range tensor.Iter(x) {
	v := tensor.Tensor(tensor.AnySlice(tensor.ToTensor(U), tensor.FullAxis, i))
	fig2 := plot.New()
	pw := plotcore.NewPlot(fr).SetPlot(fig2)
	pw.Styler(func(s *styles.Style) {
		s.Min.Y.Dp(80)
	})
	plot.Styler(v, func(s *plot.Style) {
		tensor.SetVar(&s.Plot.Axis.On, false)
		s.Range.SetMin(-0.5).SetMax(0.5)
	})
	plots.NewPointLine(fig2, v)
	plots.NewLine(fig2, tensor.NewFloat64(tensor.ToInts(tensor.NewIntScalar(tensor.AnyLen(x)))...))
}
`},
		{"##\na := [\n\t[1, 2], // first\n\t[3, 4],\n]\nb := f(a,\n\t3)", `
a := tensor.Tensor(tensor.Reshape(tensor.NewIntFromValues([]int{
	1, 2, // first
	3, 4}...), 2, 2))

b := f(a,
	3)`},
		{"##\nx := g(1).\n\tAdd(2).\n\tName(\"a\")", `
x := g(1).
	Add(2).
	Name("a")`},
		{"##\nm.L[c] = append(m.L[c], 2)", "\nm.L[c] = append(m.L[c], 2)"},
		{"##\nm[\"a_\"+k] = v", "\ntensor.SetColumnByName(m, tensor.ConcatString(\"a_\", k), v)"},
		{"##\nf(x.i+1, len(s)-1, 2*time.Second)", "\nf(tensor.AsTypeOf(x.i, tmath.Add(tensor.ToTensor(x.i), tensor.NewIntScalar(1)), false), tensor.AsTypeOf(0, tmath.Sub(tensor.NewIntScalar(tensor.AnyLen(s)), tensor.NewIntScalar(1)), false), 2*time.Second)"},
		{"##\npi := get()\ny := pi", "\npi := tensor.Tensor(tensorfs.Get())\ny := tensor.Tensor(pi)"},
		{"##\nls := &list{}\nls.add(1)", "\nls := &list{}\nls.add(1)"},
		{"##\nsum := 0.0\ny := sum(a)", "\nsum := tensor.Tensor(tensor.NewFloat64Scalar(0.0))\ny := tensor.Tensor(stats.Reduce(tensor.ToTensor(a), stats.StatSum))"},
		{"##\nmax(a, b, 1)", "\ntmath.Max(tmath.Max(tensor.ToTensor(a), tensor.ToTensor(b)), tensor.NewIntScalar(1))"},
		{"##\nw := lg.Child(ix[0]).(core.Widget)", "\nw := lg.Child(tensor.AnySlice(tensor.ToTensor(ix), 0)).(core.Widget)"},
		{"##\nif err == io.EOF {\n}", "\nif tensor.AnyEqual(err, io.EOF) {\n}"},
		{"##\ncore.Bind[int](x)\nvar p atomic.Pointer[int]", "\ncore.Bind[int](x)\nvar p atomic.Pointer[int]"},
		{"func rep(s string, n int, t tensor.Tensor) {\n}\n##\nn := 3\nrep(\"a\", n, 2)", "rep := func(s string, n int, t tensor.Tensor) {\n}\n\nn := tensor.Tensor(tensor.NewIntScalar(3))\nrep(\"a\", tensor.ToInt(n), tensor.ToTensor(2))"},
	}
	for _, test := range tests {
		st := NewState()
		st.MathRecord = false
		st.TranspileCode(test.i)
		assert.Empty(t, st.Errors, test.i)
		assert.Equal(t, test.e, st.Code(), test.i)
	}
}

// TestMathFuncBody tests the bodies of function literals over lines in math
// mode, whose lines are transpiled one at a time, as any others are, so that
// they can be commands, or end math mode.
func TestMathFuncBody(t *testing.T) {
	tests := []exIn{
		{"##\nf(a, func() {\n\tcd data\n\ty := a * 2\n}, a * b)", `
f(a, func() {
	tensorfs.Chdir("data")
	y := tensor.Tensor(tmath.Mul(tensor.ToTensor(a), tensor.NewIntScalar(2)))
}, tmath.Mul(tensor.ToTensor(a), tensor.ToTensor(b)))`},
		{"##\nx := f(func(v tensor.Tensor) int {\n\tg(v, func() {\n\t\tls\n\t}, [1,\n\t\t2])\n\treturn v }, func(n int) {\n\tk := n + 1\n}, 3)\ny := x", `
x := f(func(v tensor.Tensor) int {
	g(v, func() {
		tensorfs.List()
	}, tensor.NewIntFromValues([]int{1,
		2}...))
	return tensor.ToInt(v) }, func(n int) {
	k := n + 1
}, 3)
y := x`},
		{"##\nm := map[string]func(){\n\t\"a\": func() {\n\t\tmkdir d\n\t},\n\t\"b\": g,\n}", `
m := map[string]func(){
	"a": func() {
		tensorfs.Mkdir("d")
	},
	"b": g,
}`},
		{"##\nf(func() {\n##\nls -l\n##\n\ty := -a\n}, -a)\nz := -a", `
f(func() {

goalrun.Run("ls", "-l")

	y := tensor.Tensor(tmath.Negate(tensor.ToTensor(a)))
}, tmath.Negate(tensor.ToTensor(a)))
z := tensor.Tensor(tmath.Negate(tensor.ToTensor(a)))`},
		{"# f(a * b, func() {\n\tls -l\n\ty := a * 2\n}, a * b)\nz := 2",
			`f(tmath.Mul(tensor.ToTensor(a), tensor.ToTensor(b)), func() {
	goalrun.Run("ls", "-l")
	y := a * 2
}, tmath.Mul(tensor.ToTensor(a), tensor.ToTensor(b)))
z := 2`},
		{"##\nif x := f(func() bool {\n\treturn a > b\n}); x {\n\ty := a\n} else if g(func() {\n\tcd\n}) {\n\ty := b\n}", `
if x := f(func() bool {
	return tensor.ToBool(tmath.Greater(tensor.ToTensor(a), tensor.ToTensor(b)))
}); tensor.ToBool(x) {
	y := a
} else if tensor.ToBool(g(func() {
	tensorfs.Chdir("")
})) {
	y := b
}`},
		// a raw string can have a line that starts with ##
		{"##\ns := f(`a\n## b\n`)", "\ns := f(`a\n## b\n`)"},
		// len of a Go slice is an int, converted where a tensor is needed
		{"##\nfunc f(s []string) {\n\tx := min(len(s), n)\n}", `
f := func(s []string) {
	x := tensor.Tensor(tmath.Min(tensor.ToTensor(len(s)), tensor.ToTensor(n)))
}`},
	}
	for _, test := range tests {
		// all at once, and by line, as in an interactive shell
		for _, code := range [][]string{{test.i}, strings.Split(test.i, "\n")} {
			st := NewState()
			st.MathRecord = false
			for _, c := range code {
				st.TranspileCode(c)
			}
			assert.Equal(t, 0, st.TotalDepth(), test.i)
			assert.Empty(t, st.Errors, test.i)
			assert.Equal(t, test.e, st.Code(), test.i)
		}
	}
	// an error in a body, and one in the statement after it, are at their lines
	st := NewState()
	st.TranspileCode("##\nf(func() {\n\ty := 2 + / 3\n}, 2 + / 3)")
	if assert.Len(t, st.Errors, 2) {
		assert.Contains(t, st.Errors[0].Error(), "3:11:")
		assert.Contains(t, st.Errors[1].Error(), "4:8:")
	}
	// code that ends in a body
	st = NewState()
	st.TranspileCode("##\nf(func() {\n\ty := 2")
	assert.Greater(t, st.TotalDepth(), 0)
	assert.Contains(t, st.UnclosedError().Error(), "2:10:")
}

// TestMathBlockErrors tests the position of errors in statements over lines.
func TestMathBlockErrors(t *testing.T) {
	st := NewState()
	st.TranspileCode("##\nx := f(1,\n\t2 + / 3)\n")
	if assert.NotEmpty(t, st.Errors) {
		assert.Contains(t, st.Errors[0].Error(), "3:6:")
	}
	st = NewState()
	st.TranspileCode("##\nx := f(1,\n\t2,")
	assert.Greater(t, st.TotalDepth(), 0, "more lines are needed")
	st.TranspileCode("\t3)")
	assert.Equal(t, 0, st.TotalDepth())
	assert.Empty(t, st.Errors)
}

// TestBackslashLiteral tests that a backslash is the path separator with
// [BackslashLiteral] (Windows), unless it escapes a char that the shell
// gives a meaning.
func TestBackslashLiteral(t *testing.T) {
	defer func(b bool) { BackslashLiteral = b }(BackslashLiteral)
	BackslashLiteral = true
	words := []wexIn{
		{`cd cmd\goal`, false, []string{`cd`, `cmd\goal`}},
		{`cd cmd\`, false, []string{`cd`, `cmd\`}},
		{`ls C:\Users\me`, false, []string{`ls`, `C:\Users\me`}},
		{`ls \\server\share`, false, []string{`ls`, `\\server\share`}},
		{`ls My\ Documents\a\ b.txt`, false, []string{`ls`, `My Documents\a b.txt`}},
		{`ls a\\$x`, false, []string{`ls`, `a\$x`}},
		{`echo "a\tb"`, false, []string{`echo`, `"a\tb"`}},
	}
	for _, test := range words {
		o, err := ExecWords(test.i)
		assert.NoError(t, err)
		assert.Equal(t, test.e, o, test.i)
	}
	st := NewState()
	assert.Equal(t, `goalrun.Run("cd", "cmd\\goal")`, transpileLine(st, `cd cmd\goal`))
}

// TestGoVsExec tests the lines that are Go code, not commands, in
// contexts that made them commands before.
func TestGoVsExec(t *testing.T) {
	tests := []exIn{
		// a var or type declaration in a function ends on its line, so the
		// commands after it are commands
		{"func f() {\n\tvar b bytes.Buffer\n\tkubectl -n {ns} apply -f {mf}\n}",
			"func f() {\n\tvar b bytes.Buffer\n\tgoalrun.Run(\"kubectl\", \"-n\", ns, \"apply\", \"-f\", mf)\n}"},
		{"func f() {\n\ttype T struct {\n\t\tA int\n\t}\n\tls\n}",
			"func f() {\n\ttype T struct {\n\t\tA int\n\t}\n\tgoalrun.Run(\"ls\")\n}"},
		{"func f() {\n\tvar (\n\t\ta = 1\n\t)\n\tls\n}",
			"func f() {\n\tvar (\n\t\ta = 1\n\t)\n\tgoalrun.Run(\"ls\")\n}"},
		// a line that continues a Go expression is Go, even if it starts
		// with a string
		{"func f() {\n\ts := \"a\" +\n\t\t\"b\"\n\tg(x, // c\n\t\t\"c\")\n\tls\n}",
			"func f() {\n\ts := \"a\" +\n\t\t\"b\"\n\tg(x, // c\n\t\t\"c\")\n\tgoalrun.Run(\"ls\")\n}"},
		// as are string elements of a composite literal
		{"func f() {\n\tl := []string{\n\t\t\"a\",\n\t\t\"b: \" + x,\n\t}\n\tm := map[string]int{\n\t\t\"a\": 1,\n\t}\n}",
			"func f() {\n\tl := []string{\n\t\t\"a\",\n\t\t\"b: \" + x,\n\t}\n\tm := map[string]int{\n\t\t\"a\": 1,\n\t}\n}"},
		// but a line that starts with a string is a command after a block
		{"func f() {\n\tif x {\n\t\t\"./my cmd\" -v\n\t}\n}",
			"func f() {\n\tif x {\n\t\tgoalrun.Run(\"./my cmd\", \"-v\")\n\t}\n}"},
		// a raw string over lines is one string, in the lines of the source
		{"func f() {\n\ts := `a: b\n  - {c: d}\n` + x\n\tls\n}",
			"func f() {\n\ts := `a: b\n  - {c: d}\n` + x\n\tgoalrun.Run(\"ls\")\n}"},
		{"const m = `a\n\"b\" c\n`\nls",
			"const m = `a\n\"b\" c\n`\ngoalrun.Run(\"ls\")"},
		{"x := $echo `a\nb`$\nls",
			"x := goalrun.Output(\"echo\", `a\nb`)\ngoalrun.Run(\"ls\")"},
	}
	for _, test := range tests {
		st := NewState()
		st.MathRecord = false
		st.FuncToVar = false
		st.TranspileCode(test.i)
		o := st.Code()
		assert.Equal(t, test.e, o, test.i)
		// the Go code has the lines of the source
		assert.Equal(t, strings.Count(test.i, "\n"), strings.Count(o, "\n"), test.i)
	}
}
