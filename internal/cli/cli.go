package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	lockMode    = "--internal-lockscreen"
	sidecarMode = "--internal-sidecar"
)

type app struct {
	ctx                 context.Context
	version, self, home string
	out, err            io.Writer
	command             func(context.Context, string, ...string) *exec.Cmd
	handled             bool
	sleep               func(time.Duration)
}

func Main(version string, args []string) int {
	// A child must stay on the parent's binary even if current changes.
	if len(args) > 0 && (args[0] == lockMode || args[0] == sidecarMode) {
		return native(args[0], args[1:])
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "omcli: cannot resolve executable path")
		return 1
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, "omcli: cannot resolve executable path")
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	a := &app{ctx: ctx, version: version, self: exe, home: os.Getenv("HOME"), out: os.Stdout, err: os.Stderr, command: exec.CommandContext, sleep: time.Sleep}
	if path := a.delegate(); path != "" {
		if err := syscall.Exec(path, append([]string{path}, args...), delegationEnv()); err != nil {
			return a.fail("cannot start user-level omcli")
		}
	}
	code := a.route(args)
	if ctx.Err() != nil {
		return 130
	}
	return code
}

func (a *app) fail(text string) int {
	a.handled = true
	fmt.Fprintln(a.err, "omcli:", text)
	return 1
}

func sanitized(env []string) []string {
	return slices.DeleteFunc(env, func(v string) bool {
		return strings.HasPrefix(v, "SENTRY_DSN=") || strings.HasPrefix(v, "SENTRY_AUTH_TOKEN=")
	})
}

func delegationEnv() []string {
	env := slices.DeleteFunc(sanitized(os.Environ()), func(v string) bool {
		return strings.HasPrefix(v, "OMCLI_USE_BUNDLED=") || os.Getenv("SENTRY_DSN") != "" && strings.HasPrefix(v, "OMCLI_SENTRY_DISABLED=")
	})
	// Never fall back to another project's file when a one-shot DSN was supplied.
	if os.Getenv("SENTRY_DSN") != "" {
		env = append(env, "OMCLI_SENTRY_DISABLED=1")
	}
	return append(env, "OMCLI_USE_BUNDLED=1")
}

func (a *app) cmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := a.command(ctx, name, args...)
	c.Env = sanitized(c.Environ())
	c.WaitDelay = time.Second
	return c
}

func status(err error) int {
	if err == nil {
		return 0
	}
	var e *exec.ExitError
	if !errors.As(err, &e) {
		return 127
	}
	if s, ok := e.Sys().(syscall.WaitStatus); ok && s.Signaled() {
		return 128 + int(s.Signal())
	}
	return e.ExitCode()
}
func (a *app) invoke(name string, args ...string) int {
	c := a.cmd(a.ctx, name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, a.out, a.err
	return status(c.Run())
}
func (a *app) capture(name string, args ...string) (string, int) {
	var buf bytes.Buffer
	c := a.cmd(a.ctx, name, args...)
	c.Stdout = &buf
	err := c.Run()
	return strings.TrimRight(buf.String(), "\n"), status(err)
}
func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}
func first(args []string, fallback string) string {
	if len(args) == 0 || args[0] == "" {
		return fallback
	}
	return args[0]
}
func help(s string) bool { return s == "help" || s == "-h" || s == "--help" }
func (a *app) route(args []string) int {
	name := first(args, "help")
	if len(args) > 0 {
		args = args[1:]
	}
	if help(name) {
		if len(args) > 0 {
			return a.fail("help does not accept arguments")
		}
		fmt.Fprintln(a.out, usage["main"])
		return 0
	}
	if name == "version" || name == "-v" || name == "--version" {
		if len(args) > 0 {
			return a.fail("version does not accept arguments")
		}
		fmt.Fprintln(a.out, "omcli", a.version)
		return 0
	}
	text, known := usage[name]
	if !known || name == "main" {
		fmt.Fprintln(a.err, usage["main"])
		return a.fail("unknown command: " + name)
	}
	if name == "update" && len(args) > 1 {
		return a.fail("update accepts at most one option")
	}
	if name == "sentry" && len(args) > 1 {
		return a.fail("sentry accepts at most one command")
	}
	sub := first(args, "help")
	if name == "update" {
		sub = first(args, "install")
	}
	if name == "lockscreen" {
		sub = first(args, "lock")
	}
	if len(args) > 0 {
		args = args[1:]
	}
	if help(sub) {
		if len(args) > 0 {
			return a.fail(name + " help does not accept arguments")
		}
		fmt.Fprintln(a.out, text)
		return 0
	}
	switch name {
	case "sentry":
		return a.sentry(sub)
	case "update":
		if sub == "install" || sub == "--beta" {
			op := "update.install"
			if sub == "--beta" {
				op = "update.beta"
			}
			return a.report(op, func() int { return a.update(sub) })
		}
		return a.update(sub)
	case "lockscreen":
		if sub == "--method" {
			args = append([]string{sub}, args...)
			sub = "lock"
		}
		if sub == "status" || sub == "doctor" || sub == "lock" {
			return a.lockscreen(sub, args)
		}
	case "sidecar":
		if sub == "list" || sub == "connect" || sub == "disconnect" {
			if sub == "list" && len(args) > 0 {
				return a.fail("sidecar list does not accept arguments")
			}
			if len(args) > 1 {
				return a.fail("sidecar " + sub + " accepts at most one device")
			}
			run := func() int { return a.invoke(a.self, append([]string{sidecarMode, sub}, args...)...) }
			if sub == "list" {
				return run()
			}
			return a.report("sidecar."+sub, run)
		}
	case "ncdu":
		switch sub {
		case "read", "dump", "list", "prune":
			return a.ncdu(sub, args)
		}
	case "iphone":
		if sub == "ssh" {
			return a.iphone(args)
		}
	case "codex":
		if sub == "recover" {
			if len(args) > 0 {
				return a.fail("codex does not accept arguments")
			}
			return a.report("codex.recover", a.recoverLocks)
		}
	}
	fmt.Fprintln(a.err, text)
	return a.fail("unknown " + name + " command: " + sub)
}
