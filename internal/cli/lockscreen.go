package cli

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func (a *app) lockscreen(sub string, args []string) int {
	method := "auto"
	if sub != "lock" && len(args) > 0 {
		return a.fail("lockscreen " + sub + " does not accept arguments")
	}
	if len(args) > 0 {
		if args[0] != "--method" {
			a.fail("lockscreen lock expects --method METHOD")
			return 2
		}
		if len(args) != 2 {
			a.fail("lockscreen lock expects exactly one method")
			return 2
		}
		method = args[1]
		switch method {
		case "auto", "direct", "agent", "display-sleep", "hotkey":
		default:
			a.fail("unknown lockscreen method: " + method)
			return 2
		}
	}
	if sub != "lock" {
		if sub == "doctor" {
			return a.doctor()
		}
		return a.invoke(a.self, lockMode, "status")
	}
	return a.report("lockscreen.lock", func() int {
		switch _, code := a.capture(a.self, lockMode, "status"); code {
		case 0:
			fmt.Fprintln(a.out, "screen is already locked")
			return 0
		case 1:
		default:
			a.fail("cannot determine the current lock-screen state")
			return 3
		}
		if method != "auto" {
			return a.tryLock(method)
		}
		first := "agent"
		if a.manager() == "Aqua" {
			first = "direct"
		}
		if a.tryLock(first) == 0 {
			return 0
		}
		if a.ctx.Err() == nil && a.immediate() && a.tryLock("display-sleep") == 0 {
			return 0
		}
		return a.fail("all automatic lock methods failed")
	})
}
func (a *app) manager() string {
	m, code := a.capture("/bin/launchctl", "managername")
	if code != 0 {
		return "unknown"
	}
	return m
}
func (a *app) console(format string) string {
	v, code := a.capture("/usr/bin/stat", "-f", format, "/dev/console")
	if code != 0 {
		return "unknown"
	}
	return v
}
func (a *app) immediate() bool {
	b, _ := a.cmd(a.ctx, "/usr/sbin/sysadminctl", "-screenLock", "status").CombinedOutput()
	return bytes.Contains(b, []byte("delay is immediate"))
}
func (a *app) doctor() int {
	state, _ := a.capture(a.self, lockMode, "status")
	if state != "locked" && state != "unlocked" {
		state = "unknown"
	}
	uid, user := a.console("%u"), a.console("%Su")
	fmt.Fprintf(a.out, "state=%s\nsession=%s\nconsole_user=%s\nconsole_uid=%s\n", state, a.manager(), user, uid)
	_, code := a.capture("/bin/launchctl", "print", "gui/"+uid)
	available := map[bool]string{true: "available", false: "unavailable"}
	delay := "not-immediate-or-unknown"
	if a.immediate() {
		delay = "immediate"
	}
	fmt.Fprintf(a.out, "gui_domain=%s\nscreen_lock_delay=%s\ndisplay-sleep=%s\n", available[code == 0], delay, available[executable("/usr/bin/pmset")])
	return a.invoke(a.self, lockMode, "capabilities")
}
func (a *app) tryLock(method string) int {
	var code int
	switch method {
	case "display-sleep":
		if !a.immediate() {
			a.fail("display-sleep requires an immediate screen-lock delay")
			return 3
		}
		if a.invoke("/usr/bin/pmset", "displaysleepnow") != 0 {
			return 3
		}
	case "agent":
		code = a.agent("direct")
	case "hotkey":
		if a.manager() != "Aqua" {
			code = a.agent("hotkey")
		} else {
			code = a.invoke(a.self, lockMode, method)
		}
	case "direct":
		code = a.invoke(a.self, lockMode, method)
	default:
		return 2
	}
	if code != 0 {
		return code
	}
	for i := 0; i < 60; i++ {
		if a.ctx.Err() != nil {
			return 130
		}
		if _, rc := a.capture(a.self, lockMode, "status"); rc == 0 {
			fmt.Fprintf(a.out, "screen locked (method=%s)\n", method)
			return 0
		}
		a.sleep(50 * time.Millisecond)
	}
	return a.fail(method + " completed but the screen did not lock within 3 seconds")
}

func escaped(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

// Re-exec the same binary in the GUI session. Its agent mode writes the result
// atomically so the parent can boot out the transient service on every exit.
func (a *app) agent(method string) int {
	uid, user := a.console("%u"), a.console("%Su")
	if !digits.MatchString(uid) || uid == "0" || user == "" || user == "unknown" || user == "root" || user == "loginwindow" || user == "_mbsetupuser" {
		a.fail("no logged-in GUI user is available")
		return 3
	}
	label := "com.oh-my-brew.omcli.lockscreen.transient"
	domain := "gui/" + uid
	target := domain + "/" + label
	lock, err := os.OpenFile(filepath.Join(os.TempDir(), "omcli-lockscreen-agent-"+uid+".guard"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return 3
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		a.fail("another lockscreen agent request is already running")
		return 3
	}
	dir, err := os.MkdirTemp("", "omcli-lockscreen-agent.*")
	if err != nil {
		return 3
	}
	defer os.RemoveAll(dir)
	result := filepath.Join(dir, "result")
	plist := fmt.Sprintf(`<plist version="1.0"><dict><key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>%s</string><string>%s</string></array>
<key>EnvironmentVariables</key><dict><key>OMCLI_AGENT_RESULT</key><string>%s</string></dict>
<key>StandardOutPath</key><string>%s/stdout</string><key>StandardErrorPath</key><string>%s/stderr</string>
<key>RunAtLoad</key><false/></dict></plist>`, label, escaped(a.self), lockMode, method, escaped(result), escaped(dir), escaped(dir))
	path := filepath.Join(dir, "agent.plist")
	if os.WriteFile(path, []byte(plist), 0600) != nil {
		return 3
	}
	bootout := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.cmd(ctx, "/bin/launchctl", "bootout", target).Run()
	}
	bootout()
	defer bootout()
	if a.invoke("/bin/launchctl", "bootstrap", domain, path) != 0 {
		a.fail("cannot bootstrap a temporary agent in " + domain)
		return 3
	}
	if a.invoke("/bin/launchctl", "kickstart", target) != 0 {
		a.fail("cannot start the temporary lockscreen agent")
		return 3
	}
	for i := 0; i <= 40; i++ {
		if a.ctx.Err() != nil {
			return 130
		}
		if b, err := os.ReadFile(result); err == nil && len(b) == 1 && b[0] >= '0' && b[0] <= '3' {
			stdout, _ := os.ReadFile(filepath.Join(dir, "stdout"))
			a.out.Write(stdout)
			stderr, _ := os.ReadFile(filepath.Join(dir, "stderr"))
			a.err.Write(stderr)
			return int(b[0] - '0')
		}
		if i < 40 {
			a.sleep(50 * time.Millisecond)
		}
	}
	return 3
}
