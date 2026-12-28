package cli

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const releasesURL = "https://github.com/oh-my-brew/omcli/releases"

var versionRE = regexp.MustCompile(`^[0-9]{6}\.[1-9][0-9]*$`)
var betaRE = regexp.MustCompile(`^v([0-9]{6}\.[1-9][0-9]*)-beta\.[1-9][0-9]*$`)

func validVersion(v string) bool {
	if !versionRE.MatchString(v) {
		return false
	}
	_, err := time.Parse("20060102", "20"+v[:6])
	return err == nil
}
func newer(l, r string) bool {
	if !validVersion(l) || !validVersion(r) {
		return false
	}
	if l[:6] != r[:6] {
		return l[:6] > r[:6]
	}
	if len(l) != len(r) {
		return len(l) > len(r)
	}
	return l > r
}
func (a *app) updateRoot() string { return filepath.Join(a.home, ".local/share/omcli") }
func tagVersion(tag string) string {
	v, _, _ := strings.Cut(strings.TrimPrefix(tag, "v"), "-beta.")
	if !validVersion(v) || tag != "v"+v && !betaRE.MatchString(tag) {
		return ""
	}
	return v
}

func (a *app) currentTag() string {
	root := a.updateRoot()
	link, err := os.Readlink(filepath.Join(root, "current"))
	id, ok := strings.CutPrefix(link, "releases/")
	if err != nil || !ok || tagVersion("v"+id) == "" || !realDir(root) ||
		!realDir(filepath.Join(root, "releases")) || !installed(filepath.Join(root, link)) {
		return ""
	}
	return "v" + id
}
func (a *app) binaryVersion(path string) string {
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	cmd := a.cmd(ctx, path, "--version")
	cmd.Env = append(cmd.Env, "OMCLI_USE_BUNDLED=1", "OMCLI_SENTRY_DISABLED=1")
	b, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(b), "\n")
}
func (a *app) delegate() string {
	if os.Getenv("OMCLI_USE_BUNDLED") == "1" || !filepath.IsAbs(a.home) {
		return ""
	}
	tag := a.currentTag()
	if tag == "" {
		return ""
	}
	v := tagVersion(tag)
	path := filepath.Join(a.updateRoot(), "releases", tag[1:], "bin/omcli")
	if resolved, err := filepath.EvalSymlinks(path); err != nil || resolved == a.self {
		return ""
	}
	if (newer(v, a.version) || v == a.version && betaRE.MatchString(tag)) && a.binaryVersion(path) == "omcli "+v {
		return path
	}
	return ""
}

func realDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir()
}

var releaseFiles = []string{"VERSION", ".release-tag", "bin/omcli"}

func installed(dir string) bool {
	if !realDir(dir) || !realDir(filepath.Join(dir, "bin")) {
		return false
	}
	tag := "v" + filepath.Base(dir)
	v := tagVersion(tag)
	entries, err := os.ReadDir(filepath.Join(dir, "bin"))
	if v == "" || err != nil || len(entries) != 1 || entries[0].Name() != "omcli" {
		return false
	}
	for _, name := range releaseFiles {
		st, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return false
		}
		if name == "bin/omcli" {
			if st.Mode().Perm()&0100 == 0 {
				return false
			}
			continue
		}
		want := v
		if name == ".release-tag" {
			want = tag
		}
		if st.Size() > int64(len(want)+1) {
			return false
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.TrimSuffix(string(b), "\n") != want {
			return false
		}
	}
	return true
}
func (a *app) latest(beta bool) (string, string) {
	if !beta {
		url, code := a.capture("/usr/bin/curl", "-q", "-fsSLI", "--proto", "=https", "-o", "/dev/null", "-w", "%{url_effective}", releasesURL+"/latest")
		v := strings.TrimPrefix(filepath.Base(url), "v")
		if code == 0 && validVersion(v) {
			return v, "v" + v
		}
	} else {
		var releases []struct {
			Tag   string `json:"tag_name"`
			Beta  bool   `json:"prerelease"`
			Draft bool   `json:"draft"`
		}
		data, code := a.capture("/usr/bin/curl", "-q", "-fsSL", "--proto", "=https", "-H", "Accept: application/vnd.github+json", "https://api.github.com/repos/oh-my-brew/omcli/releases?per_page=20")
		if code == 0 && json.Unmarshal([]byte(data), &releases) == nil {
			for _, r := range releases {
				if m := betaRE.FindStringSubmatch(r.Tag); m != nil && r.Beta && !r.Draft && validVersion(m[1]) {
					return m[1], r.Tag
				}
			}
		}
	}
	return "", ""
}
func (a *app) update(sub string) int {
	if !filepath.IsAbs(a.home) {
		return a.fail("HOME must be an absolute path")
	}
	root := a.updateRoot()
	switch sub {
	case "--reset":
		if st, err := os.Lstat(root); err == nil && !st.IsDir() {
			return a.fail("unsafe update directory")
		}
		current := filepath.Join(root, "current")
		if st, err := os.Lstat(current); err == nil && st.Mode()&os.ModeSymlink == 0 {
			return a.fail("unsafe current link")
		}
		releases := filepath.Join(root, "releases")
		if st, err := os.Lstat(releases); err == nil && !st.IsDir() {
			return a.fail("unsafe releases directory")
		}
		if err := os.Remove(current); err != nil && !os.IsNotExist(err) {
			return a.fail("cannot reset current release")
		}
		entries, err := os.ReadDir(releases)
		if err != nil && !os.IsNotExist(err) {
			return a.fail("cannot read user-level updates")
		}
		for _, entry := range entries {
			if entry.IsDir() && tagVersion("v"+entry.Name()) != "" && os.RemoveAll(filepath.Join(releases, entry.Name())) != nil {
				return a.fail("cannot remove user-level updates")
			}
		}
		_ = os.Remove(releases) // Only if empty. Leave unrelated files alone.
		fmt.Fprintln(a.out, "removed user-level omcli updates; the launcher will fetch stable on next use")
		return 0
	case "--check", "--check-beta", "install", "--beta":
	default:
		return a.fail("unknown update option: " + sub)
	}
	beta := strings.HasSuffix(sub, "-beta")
	channel, kind := "stable", "stable version"
	if beta {
		channel, kind = "beta", "beta candidate"
	}
	v, tag := a.latest(beta)
	if v == "" {
		return a.fail("could not determine the latest " + kind)
	}
	current := a.currentTag()
	if newer(v, a.version) || v == a.version && (beta && tag != current || !beta && betaRE.MatchString(current)) {
		if strings.HasPrefix(sub, "--check") {
			fmt.Fprintf(a.out, "update available: %s -> %s (%s)\n", a.version, v, tag)
			return 0
		}
		return a.install(v, tag)
	}
	fmt.Fprintf(a.out, "omcli %s is up to date for the %s channel\n", a.version, channel)
	return 0
}

func unpack(archive, dir, v string) error {
	invalid := errors.New("release payload validation failed")
	f, err := os.Open(archive)
	if err != nil {
		return invalid
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return invalid
	}
	defer gz.Close()
	t := tar.NewReader(gz)
	prefix := "omcli-" + v + "/"
	seen := map[string]bool{}
	budget := int64(256 << 20)
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return invalid
		}
		if h.Typeflag == tar.TypeDir && (h.Name == prefix || h.Name == strings.TrimSuffix(prefix, "/")) && !seen[""] {
			seen[""] = true
			continue
		}
		name, ok := strings.CutPrefix(h.Name, prefix)
		if h.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
		}
		if !ok || !filepath.IsLocal(name) || name == "." || filepath.Clean(name) != name || strings.Contains(name, `\`) || seen[name] {
			return errors.New("release archive contains an unsafe path")
		}
		seen[name] = true
		switch h.Typeflag {
		case tar.TypeDir:
			if name != "bin" {
				return invalid
			}
			continue
		case tar.TypeLink, tar.TypeSymlink:
			return errors.New("release archive contains a link")
		case tar.TypeReg:
		default:
			return invalid
		}
		switch name {
		case "bin/omcli":
			if h.Size == 0 || h.Mode&0100 == 0 {
				return invalid
			}
		case "VERSION":
			if h.Size > int64(len(v)+1) {
				return invalid
			}
		case "LICENSE", "LICENSE-APACHE", "LICENSE-GO", "LICENSE-SIDECARLAUNCHER", "NOTICE", "README.md":
		default:
			return invalid
		}
		budget -= h.Size
		if budget < 0 {
			return invalid
		}
		path := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(path), 0700) != nil {
			return invalid
		}
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode)&0755)
		if err != nil {
			return invalid
		}
		_, err = io.Copy(dst, t)
		if dst.Close() != nil || err != nil {
			return invalid
		}
	}
	if n, err := io.Copy(io.Discard, io.LimitReader(gz, 1<<20)); err != nil || n == 1<<20 {
		return invalid
	}
	data, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if err != nil || strings.TrimSuffix(string(data), "\n") != v || !seen["bin/omcli"] || !executable(filepath.Join(dir, "bin/omcli")) {
		return invalid
	}
	return nil
}
func (a *app) install(v, tag string) int {
	if v == "" || tagVersion(tag) != v {
		return a.fail("invalid release identity")
	}
	root := a.updateRoot()
	releases := filepath.Join(root, "releases")
	for _, path := range []string{root, releases} {
		if os.MkdirAll(path, 0700) != nil {
			return a.fail("cannot create update directory")
		}
		if st, err := os.Lstat(path); err != nil || !st.IsDir() || os.Chmod(path, 0700) != nil {
			return a.fail("unsafe update directory")
		}
	}
	tmp, err := os.MkdirTemp(root, ".install-*")
	if err != nil {
		return a.fail("cannot stage update")
	}
	defer os.RemoveAll(tmp)
	name := "omcli-" + v + ".tar.gz"
	archive := filepath.Join(tmp, name)
	for _, suffix := range []string{"", ".sha256"} {
		if a.invoke("/usr/bin/curl", "-q", "-fsSL", "--proto", "=https", releasesURL+"/download/"+tag+"/"+name+suffix, "-o", archive+suffix) != 0 {
			return 1
		}
	}
	data, err := os.ReadFile(archive + ".sha256")
	check := strings.Fields(string(data))
	f, e := os.Open(archive)
	if e != nil {
		return a.fail("release checksum verification failed")
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, f)
	f.Close()
	if err != nil || copyErr != nil || len(check) != 2 || check[1] != name || check[0] != fmt.Sprintf("%x", h.Sum(nil)) {
		return a.fail("release checksum verification failed")
	}
	stage := filepath.Join(tmp, "payload")
	if err := unpack(archive, stage, v); err != nil {
		return a.fail(err.Error())
	}
	actual := a.binaryVersion(filepath.Join(stage, "bin/omcli"))
	if actual != "omcli "+v {
		return a.fail("release executable version does not match: " + actual)
	}
	if os.WriteFile(filepath.Join(stage, ".release-tag"), []byte(tag+"\n"), 0600) != nil {
		return a.fail("cannot record release tag")
	}
	target := filepath.Join(releases, tag[1:])
	if _, err := os.Lstat(target); err == nil {
		if !installed(target) {
			return a.fail("unsafe existing release")
		}
		for _, item := range releaseFiles {
			src, err := os.ReadFile(filepath.Join(stage, item))
			dst, e := os.ReadFile(filepath.Join(target, item))
			if err != nil || e != nil || sha256.Sum256(src) != sha256.Sum256(dst) {
				return a.fail("existing release differs from download")
			}
		}
	} else if os.Rename(stage, target) != nil {
		return a.fail("cannot store release")
	}
	next := filepath.Join(tmp, "current")
	current := filepath.Join(root, "current")
	// Compare validated release tags so aliases above HOME cannot change identity.
	previous := a.currentTag()
	if os.Symlink("releases/"+tag[1:], next) != nil || os.Rename(next, current) != nil {
		return a.fail("cannot activate release")
	}
	entries, _ := os.ReadDir(releases)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	for _, d := range entries {
		entryTag := "v" + d.Name()
		if !d.IsDir() || entryTag == tag || entryTag == previous || !validVersion(d.Name()) && !betaRE.MatchString(entryTag) {
			continue
		}
		if previous == "" {
			previous = entryTag
			continue
		}
		_ = os.RemoveAll(filepath.Join(releases, d.Name()))
	}
	fmt.Fprintf(a.out, "updated omcli to %s (%s)\n", v, tag)
	return 0
}
