// Derived from omzcj/lockscreen, Apache-2.0.
package main

import (
	"fmt"
	"github.com/ebitengine/purego"
	"os"
	"runtime"
	"syscall"
	"time"
)

const usage = `Usage: omcli-lockscreen <command>

Commands:
  status        Print locked or unlocked
  direct        Request a lock through the private login framework
  hotkey        Post the Control-Command-Q lock shortcut
  capabilities  Print native mechanism availability
  help          Show this help`

func init() { runtime.LockOSThread() }
func main() {
	code := run(os.Args[1:])
	if path := os.Getenv("OMCLI_AGENT_RESULT"); path != "" && len(os.Args) == 2 && (os.Args[1] == "direct" || os.Args[1] == "hotkey") {
		if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600); err == nil {
			fmt.Fprint(f, code)
			f.Close()
		}
	}
	os.Exit(code)
}
func unavailable(reason string) int { fmt.Fprintln(os.Stderr, "omcli lockscreen:", reason); return 3 }
func library(name string) uintptr {
	h, _ := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_LAZY|purego.RTLD_LOCAL)
	return h
}
func bind(h uintptr, name string, dest any) bool {
	if h == 0 {
		return false
	}
	ptr, err := purego.Dlsym(h, name)
	if err != nil || ptr == 0 {
		return false
	}
	purego.RegisterFunc(dest, ptr)
	return true
}
func readState() (bool, bool) {
	io, cf := library("IOKit"), library("CoreFoundation")
	var root func(uint32) uint32
	var release func(uint32) int32
	var property func(uint32, uintptr, uintptr, uint32) uintptr
	var newString func(uintptr, string, uint32) uintptr
	var free func(uintptr)
	var typeID func(uintptr) uintptr
	var boolID, numID func() uintptr
	var boolean func(uintptr) bool
	var number func(uintptr, int64, *int32) bool
	if !bind(io, "IORegistryGetRootEntry", &root) || !bind(io, "IOObjectRelease", &release) ||
		!bind(io, "IORegistryEntryCreateCFProperty", &property) || !bind(cf, "CFStringCreateWithCString", &newString) ||
		!bind(cf, "CFRelease", &free) || !bind(cf, "CFGetTypeID", &typeID) || !bind(cf, "CFBooleanGetTypeID", &boolID) ||
		!bind(cf, "CFNumberGetTypeID", &numID) || !bind(cf, "CFBooleanGetValue", &boolean) || !bind(cf, "CFNumberGetValue", &number) {
		return false, false
	}
	entry := root(0)
	if entry == 0 {
		return false, false
	}
	defer release(entry)
	key := newString(0, "IOConsoleLocked", 0x08000100)
	if key == 0 {
		return false, false
	}
	defer free(key)
	val := property(entry, key, 0, 0)
	if val == 0 {
		return false, false
	}
	defer free(val)
	switch typeID(val) {
	case boolID():
		return boolean(val), true
	case numID():
		var n int32
		ok := number(val, 3, &n)
		return n != 0, ok
	}
	return false, false
}
func login() (func(), string) {
	for _, suffix := range []string{"Versions/A/login", "login", "Versions/Current/login"} {
		h, err := purego.Dlopen("/System/Library/PrivateFrameworks/login.framework/"+suffix, purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil {
			continue
		}
		var lock func()
		if bind(h, "SACLockScreenImmediate", &lock) {
			return lock, ""
		}
		return nil, "SACLockScreenImmediate is unavailable"
	}
	return nil, "the private login framework is unavailable"
}
func authorized() bool {
	var trusted func() bool
	return bind(library("ApplicationServices"), "AXIsProcessTrusted", &trusted) && trusted()
}
func hotkey() int {
	if !authorized() {
		return unavailable("hotkey requires Accessibility permission for omcli-lockscreen")
	}
	cg := library("CoreGraphics")
	var create func(uintptr, uint16, bool) uintptr
	var set func(uintptr, uint64)
	var post func(uint32, uintptr)
	var free func(uintptr)
	const failure = "cannot create the lock-screen hotkey events"
	if !bind(cg, "CGEventCreateKeyboardEvent", &create) || !bind(cg, "CGEventSetFlags", &set) || !bind(cg, "CGEventPost", &post) || !bind(library("CoreFoundation"), "CFRelease", &free) {
		return unavailable(failure)
	}
	down := create(0, 12, true)
	if down == 0 {
		return unavailable(failure)
	}
	defer free(down)
	up := create(0, 12, false)
	if up == 0 {
		return unavailable(failure)
	}
	defer free(up)
	const flags = 1<<18 | 1<<20
	set(down, flags)
	set(up, flags)
	post(0, down)
	time.Sleep(20 * time.Millisecond)
	post(0, up)
	return 0
}
func run(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "status":
		locked, ok := readState()
		if !ok {
			return unavailable("cannot read the console lock state")
		}
		if locked {
			fmt.Println("locked")
			return 0
		}
		fmt.Println("unlocked")
		return 1
	case "capabilities":
		lock, _ := login()
		fmt.Println("direct.symbol=" + map[bool]string{true: "available", false: "unavailable"}[lock != nil])
		fmt.Println("hotkey.accessibility=" + map[bool]string{true: "authorized", false: "unauthorized"}[authorized()])
	case "direct":
		lock, reason := login()
		if lock == nil {
			return unavailable(reason)
		}
		lock()
	case "hotkey":
		return hotkey()
	case "help", "-h", "--help":
		fmt.Println(usage)
	default:
		fmt.Fprintln(os.Stderr, "omcli lockscreen: unknown helper command:", args[0])
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	return 0
}
