// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goal

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/exec"
	"cogentcore.org/core/base/logx"
	"cogentcore.org/core/base/sshclient"
	"cogentcore.org/core/base/stringsx"
	"github.com/mitchellh/go-homedir"
)

// InstallBuiltins adds the builtin goal commands to [Goal.Builtins].
func (gl *Goal) InstallBuiltins() {
	gl.Builtins = make(map[string]func(cmdIO *exec.CmdIO, args ...string) error)
	gl.Builtins["cd"] = gl.Cd
	gl.Builtins["pwd"] = gl.Pwd
	gl.Builtins["exit"] = gl.Exit
	gl.Builtins["jobs"] = gl.JobsCmd
	gl.Builtins["kill"] = gl.Kill
	gl.Builtins["set"] = gl.Set
	gl.Builtins["unset"] = gl.Unset
	gl.Builtins["add-path"] = gl.AddPath
	gl.Builtins["which"] = gl.Which
	gl.Builtins["source"] = gl.Source
	gl.Builtins["gossh"] = gl.GoSSH
	gl.Builtins["scp"] = gl.Scp
	gl.Builtins["debug"] = gl.Debug
	gl.Builtins["history"] = gl.History
}

// Cd changes the current directory.
func (gl *Goal) Cd(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) > 1 {
		return fmt.Errorf("no more than one argument can be passed to cd")
	}
	dir := ""
	if len(args) == 1 {
		dir = args[0]
	}
	dir, err := homedir.Expand(dir)
	if err != nil {
		return err
	}
	if dir == "" {
		dir, err = homedir.Dir()
		if err != nil {
			return err
		}
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	err = os.Chdir(dir)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			return fmt.Errorf("cd: %s: %w", dir, pe.Err)
		}
		return err
	}
	gl.Config.Dir = dir
	return nil
}

// Pwd prints the current directory, as set by [Goal.Cd], with any symbolic
// links in it resolved if the -P option is given. It is a builtin because
// Windows does not have a pwd program.
func (gl *Goal) Pwd(cmdIO *exec.CmdIO, args ...string) error {
	physical := false
	for _, a := range args {
		switch a {
		case "-P":
			physical = true
		case "-L":
			physical = false
		default:
			return fmt.Errorf("pwd: invalid argument: %s", a)
		}
	}
	dir := gl.Config.Dir
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("pwd: %w", err)
		}
		dir = wd
	}
	if physical {
		pd, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return fmt.Errorf("pwd: %w", err)
		}
		dir = pd
	}
	cmdIO.Println(dir)
	return nil
}

// Exit exits the shell.
func (gl *Goal) Exit(cmdIO *exec.CmdIO, args ...string) error {
	os.Exit(0)
	return nil
}

// Set sets the given environment variable to the given value.
func (gl *Goal) Set(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) != 2 {
		return fmt.Errorf("expected two arguments, got %d", len(args))
	}
	val := args[1]
	if strings.Count(val, ":") > 1 || strings.Contains(val, "~") {
		vl := stringsx.UniqueList(strings.Split(val, ":"))
		vl = AddHomeExpand([]string{}, vl...)
		val = strings.Join(vl, ":")
	}

	err := os.Setenv(args[0], val)
	if runtime.GOOS == "darwin" {
		gl.Config.RunIO(cmdIO, "/bin/launchctl", "setenv", args[0], val)
	}
	return err
}

// Unset un-sets the given environment variable.
func (gl *Goal) Unset(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) != 1 {
		return fmt.Errorf("expected one argument, got %d", len(args))
	}
	err := os.Unsetenv(args[0])
	if runtime.GOOS == "darwin" {
		gl.Config.RunIO(cmdIO, "/bin/launchctl", "unsetenv", args[0])
	}
	return err
}

// JobsCmd is the builtin jobs command
func (gl *Goal) JobsCmd(cmdIO *exec.CmdIO, args ...string) error {
	gl.jobsMu.Lock()
	defer gl.jobsMu.Unlock()
	for i, jb := range gl.Jobs {
		cmdIO.Printf("[%d]  %s\n", i+1, jb.Doc)
	}
	return nil
}

// Kill kills a job by job number or PID.
// Just expands the job id expressions %n into PIDs and calls system kill.
func (gl *Goal) Kill(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) == 0 {
		return fmt.Errorf("goal kill: expected at least one argument")
	}
	gl.JobIDExpand(args)
	gl.Config.RunIO(cmdIO, "kill", args...)
	return nil
}

// Fg foregrounds a job by job number
func (gl *Goal) Fg(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) != 1 {
		return fmt.Errorf("goal fg: requires exactly one job id argument")
	}
	jid := args[0]
	exp := gl.JobIDExpand(args)
	if exp != 1 {
		return fmt.Errorf("goal fg: argument was not a job id in the form %%n")
	}
	jno, _ := strconv.Atoi(jid[1:]) // guaranteed good
	gl.jobsMu.Lock()
	job := gl.Jobs[jno-1] // in range, as JobIDExpand expanded it
	gl.jobsMu.Unlock()
	cmdIO.Printf("foregrounding job [%d]\n", jno)
	_ = job
	// todo: the problem here is we need to change the stdio for running job
	// job.Cmd.Wait() // wait
	// * probably need to have wrapper StdIO for every exec so we can flexibly redirect for fg, bg commands.
	// * likewise, need to run everything effectively as a bg job with our own explicit Wait, which we can then communicate with to move from fg to bg.

	return nil
}

// AddHomeExpand adds given strings to the given list of strings,
// expanding any ~ symbols with the home directory,
// and returns the updated list.
func AddHomeExpand(list []string, adds ...string) []string {
	for _, add := range adds {
		add, err := homedir.Expand(add)
		errors.Log(err)
		has := false
		for _, s := range list {
			if s == add {
				has = true
			}
		}
		if !has {
			list = append(list, add)
		}
	}
	return list
}

// AddPath adds the given path(s) to $PATH.
func (gl *Goal) AddPath(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) == 0 {
		return fmt.Errorf("goal add-path expected at least one argument")
	}
	path := os.Getenv("PATH")
	ps := strings.Split(path, ":")
	ps = stringsx.UniqueList(ps)
	ps = AddHomeExpand(ps, args...)
	path = strings.Join(ps, ":")
	err := os.Setenv("PATH", path)
	// if runtime.GOOS == "darwin" {
	//    this is what would be required to work:
	//		sudo launchctl config user path $PATH -- the following does not work:
	// 	gl.Config.RunIO(cmdIO, "/bin/launchctl", "setenv", "PATH", path)
	// }
	return err
}

// Which reports the executable associated with the given command.
// Processes builtins and commands, and if not found, then passes on
// to exec which.
func (gl *Goal) Which(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) != 1 {
		return fmt.Errorf("goal which: requires one argument")
	}
	cmd := args[0]
	if _, hasCmd := gl.Commands[cmd]; hasCmd {
		cmdIO.Println(cmd, "is a user-defined command")
		return nil
	}
	if _, hasBlt := gl.Builtins[cmd]; hasBlt {
		cmdIO.Println(cmd, "is a goal builtin command")
		return nil
	}
	gl.Config.RunIO(cmdIO, "which", args...)
	return nil
}

// Source loads and evaluates the given file(s)
func (gl *Goal) Source(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) == 0 {
		return fmt.Errorf("goal source: requires at least one argument")
	}
	for _, fn := range args {
		gl.TranspileCodeFromFile(fn)
	}
	// note that we do not execute the file -- just loads it in
	return nil
}

// GoSSH manages SSH connections, which are referenced by the @name
// identifier.  It handles the following cases:
//   - @name -- switches to using given host for all subsequent commands
//   - host [name] -- connects to a server specified in first arg and switches
//     to using it, with optional name instead of default sequential number.
//   - close -- closes all open connections, or the specified one
func (gl *Goal) GoSSH(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) < 1 {
		return fmt.Errorf("gossh: requires at least one argument")
	}
	cmd := args[0]
	var err error
	host := ""
	name := fmt.Sprintf("%d", 1+len(gl.SSHClients))
	con := false
	switch {
	case cmd == "close":
		gl.CloseSSH()
		return nil
	case cmd == "@" && len(args) == 2:
		name = args[1]
	case strings.HasPrefix(cmd, "@") && len(args) == 1: // gossh @name: the default host
		name = cmd[1:]
	case len(args) == 2:
		con = true
		host = args[0]
		name = args[1]
	default:
		con = true
		host = args[0]
	}
	if con {
		cl := sshclient.NewClient(gl.SSH)
		err = cl.Connect(host)
		if err != nil {
			return err
		}
		gl.SSHClients[name] = cl
		gl.SSHActive = name
	} else {
		if name == "0" {
			gl.SSHActive = ""
		} else {
			gl.SSHActive = name
			cl := gl.ActiveSSH()
			if cl == nil {
				err = fmt.Errorf("goal: ssh connection named: %q not found", name)
			}
		}
	}
	return err
}

// Scp copies files between hosts, as cp -r does: scp source... destination,
// where a path on a remote host connected with gossh is @name:path (with
// @name: for its current directory), and a path on the local host is just
// the path, or @0:path. A source can have wildcards, as in @name:*.tsv, and
// directories are copied with their contents. The sources are copied into
// the destination if it is a directory (or ends with a /, or there are
// several sources), with their own names, as in scp @name:file.tsv .
// It uses the connections of gossh, through SFTP, and shows its progress
// if its output is a terminal.
func (gl *Goal) Scp(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) < 2 {
		return fmt.Errorf("scp: requires a source and a destination: scp source... destination")
	}
	locs := make([]sshclient.Location, len(args))
	for i, a := range args {
		loc, err := gl.scpLocation(a)
		if err != nil {
			return err
		}
		locs[i] = loc
	}
	ctx := gl.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	n := len(locs)
	return sshclient.CopyProgress(ctx, scpProgress(cmdIO.Out), locs[n-1], locs[:n-1]...)
}

// scpLocation returns the location of the given argument of [Goal.Scp]:
// @name:path on the host of the given gossh connection, or a local path,
// which can also be @0:path.
func (gl *Goal) scpLocation(arg string) (sshclient.Location, error) {
	if !strings.HasPrefix(arg, "@") {
		return sshclient.Location{Path: arg}, nil
	}
	host, p, ok := strings.Cut(arg[1:], ":")
	if !ok {
		return sshclient.Location{}, fmt.Errorf("scp: %s: a path on a host is @name:path", arg)
	}
	if host == "0" {
		return sshclient.Location{Path: p}, nil
	}
	cl, err := gl.SSHByHost(host)
	if err != nil {
		return sshclient.Location{}, fmt.Errorf("scp: %w", err)
	}
	return sshclient.Location{Client: cl, Path: p}, nil
}

// Debug changes log level
func (gl *Goal) Debug(cmdIO *exec.CmdIO, args ...string) error {
	if len(args) == 0 {
		if logx.UserLevel == slog.LevelDebug {
			logx.UserLevel = slog.LevelInfo
		} else {
			logx.UserLevel = slog.LevelDebug
		}
	}
	if len(args) == 1 {
		lev := args[0]
		if lev == "on" || lev == "true" || lev == "1" {
			logx.UserLevel = slog.LevelDebug
		} else {
			logx.UserLevel = slog.LevelInfo
		}
	}
	return nil
}

// History shows history
func (gl *Goal) History(cmdIO *exec.CmdIO, args ...string) error {
	n := len(gl.Hist)
	nh := n
	if len(args) == 1 {
		an, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("history: error parsing number of history items: %q, error: %s", args[0], err.Error())
		}
		nh = min(n, an)
	} else if len(args) > 1 {
		return fmt.Errorf("history: uses at most one argument")
	}
	for i := n - nh; i < n; i++ {
		cmdIO.Printf("%d:\t%s\n", i, gl.Hist[i])
	}
	return nil
}
