package cli

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestVersions(t *testing.T) {
	for _, v := range []string{"261229.0", "261229.01", "261332.1", "260229.1", "2026.12.29.1", "261229.1-beta.1", "../261229.1"} {
		if validVersion(v) {
			t.Fatal(v)
		}
	}
	if !newer("261229.10", "261229.9") || !newer("270101.11", "261231.10") || newer("261229.1", "261229.1") {
		t.Fatal("version order")
	}
}

func synthetic(t *testing.T, v, defect string) string {
	t.Helper()
	name := "omcli-" + v
	path := filepath.Join(t.TempDir(), name+".tar.gz")
	f, err := os.Create(path)
	must(t, err)
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	add := func(item string, kind byte, data string) {
		must(t, w.WriteHeader(&tar.Header{Name: name + "/" + item, Typeflag: kind, Mode: 0755, Size: int64(len(data))}))
		if data != "" {
			_, err := w.Write([]byte(data))
			must(t, err)
		}
	}
	add("", tar.TypeDir, "")
	add("bin/", tar.TypeDir, "")
	add("VERSION", tar.TypeReg, v+"\n")
	if defect == "noexec" {
		must(t, w.WriteHeader(&tar.Header{Name: name + "/bin/omcli", Mode: 0644, Size: 1}))
		_, err := w.Write([]byte("x"))
		must(t, err)
	} else if defect == "empty" {
		add("bin/omcli", tar.TypeReg, "")
	} else if defect != "omcli" {
		add("bin/omcli", tar.TypeReg, "fixture")
	}
	switch defect {
	case "omcli-lockscreen", "omcli-sidecar":
		add("bin/"+defect, tar.TypeReg, "fixture")
	case "extra":
		add("bin/nested/", tar.TypeDir, "")
	case "symlink":
		add("link", tar.TypeSymlink, "")
	case "hardlink":
		add("link", tar.TypeLink, "")
	case "traversal":
		add("../outside", tar.TypeReg, "bad")
	case "duplicate":
		add("VERSION", tar.TypeReg, v)
	case "tag":
		add(".release-tag", tar.TypeReg, "bad")
	}
	must(t, w.Close())
	must(t, z.Close())
	must(t, f.Close())
	data, err := os.ReadFile(path)
	must(t, err)
	sum := fmt.Sprintf("%x  %s\n", sha256.Sum256(data), filepath.Base(path))
	must(t, os.WriteFile(path+".sha256", []byte(sum), 0600))
	return path
}

func TestUnsafeArchive(t *testing.T) {
	for _, defect := range []string{"symlink", "hardlink", "traversal", "duplicate", "tag", "omcli", "empty", "noexec", "extra", "omcli-lockscreen", "omcli-sidecar"} {
		path := synthetic(t, "261229.1", defect)
		if unpack(path, filepath.Join(t.TempDir(), "stage"), "261229.1") == nil {
			t.Fatal(defect)
		}
	}
}

// Only network and Darwin execution are simulated. The candidate job supplies
// the real cross-built archive and its release-ci checksum to this same updater.
func TestPackagedUpdate(t *testing.T) {
	a := fixture(t)
	parent := a.home
	a.home = filepath.Join(parent, "private", "isolated")
	t.Setenv("HOME", a.home)
	// The app owns the launcher. Updates may only switch the product cache.
	launcher := filepath.Join(parent, "Applications", "miniTools.app", "Contents", "Helpers", "omcli")
	entry := filepath.Join(a.home, ".local", "bin", "omcli")
	must(t, os.MkdirAll(filepath.Dir(launcher), 0700))
	must(t, os.WriteFile(launcher, []byte("launcher"), 0700))
	must(t, os.MkdirAll(filepath.Dir(entry), 0700))
	must(t, os.Symlink(launcher, entry))
	checkLauncher := func() {
		t.Helper()
		if dest, err := os.Readlink(entry); err != nil || dest != launcher {
			t.Fatal("launcher link changed", dest, err)
		}
		if data, err := os.ReadFile(entry); err != nil || string(data) != "launcher" {
			t.Fatal("launcher changed", err)
		}
	}
	archive := os.Getenv("OMCLI_TEST_ARCHIVE")
	v := "261229.10"
	if archive == "" {
		archive = synthetic(t, v, "")
	} else {
		v = strings.TrimSuffix(strings.TrimPrefix(filepath.Base(archive), "omcli-"), ".tar.gz")
		if !validVersion(v) {
			t.Fatal("not a candidate archive")
		}
	}
	a.version = "000101.1"
	firstBeta := "v" + v + "-beta.8"
	beta := firstBeta
	badSum, wrongVersion, failed := false, false, false
	downloads := 0
	a.command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		if name != "/usr/bin/curl" {
			if !strings.HasPrefix(name, a.updateRoot()+"/") || !slices.Equal(args, []string{"--version"}) {
				t.Fatal("unexpected probe")
			}
			out := "omcli " + v
			if wrongVersion {
				out = "omcli 000101.1"
			}
			return exec.CommandContext(ctx, "/bin/sh", "-c", `test "$OMCLI_USE_BUNDLED" = 1 && test -z "${SENTRY_DSN-}${SENTRY_AUTH_TOKEN-}" && printf '%s\n' "$1"`, "probe", out)
		}
		last := args[len(args)-1]
		switch {
		case last == releasesURL+"/latest":
			return mock(ctx, releasesURL+"/tag/v"+v, 0)
		case strings.HasPrefix(last, "https://api.github.com/"):
			return mock(ctx, `[{"tag_name":"v261229.1-beta.9","prerelease":true,"draft":true},{"tag_name":"`+beta+`","prerelease":true}]`, 0)
		}
		downloads++
		if failed {
			return mock(ctx, "", 22)
		}
		source := archive
		if strings.HasSuffix(last, ".sha256") {
			source += ".sha256"
		}
		if filepath.Base(last) != filepath.Base(source) || !strings.HasSuffix(args[len(args)-3], "/"+filepath.Base(source)) {
			t.Fatal("download asset name")
		}
		data, err := os.ReadFile(source)
		must(t, err)
		if badSum && strings.HasSuffix(last, ".sha256") {
			data = []byte(strings.Fields(string(data))[0] + "  wrong-name.tar.gz\n")
		}
		must(t, os.WriteFile(last, data, 0600))
		return mock(ctx, "", 0)
	}
	t.Setenv("SENTRY_DSN", "privateFixture")
	t.Setenv("SENTRY_AUTH_TOKEN", "mockToken")
	if a.update("--check-beta") != 0 || a.currentTag() != "" || a.update("--beta") != 0 || a.currentTag() != beta {
		t.Fatalf("beta %s", a.err)
	}
	checkLauncher()
	if a.delegate() == "" {
		t.Fatal("missing override")
	}
	env := delegationEnv()
	if strings.Contains(strings.Join(env, " "), "privateFixture") || strings.Contains(strings.Join(env, " "), "mockToken") || !slices.Contains(env, "OMCLI_USE_BUNDLED=1") {
		t.Fatal("delegation environment")
	}
	a.version = v
	a.self = a.delegate()
	if a.self == "" || a.delegate() != "" {
		t.Fatal("recursive override")
	}
	a.self = filepath.Join(a.home, "bundled")
	t.Setenv("OMCLI_USE_BUNDLED", "1")
	if a.delegate() != "" {
		t.Fatal("bypass")
	}
	t.Setenv("OMCLI_USE_BUNDLED", "")
	if a.update("--beta") != 0 || downloads != 2 {
		t.Fatal("same beta downloaded twice")
	}
	// The previous release must be selected by identity, not lexical order.
	beta = "v" + v + "-beta.10"
	failed = true
	if a.update("--beta") == 0 || a.currentTag() != firstBeta {
		t.Fatal("download failure changed current")
	}
	failed = false
	if a.update("--beta") != 0 || a.currentTag() != beta {
		t.Fatal("beta counter")
	}
	if !installed(filepath.Join(a.updateRoot(), "releases", firstBeta[1:])) {
		t.Fatal("second beta removed the first beta")
	}
	badSum = true
	if a.update("install") == 0 || a.currentTag() != beta {
		t.Fatal("bad checksum filename activated")
	}
	badSum = false
	wrongVersion = true
	if a.update("install") == 0 || a.currentTag() != beta {
		t.Fatal("bad executable version activated")
	}
	wrongVersion = false
	// Model /var -> /private/var above HOME during same-version promotion.
	must(t, os.Symlink("private", filepath.Join(parent, "var")))
	a.home = filepath.Join(parent, "var", "isolated")
	t.Setenv("HOME", a.home)
	if a.update("--check") != 0 || a.currentTag() != beta || a.update("install") != 0 || a.currentTag() != "v"+v || a.delegate() != "" {
		t.Fatalf("same version promotion %s", a.err)
	}
	releases := filepath.Join(a.updateRoot(), "releases")
	if !installed(filepath.Join(releases, beta[1:])) {
		t.Fatal("promotion through a HOME alias removed the previous beta")
	}
	if _, err := os.Lstat(filepath.Join(releases, firstBeta[1:])); !os.IsNotExist(err) {
		t.Fatal("older beta was not pruned", err)
	}
	before := downloads
	if a.update("install") != 0 || downloads != before {
		t.Fatal("same stable downloaded twice")
	}
	if link, err := os.Readlink(filepath.Join(a.updateRoot(), "current")); err != nil || link != "releases/"+v {
		t.Fatal("launcher link", link, err)
	}
	checkLauncher()
	metadata := filepath.Join(releases, v, "VERSION")
	must(t, os.WriteFile(metadata, []byte("000101.1"), 0600))
	if a.currentTag() != "" {
		t.Fatal("inconsistent version accepted")
	}
	must(t, os.WriteFile(metadata, []byte(v+"\n"), 0600))
	entries, err := os.ReadDir(releases)
	must(t, err)
	if len(entries) != 2 {
		t.Fatal("release retention")
	}
	path := filepath.Join(releases, beta[1:], "bin", "omcli")
	must(t, os.Remove(path))
	must(t, os.Symlink(filepath.Join(releases, v, "bin", "omcli"), path))
	if a.update("--beta") == 0 || a.currentTag() != "v"+v {
		t.Fatal("symlink accepted")
	}
	config := filepath.Join(a.home, ".config/omcli/sentry.dsn")
	must(t, os.MkdirAll(filepath.Dir(config), 0700))
	must(t, os.WriteFile(config, []byte("fixture"), 0600))
	if a.update("--reset") != 0 || realDir(releases) || a.currentTag() != "" {
		t.Fatal("reset")
	}
	checkLauncher()
	if data, err := os.ReadFile(config); err != nil || string(data) != "fixture" {
		t.Fatal("reset changed configuration")
	}

	t.Run("unsafe current", func(t *testing.T) {
		if a.install(v, beta) != 0 {
			t.Fatal(a.err)
		}
		outside := t.TempDir()
		marker := filepath.Join(outside, "keep")
		must(t, os.WriteFile(marker, []byte("untouched"), 0600))
		link := filepath.Join(releases, v+"-beta.99")
		must(t, os.Symlink(outside, link))
		current := filepath.Join(a.updateRoot(), "current")
		must(t, os.Remove(current))
		must(t, os.Symlink("releases/"+filepath.Base(link), current))
		if a.currentTag() != "" || a.install(v, "v"+v) != 0 || a.currentTag() != "v"+v {
			t.Fatal("unsafe current accepted or activation failed")
		}
		if !installed(filepath.Join(releases, beta[1:])) {
			t.Fatal("invalid link displaced the fallback release")
		}
		if dest, err := os.Readlink(link); err != nil || dest != outside {
			t.Fatal("cleanup changed the release symlink")
		}
		if data, err := os.ReadFile(marker); err != nil || string(data) != "untouched" {
			t.Fatal("cleanup followed a release symlink")
		}
	})
}
