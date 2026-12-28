// Derived from omzcj/dotfiles, Apache-2.0.
package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var snapshotName = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9]{3}\.ncdu$`)
var unsafeLabel = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
var digits = regexp.MustCompile(`^[0-9]+$`)

type snapshot struct{ path, target, name string }

func (a *app) stateDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(a.home, ".local/state")
	}
	return filepath.Join(base, "omcli/ncdu")
}
func (a *app) group(target string) string {
	// The original basename | tr -cs also mapped basename's trailing newline.
	label := unsafeLabel.ReplaceAllString(filepath.Base(target)+"\n", "_")
	if target == "/" {
		label = "root"
	}
	sum := sha256.Sum256([]byte(target))
	return filepath.Join(a.stateDir(), fmt.Sprintf("%.40s-%x", label, sum[:4]))
}
func (a *app) snapshots(group string) []snapshot {
	var all []snapshot
	dirs, _ := os.ReadDir(a.stateDir())
	for _, d := range dirs {
		path := filepath.Join(a.stateDir(), d.Name())
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") || group != "" && path != group {
			continue
		}
		marker := filepath.Join(path, "target")
		if st, err := os.Lstat(marker); err != nil || !st.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(marker)
		if err != nil {
			continue
		}
		entries, _ := os.ReadDir(path)
		for _, f := range entries {
			if f.Type().IsRegular() && snapshotName.MatchString(f.Name()) {
				all = append(all, snapshot{filepath.Join(path, f.Name()), strings.TrimSuffix(string(data), "\n"), f.Name()})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].name > all[j].name })
	return all
}
func (a *app) ncdu(sub string, args []string) int {
	switch sub {
	case "list":
		if len(args) > 0 {
			return a.fail("ncdu list does not accept arguments")
		}
		all := a.snapshots("")
		if len(all) == 0 {
			fmt.Fprintln(a.out, "no managed ncdu snapshots found in", a.stateDir())
			return 0
		}
		fmt.Fprintln(a.out, "CREATED\tSIZE\tTARGET\tSNAPSHOT")
		for _, s := range all {
			n := s.name
			size, _ := a.capture("/usr/bin/du", "-h", s.path)
			fmt.Fprintf(a.out, "%s-%s-%s %s:%s:%s\t%s\t%s\t%s\n", n[:4], n[4:6], n[6:8], n[9:11], n[11:13], n[13:15], first(strings.Fields(size), "?"), s.target, s.path)
		}
		return 0
	case "prune":
		return a.prune(args)
	case "dump":
		if len(args) > 1 {
			return a.fail("ncdu dump accepts at most one directory")
		}
	case "read":
		if len(args) > 1 {
			return a.fail("ncdu read accepts at most one file")
		}
	}
	group := ""
	if sub == "dump" || len(args) > 0 {
		request := first(args, "/")
		st, err := os.Stat(request)
		if sub == "read" {
			if err != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
				return a.fail("not a snapshot file or directory: " + request)
			}
			if st.Mode().IsRegular() {
				return a.readSnapshot(request)
			}
		}
		if err != nil || !st.IsDir() {
			return a.fail("scan target is not a directory: " + request)
		}
		if syscall.Access(request, 4) != nil {
			return a.fail("scan target is not readable: " + request)
		}
		target, err := filepath.EvalSymlinks(request)
		if err != nil {
			return a.fail("cannot resolve scan target: " + request)
		}
		target, err = filepath.Abs(target)
		if err != nil {
			return a.fail("cannot resolve scan target: " + request)
		}
		group = a.group(target)
		if sub == "dump" {
			return a.dump(target, group)
		}
	}
	all := a.snapshots(group)
	if len(all) == 0 {
		return a.fail("no managed ncdu snapshots found")
	}
	return a.readSnapshot(all[0].path)
}

const missingNcdu = "ncdu not found; run brew install ncdu"

func (a *app) readSnapshot(path string) int {
	if syscall.Access(path, 4) != nil {
		return a.fail("snapshot is not readable: " + path)
	}
	tool, err := exec.LookPath("ncdu")
	if err != nil {
		return a.fail(missingNcdu)
	}
	return a.invoke(tool, "-f", path, "--show-itemcount", "--show-percent")
}
func (a *app) dump(target, group string) int {
	tool, err := exec.LookPath("ncdu")
	if err != nil {
		return a.fail(missingNcdu)
	}
	if os.MkdirAll(group, 0700) != nil {
		return a.fail("cannot create snapshot directory: " + group)
	}
	if st, err := os.Lstat(group); err != nil || !st.IsDir() || os.Chmod(group, 0700) != nil {
		return a.fail("cannot create snapshot directory: " + group)
	}
	marker := filepath.Join(group, "target")
	if f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600); err == nil {
		_, err = f.WriteString(target + "\n")
		if f.Close() != nil || err != nil {
			return a.fail("cannot save snapshot target")
		}
	} else {
		old, err := os.ReadFile(marker)
		if err != nil || strings.TrimSuffix(string(old), "\n") != target {
			return a.fail("snapshot target hash collision: " + group)
		}
	}
	start := time.Now()
	stamp := start.Format("20060102-150405")
	stage, err := os.MkdirTemp(group, "."+stamp+".ncdu.partial.*")
	if err != nil {
		return a.fail("cannot create snapshot file")
	}
	defer os.RemoveAll(stage)
	partial := filepath.Join(stage, "snapshot")
	threads, code := a.capture("/usr/sbin/sysctl", "-n", "hw.logicalcpu")
	if code != 0 || !digits.MatchString(threads) || strings.Trim(threads, "0") == "" {
		threads = "1"
	}
	args := []string{"-0", "-x", "-t", threads, "-O", partial}
	if target == "/" {
		args = append(args, "--exclude", "System", "--exclude", "Volumes", "--exclude", filepath.Join(a.home, ".Trash"))
	}
	args = append(args, "--", target)
	if code := a.report("ncdu.dump", func() int { return a.invoke(tool, args...) }); code != 0 {
		return code
	}
	if st, err := os.Lstat(partial); err != nil || !st.Mode().IsRegular() || os.Chmod(partial, 0600) != nil {
		return a.fail("cannot save snapshot")
	}
	for i := 1; i <= 999; i++ {
		output := filepath.Join(group, fmt.Sprintf("%s-%03d.ncdu", stamp, i))
		if err := os.Link(partial, output); os.IsExist(err) {
			continue
		} else if err != nil {
			return a.fail("cannot save snapshot")
		}
		fmt.Fprintf(a.out, "target: %s\nsnapshot: %s\nactual: %ds\n", target, output, time.Now().Unix()-start.Unix())
		return 0
	}
	return a.fail("too many snapshots created in the same second")
}
func (a *app) prune(args []string) int {
	keep, dry := 3, false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			dry = true
		case "--keep":
			i++
			if i == len(args) {
				return a.fail("ncdu prune --keep requires a number")
			}
			n, err := strconv.Atoi(args[i])
			if err != nil || !digits.MatchString(args[i]) || n < 1 {
				return a.fail("ncdu prune --keep must be a positive integer")
			}
			keep = n
		default:
			return a.fail("unknown ncdu prune argument: " + args[i])
		}
	}
	counts := map[string]int{}
	var paths []string
	for _, s := range a.snapshots("") {
		group := filepath.Dir(s.path)
		counts[group]++
		if counts[group] > keep {
			paths = append(paths, s.path)
		}
	}
	sort.Strings(paths)
	verb, kept := "removed", "kept"
	if dry {
		verb, kept = "would remove", "keep"
	}
	for _, p := range paths {
		if !dry && os.Remove(p) != nil {
			return a.fail("cannot remove snapshot: " + p)
		}
		fmt.Fprintln(a.out, verb+":", p)
	}
	fmt.Fprintf(a.out, "%s %d snapshot(s); %s latest %d per target\n", verb, len(paths), kept, keep)
	return 0
}
