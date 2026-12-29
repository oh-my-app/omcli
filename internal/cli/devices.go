package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func (a *app) recoverLocks() int {
	dir := filepath.Join(a.home, ".codex/thread-writer-locks")
	var pids []int
	if st, err := os.Lstat(dir); filepath.IsAbs(a.home) && err == nil && st.IsDir() {
		result, code := a.capture("/usr/sbin/lsof", "-t", "+D", dir)
		if code > 1 {
			return a.fail("cannot inspect Codex thread-writer locks")
		}
		for _, item := range strings.Fields(result) {
			n, err := strconv.ParseInt(item, 10, 32)
			if err != nil || n <= 1 || strings.HasPrefix(item, "+") {
				return a.fail("invalid lock-holder process ID: " + item)
			}
			pids = append(pids, int(n))
		}
	}
	if len(pids) == 0 {
		fmt.Fprintln(a.out, "no Codex thread-writer lock holders found")
		return 0
	}
	slices.Sort(pids)
	args := []string{"-TERM"}
	for _, pid := range slices.Compact(pids) {
		args = append(args, strconv.Itoa(pid))
	}
	if a.invoke("/bin/kill", args...) != 0 {
		return a.fail("failed to terminate one or more Codex thread-writer lock holders")
	}
	fmt.Fprintln(a.out, "sent SIGTERM to Codex thread-writer lock holders:", strings.Join(args[1:], " "))
	return 0
}

func (a *app) iphone(args []string) int {
	proxy, err := exec.LookPath("iproxy")
	if err != nil {
		return a.fail("iproxy not found; run brew install libusbmuxd")
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return a.fail("ssh is required")
	}
	ready := func() bool { _, code := a.capture("/usr/bin/nc", "-z", "127.0.0.1", "2222"); return code == 0 }
	if ready() {
		return a.fail("local port 2222 is already in use")
	}
	log, err := os.CreateTemp("", "omcli-iphone-iproxy.*")
	if err != nil {
		return a.fail("cannot create the iproxy log")
	}
	defer os.Remove(log.Name())
	defer log.Close()
	tunnel := a.cmd(a.ctx, proxy, "2222:22")
	tunnel.Stdout, tunnel.Stderr = log, log
	tunnel.Cancel = func() error { return tunnel.Process.Signal(syscall.SIGTERM) }
	if tunnel.Start() != nil {
		return a.fail("iproxy exited before localhost:2222 became available")
	}
	done := make(chan struct{})
	go func() { _ = tunnel.Wait(); close(done) }()
	defer func() {
		_ = tunnel.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(time.Second):
			_ = tunnel.Process.Kill()
			<-done
		}
	}()
	for i := 0; i <= 60; i++ {
		select {
		case <-a.ctx.Done():
			return 130
		case <-done:
			if b, err := os.ReadFile(log.Name()); err == nil {
				a.err.Write(b)
			}
			return a.fail("iproxy exited before localhost:2222 became available")
		default:
		}
		if ready() {
			fmt.Fprintln(a.out, "USB SSH tunnel: localhost:2222 -> iPhone:22")
			return a.invoke(ssh, append([]string{"iphone.jb"}, args...)...)
		}
		if i < 60 {
			a.sleep(50 * time.Millisecond)
		}
	}
	return a.fail("timed out waiting for localhost:2222 -> iPhone:22")
}
