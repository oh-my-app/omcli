package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type reporting struct {
	source, reason, environment, release, rate, timeout, key, endpoint string
}

func setting(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func private(st os.FileInfo) bool {
	stat, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid() && st.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0
}
func readDSN(path string, auto bool) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	if auto {
		dir := filepath.Dir(path)
		st, err := os.Lstat(filepath.Dir(dir))
		if err != nil || !st.IsDir() {
			return ""
		}
		st, err = os.Lstat(dir)
		if err != nil || !st.IsDir() || !private(st) || st.Mode().Perm() != 0700 {
			return ""
		}
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !private(st) || st.Size() > 2048 || (st.Mode().Perm() != 0600 && st.Mode().Perm() != 0400) {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(f, 2049))
	if err != nil || len(b) > 2048 {
		return ""
	}
	return strings.TrimRight(string(b), "\n")
}

var dsnPattern = regexp.MustCompile(`^https://([a-zA-Z0-9_-]+)@([A-Za-z0-9][a-zA-Z0-9._-]*(?::[0-9]+)?(?:/[A-Za-z0-9._-]+)*)/([0-9]+)$`)
var sampling = regexp.MustCompile(`^(0(\.[0-9]+)?|1(\.0+)?)$`)

func (a *app) config(test bool) reporting {
	c := reporting{source: "none", reason: "disabled", environment: setting("SENTRY_ENVIRONMENT", "production"), release: setting("SENTRY_RELEASE", "omcli@"+a.version), rate: setting("OMCLI_SENTRY_SAMPLE_RATE", "1.0"), timeout: setting("OMCLI_SENTRY_TIMEOUT_SECONDS", "2")}
	if os.Getenv("OMCLI_SENTRY_DISABLED") == "1" {
		return c
	}
	if test {
		c.environment = "sentry-smoke"
		c.release = "omcli@" + a.version
	}
	dsn := os.Getenv("SENTRY_DSN")
	if dsn != "" {
		c.source = "environment"
	} else {
		path := os.Getenv("OMCLI_SENTRY_DSN_FILE")
		auto := path == ""
		if auto {
			path = filepath.Join(a.home, ".config/omcli/sentry.dsn")
			if _, err := os.Lstat(path); !filepath.IsAbs(a.home) || err != nil {
				c.reason = "no_dsn"
				return c
			}
			c.source = "default_file"
		} else {
			c.source = "file"
		}
		dsn = readDSN(path, auto)
		if dsn == "" {
			c.reason = "unsafe_or_unreadable_file"
			return c
		}
	}
	c.reason = "invalid_dsn"
	parts := dsnPattern.FindStringSubmatch(dsn)
	if parts == nil || strings.Contains(parts[2], "..") || strings.HasSuffix(strings.Split(parts[2], "/")[0], "_") {
		return c
	}
	c.key = parts[1]
	c.endpoint = "https://" + parts[2] + "/api/" + parts[3] + "/envelope/"
	c.reason = "invalid_configuration"
	switch c.environment {
	case "production", "staging", "development", "test", "sentry-smoke":
	default:
		return c
	}
	if c.release != "omcli@"+a.version && (!strings.HasPrefix(c.release, "omcli@") || !validVersion(strings.TrimPrefix(c.release, "omcli@"))) {
		return c
	}
	if len(c.timeout) != 1 || c.timeout < "1" || c.timeout > "5" || !sampling.MatchString(c.rate) {
		return c
	}
	if !executable("/usr/bin/curl") {
		c.reason = "missing_curl"
		return c
	}
	c.reason = "ready"
	if strings.Trim(c.rate, "0.") == "" {
		c.reason = "sampled_out"
	}
	return c
}

func (a *app) sentry(sub string) int {
	switch sub {
	case "status":
		c := a.config(false)
		fmt.Fprintf(a.out, "status=%s source=%s version=%s\n", c.reason, c.source, a.version)
		if c.reason == "ready" || c.reason == "sampled_out" {
			fmt.Fprintf(a.out, "environment=%s release=%s error_sample_rate=%s timeout_seconds=%s\n", c.environment, c.release, c.rate, c.timeout)
		}
		return 0
	case "test":
		c := a.config(true)
		if c.reason != "ready" && c.reason != "sampled_out" {
			a.fail("Sentry: " + c.reason)
			return 2
		}
		id := a.send(c, "sentry.test", 1, true, 0)
		if id == "" {
			return a.fail("Sentry test delivery failed")
		}
		fmt.Fprintf(a.out, "event_id=%s environment=sentry-smoke release=%s sentry_test=true\n", id, c.release)
		return 0
	default:
		return a.fail("unknown sentry command")
	}
}
func (a *app) report(op string, run func() int) int {
	start := time.Now()
	a.handled = false
	code := run()
	if code == 0 || code == 130 || code == 143 || a.ctx.Err() != nil {
		return code
	}
	switch op {
	case "sidecar.connect", "sidecar.disconnect":
		if code <= 3 {
			return code
		}
	case "lockscreen.lock":
		if code == 2 {
			return code
		}
	case "ncdu.dump", "update.install", "update.beta", "codex.recover":
	default:
		return code
	}
	if c := a.config(false); c.reason == "ready" {
		a.send(c, op, code, a.handled, int(time.Since(start).Seconds()))
	}
	return code
}
func (a *app) send(c reporting, op string, code int, handled bool, duration int) string {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ""
	}
	rate, _ := strconv.ParseFloat(c.rate, 64)
	if op != "sentry.test" && float64(int(random[0])*256+int(random[1])) >= rate*65536 {
		return ""
	}
	id := hex.EncodeToString(random[:])
	now := time.Now().UTC()
	synthetic := strconv.FormatBool(op == "sentry.test" || c.environment == "test" || c.environment == "sentry-smoke")
	message := fmt.Sprintf("%s failed (exit %d)", op, code)
	if op == "sentry.test" {
		message = "Synthetic omcli Sentry test"
	}
	type object = map[string]any
	payload, err := json.Marshal(object{
		"event_id": id, "timestamp": now.Unix(), "platform": "other", "level": "error", "logger": "omcli",
		"release": c.release, "environment": c.environment, "message": object{"formatted": message},
		"exception":   object{"values": []object{{"type": "omcli.Error", "value": message, "mechanism": object{"type": "omcli", "handled": handled}}}},
		"fingerprint": []string{"omcli", op, strconv.Itoa(code), synthetic},
		"tags":        object{"command": op, "exit_code": strconv.Itoa(code), "sentry_test": synthetic, "omcli_version": a.version},
		"contexts":    object{"runtime": object{"name": "Go", "version": runtime.Version()}, "operation": object{"duration_seconds": duration}},
	})
	if err != nil {
		return ""
	}
	body := fmt.Sprintf("{\"event_id\":\"%s\",\"sent_at\":\"%s\"}\n{\"type\":\"event\",\"length\":%d}\n%s", id, now.Format(time.RFC3339), len(payload), payload)
	ctx, cancel := context.WithTimeout(a.ctx, time.Duration(c.timeout[0]-'0')*time.Second)
	defer cancel()
	cmd := a.cmd(ctx, "/usr/bin/curl", "-q", "--config", "-", "--silent", "--max-time", c.timeout, "--output", "/dev/null", "--write-out", "%{http_code}", "-H", "Content-Type: application/x-sentry-envelope", "--data-binary", body, c.endpoint)
	cmd.Stdin = strings.NewReader(`header = "X-Sentry-Auth: Sentry sentry_version=7, sentry_key=` + c.key + "\"\n")
	var reply bytes.Buffer
	cmd.Stdout = &reply
	if cmd.Run() != nil || reply.Len() != 3 || reply.Bytes()[0] != '2' || !digits.Match(reply.Bytes()) {
		return ""
	}
	return id
}
