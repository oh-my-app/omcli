package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *app {
	t.Helper()
	home := t.TempDir()
	for _, k := range strings.Fields("SENTRY_DSN SENTRY_AUTH_TOKEN SENTRY_RELEASE SENTRY_ENVIRONMENT OMCLI_SENTRY_DSN_FILE OMCLI_SENTRY_DISABLED OMCLI_SENTRY_SAMPLE_RATE OMCLI_SENTRY_TIMEOUT_SECONDS OMCLI_USE_BUNDLED") {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", home)
	t.Setenv("PATH", home)
	return &app{ctx: t.Context(), version: "261229.1", home: home, self: filepath.Join(home, "omcli"),
		out: new(bytes.Buffer), err: new(bytes.Buffer), sleep: func(time.Duration) {},
		command: func(_ context.Context, name string, _ ...string) *exec.Cmd {
			t.Fatalf("unexpected external command %s", name)
			return nil
		}}
}

func mock(ctx context.Context, text string, code int) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1"; exit "$2"`, "mock", text, strconv.Itoa(code))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSentry(t *testing.T) {
	a := fixture(t)
	if a.sentry("test") != 2 {
		t.Fatal("unconfigured")
	}
	t.Setenv("SENTRY_DSN", "https://"+"privateFixture@example.invalid/42")
	t.Setenv("SENTRY_AUTH_TOKEN", "mockToken")
	t.Setenv("OMCLI_SENTRY_SAMPLE_RATE", "0")
	if a.report("update.install", func() int { return 23 }) != 23 {
		t.Fatal("sampled error")
	}
	seen := map[string]bool{}
	test := true
	reply := "200"
	a.command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		if name != "/usr/bin/curl" || args[len(args)-1] != "https://example.invalid/api/42/envelope/" {
			t.Fatal("bad endpoint")
		}
		for _, secret := range []string{"privateFixture", "mockToken", a.home, "private input"} {
			if strings.Contains(strings.Join(args, " "), secret) {
				t.Fatal("private data leaked")
			}
		}
		lines := strings.Split(args[slices.Index(args, "--data-binary")+1], "\n")
		if len(lines) != 3 {
			t.Fatal("invalid envelope")
		}
		var header map[string]string
		var item struct {
			Type   string
			Length int
		}
		var event struct {
			ID                   string `json:"event_id"`
			Environment, Release string
			Timestamp            int64
			Tags                 map[string]string
			Contexts             struct{ Runtime map[string]string }
			Exception            struct {
				Values []struct {
					Type      string
					Mechanism struct{ Handled bool }
				}
			}
		}
		must(t, json.Unmarshal([]byte(lines[0]), &header))
		must(t, json.Unmarshal([]byte(lines[1]), &item))
		must(t, json.Unmarshal([]byte(lines[2]), &event))
		_, err := time.Parse(time.RFC3339, header["sent_at"])
		must(t, err)
		if len(event.ID) != 32 || event.ID != header["event_id"] || seen[event.ID] || item.Length != len(lines[2]) || item.Type != "event" || event.Timestamp <= 0 {
			t.Fatal("invalid event")
		}
		seen[event.ID] = true
		if event.Contexts.Runtime["version"] != runtime.Version() || event.Tags["omcli_version"] != a.version || event.Release != "omcli@"+a.version ||
			event.Environment != map[bool]string{true: "sentry-smoke", false: "production"}[test] || event.Tags["sentry_test"] != strconv.FormatBool(test) ||
			event.Exception.Values[0].Type != "omcli.Error" || !event.Exception.Values[0].Mechanism.Handled {
			t.Fatal("event identity")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded transport")
		}
		return exec.CommandContext(ctx, "/bin/sh", "-c", `test -z "${SENTRY_DSN-}${SENTRY_AUTH_TOKEN-}" || exit 2
read -r line
case "$line" in *sentry_key=privateFixture*) printf '%s' "$1";; *) exit 3;; esac`, "mock", reply)
	}
	if a.sentry("test") != 0 || !strings.Contains(a.out.(*bytes.Buffer).String(), "event_id=") {
		t.Fatal("synthetic test")
	}
	reply = "500"
	if a.sentry("test") != 1 {
		t.Fatal("accepted failed transport")
	}
	test = false
	t.Setenv("OMCLI_SENTRY_SAMPLE_RATE", "1")
	for op, code := range map[string]int{"sidecar.connect": 3, "sidecar.disconnect": 2, "lockscreen.lock": 2, "iphone.ssh": 1, "ncdu.dump": 130, "update.beta": 143, "codex.recover": 0} {
		a.report(op, func() int { return code })
	}
	if len(seen) != 2 {
		t.Fatal("expected error reported")
	}
	for _, op := range strings.Fields("sidecar.connect sidecar.disconnect lockscreen.lock ncdu.dump update.beta update.install codex.recover") {
		if a.report(op, func() int { a.fail("private input " + a.home); return 4 }) != 4 {
			t.Fatal("failure masked")
		}
	}
	if len(seen) != 9 {
		t.Fatal("missing events")
	}
}

func TestRecovery(t *testing.T) {
	a := fixture(t)
	if a.recoverLocks() != 0 {
		t.Fatal("missing locks")
	}
	must(t, os.MkdirAll(filepath.Join(a.home, ".codex/thread-writer-locks"), 0700))
	pids, calls := "22\n11\n22", 0
	a.command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		switch name {
		case "/usr/sbin/lsof":
			return mock(ctx, pids, 0)
		case "/bin/kill":
			calls++
			if strings.Join(args, " ") != "-TERM 11 22" {
				t.Fatal("unexpected PIDs")
			}
		default:
			t.Fatal(name)
		}
		return mock(ctx, "", 0)
	}
	if a.recoverLocks() != 0 || calls != 1 {
		t.Fatal("recovery")
	}
	for _, pids = range []string{"23 -1", "0", "invalid", "1", "42 +13"} {
		if a.recoverLocks() != 1 || calls != 1 {
			t.Fatal("unsafe pid")
		}
	}
}

func TestIphone(t *testing.T) {
	a := fixture(t)
	for _, n := range []string{"iproxy", "ssh"} {
		must(t, os.WriteFile(filepath.Join(a.home, n), nil, 0700))
	}
	probes := 0
	var tunnel *exec.Cmd
	a.command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		switch filepath.Base(name) {
		case "nc":
			probes++
			if probes == 1 {
				return mock(ctx, "", 1)
			}
		case "iproxy":
			if !slices.Equal(args, []string{"2222:22"}) {
				t.Fatal("proxy args")
			}
			tunnel = exec.CommandContext(ctx, "/bin/sleep", "10")
			return tunnel
		case "ssh":
			if !slices.Equal(args, []string{"iphone.jb", "test command"}) {
				t.Fatal("ssh args")
			}
			return mock(ctx, "", 17)
		default:
			t.Fatal(name)
		}
		return mock(ctx, "", 0)
	}
	if a.iphone([]string{"test command"}) != 17 || tunnel.ProcessState == nil {
		t.Fatal("tunnel lifecycle")
	}
	if a.iphone(nil) != 1 || probes != 3 {
		t.Fatal("port in use")
	}
}

func TestSidecarChild(t *testing.T) {
	for _, action := range []string{"list", "connect", "disconnect"} {
		a := fixture(t)
		args := []string{action}
		if action != "list" {
			args = append(args, "Desk iPad")
		}
		t.Setenv("SENTRY_DSN", "invalid")
		t.Setenv("SENTRY_AUTH_TOKEN", "fixture")
		a.command = func(ctx context.Context, name string, got ...string) *exec.Cmd {
			if name != a.self || !slices.Equal(got, append([]string{sidecarMode}, args...)) {
				t.Fatal("unexpected child", name, got)
			}
			return exec.CommandContext(ctx, "/bin/sh", "-c", `test -z "${SENTRY_DSN-}${SENTRY_AUTH_TOKEN-}" && exit 4`)
		}
		if code := a.route(append([]string{"sidecar"}, args...)); code != 4 {
			t.Fatal(action, code)
		}
	}
}

func TestLockscreen(t *testing.T) {
	for _, tc := range []struct {
		method string
		want   int
	}{
		{"already", 0}, {"unknown", 3}, {"direct", 0}, {"auto", 0}, {"hotkey", 0}, {"agent", 0}, {"timeout", 1}, {"delay", 3}, {"doctor", 0},
	} {
		t.Run(tc.method, func(t *testing.T) {
			a := fixture(t)
			locked := tc.method == "already"
			var agentDir string
			bootouts, checks := 0, 0
			a.command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
				switch filepath.Base(name) {
				case "omcli":
					if name != a.self || len(args) != 2 || args[0] != lockMode {
						t.Fatal("wrong lockscreen child", name, args)
					}
					args = args[1:]
					switch args[0] {
					case "status":
						checks++
						if tc.method == "unknown" {
							return mock(ctx, "", 3)
						}
						if !locked {
							return mock(ctx, "unlocked", 1)
						}
						return mock(ctx, "locked", 0)
					case "direct", "hotkey":
						if tc.method == "auto" {
							return mock(ctx, "", 3)
						}
						if tc.method == "timeout" {
							return mock(ctx, "", 0)
						}
						if args[0] != tc.method {
							t.Fatal("unexpected method")
						}
						locked = true
					case "capabilities":
						return mock(ctx, "direct.symbol=available", 0)
					default:
						t.Fatal(args)
					}
				case "stat":
					if args[1] == "%u" {
						return mock(ctx, "501", 0)
					}
					return mock(ctx, "fixture", 0)
				case "launchctl":
					switch args[0] {
					case "managername":
						return mock(ctx, "Aqua", 0)
					case "bootout":
						bootouts++
					case "bootstrap":
						data, err := os.ReadFile(args[2])
						must(t, err)
						if !bytes.Contains(data, []byte("<string>"+escaped(a.self)+"</string><string>"+lockMode+"</string><string>direct</string>")) {
							t.Fatal("plist")
						}
						agentDir = filepath.Dir(args[2])
					case "kickstart":
						must(t, os.WriteFile(filepath.Join(agentDir, "result"), []byte("0"), 0600))
						locked = true
					case "print":
					default:
						t.Fatal(args)
					}
				case "sysadminctl":
					if tc.method != "delay" {
						return mock(ctx, "delay is immediate", 0)
					}
				case "pmset":
					if tc.method != "auto" {
						t.Fatal("unsafe fallback")
					}
					locked = true
				default:
					t.Fatal(name)
				}
				return mock(ctx, "", 0)
			}
			method := tc.method
			if method == "timeout" || method == "unknown" || method == "already" {
				method = "direct"
			}
			if method == "delay" {
				method = "display-sleep"
			}
			args := []string{"lockscreen", "--method", method}
			if method == "doctor" {
				args = []string{"lockscreen", "doctor"}
			}
			if got := a.route(args); got != tc.want {
				t.Fatalf("exit %d", got)
			}
			if method == "agent" && (bootouts != 2 || realDir(agentDir)) {
				t.Fatal("agent cleanup")
			}
			if tc.method == "timeout" && checks != 61 {
				t.Fatal("poll limit")
			}
		})
	}
}
