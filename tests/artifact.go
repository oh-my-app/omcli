// Inspect cross-compiled files without executing them on the build host.
package main

import (
	"debug/buildinfo"
	"debug/macho"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func inspect(file string) error {
	f, err := macho.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	signed := false
	for _, l := range f.Loads {
		if f.ByteOrder.Uint32(l.Raw()) == 0x1d {
			signed = true
		} // LC_CODE_SIGNATURE
	}
	if f.Cpu != macho.CpuArm64 || f.Type != macho.TypeExec || !signed {
		return fmt.Errorf("expected signed arm64 executable")
	}
	libs, err := f.ImportedLibraries()
	if err != nil {
		return err
	}
	for _, lib := range libs {
		if strings.Contains(lib, "PrivateFrameworks") {
			return fmt.Errorf("private library dependency")
		}
	}
	info, err := buildinfo.ReadFile(file)
	if err != nil {
		return err
	}
	settings := map[string]string{}
	for _, v := range info.Settings {
		settings[v.Key] = v.Value
	}
	if info.Path != "github.com/oh-my-brew/omcli/cmd/omcli" || settings["GOOS"] != "darwin" || settings["GOARCH"] != "arm64" || settings["CGO_ENABLED"] != "0" {
		return fmt.Errorf("unexpected Go build identity")
	}
	return nil
}

func main() {
	entries, err := os.ReadDir(os.Args[1])
	if err != nil || len(entries) != 1 || entries[0].Name() != "omcli" {
		fmt.Fprintln(os.Stderr, "expected only bin/omcli")
		os.Exit(1)
	}
	if err := inspect(filepath.Join(os.Args[1], "omcli")); err != nil {
		fmt.Fprintln(os.Stderr, "omcli", err)
		os.Exit(1)
	}
}
