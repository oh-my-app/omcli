// Adapted from SidecarLauncher. See LICENSE-SIDECARLAUNCHER.
package main

import (
	"fmt"
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"
)

const usage = `Usage: omcli sidecar <command> [device]

Commands:
  list                   List reachable Sidecar devices
  connect [DEVICE]       Connect DEVICE, or the only reachable device
  disconnect [DEVICE]    Disconnect DEVICE, or the only connected device
  help                   Show this help`

var sel = objc.RegisterName

func init()                         { runtime.LockOSThread() }
func main()                         { os.Exit(run(os.Args[1:])) }
func fail(code int, msg string) int { fmt.Fprintln(os.Stderr, "omcli sidecar:", msg); return code }
func supports(id objc.ID, method string) bool {
	return id != 0 && objc.Send[bool](id, sel("respondsToSelector:"), sel(method))
}
func text(s objc.ID) string {
	if s == 0 {
		return ""
	}
	return objc.Send[string](s, sel("UTF8String"))
}

func devices(manager objc.ID, method string) ([]device, string) {
	msg := "the current macOS Sidecar framework does not provide " + method
	if !supports(manager, method) {
		return nil, msg
	}
	list := manager.Send(sel(method))
	if !supports(list, "count") || !supports(list, "objectAtIndex:") {
		return nil, msg
	}
	var result []device
	for i, n := uintptr(0), objc.Send[uintptr](list, sel("count")); i < n; i++ {
		obj := list.Send(sel("objectAtIndex:"), i)
		if !supports(obj, "name") {
			return nil, "Sidecar returned a device without a name"
		}
		name := obj.Send(sel("name"))
		if !supports(name, "UTF8String") {
			return nil, "Sidecar returned a device without a name"
		}
		result = append(result, device{text(name), uintptr(obj)})
	}
	return result, ""
}
func sorted(ds []device) []device {
	all := append([]device(nil), ds...)
	sort.SliceStable(all, func(i, j int) bool {
		left, right := objc.ID(all[i].id).Send(sel("name")), objc.ID(all[j].id).Send(sel("name"))
		return objc.Send[int64](left, sel("localizedStandardCompare:"), right) < 0
	})
	return all
}
func operate(manager objc.ID, d device, method string) int {
	if !supports(manager, method) {
		return fail(4, "the current macOS Sidecar framework does not support this operation")
	}
	// Copy NSError's text on the callback thread. The framework owns any
	// asynchronous copy of the block. Never close the channel on timeout.
	done := make(chan string, 1)
	block := objc.NewBlock(func(_ objc.Block, err objc.ID) {
		msg := ""
		if err != 0 {
			msg = text(err.Send(sel("localizedDescription")))
			if msg == "" {
				msg = "operation failed"
			}
		}
		select {
		case done <- msg:
		default:
		}
	})
	defer block.Release()
	manager.Send(sel(method), objc.ID(d.id), block)
	select {
	case msg := <-done:
		if msg != "" {
			return fail(4, msg)
		}
	case <-time.After(30 * time.Second):
		return fail(4, "operation timed out")
	}
	return 0
}
func run(args []string) (code int) {
	defer func() {
		if recover() != nil {
			code = fail(4, "SidecarCore is unavailable on this Mac")
		}
	}()
	if len(args) == 0 {
		fmt.Println(usage)
		return 1
	}
	cmd := args[0]
	args = args[1:]
	switch cmd {
	case "help", "-h", "--help":
		if len(args) > 0 {
			return fail(1, "help does not accept arguments")
		}
		fmt.Println(usage)
		return 0
	case "list":
		if len(args) > 0 {
			return fail(1, "list does not accept arguments")
		}
	case "connect", "disconnect":
		if len(args) > 1 {
			return fail(1, cmd+" accepts at most one device name")
		}
	default:
		return fail(1, "unknown command: "+cmd)
	}
	for _, path := range []string{"Frameworks/Foundation.framework/Foundation", "PrivateFrameworks/SidecarCore.framework/SidecarCore"} {
		if _, err := purego.Dlopen("/System/Library/"+path, purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			return fail(4, "SidecarCore is unavailable on this Mac")
		}
	}
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	class := objc.ID(objc.GetClass("SidecarDisplayManager"))
	const unavailable = "SidecarDisplayManager is unavailable on this macOS version"
	if !supports(class, "sharedManager") {
		return fail(4, unavailable)
	}
	manager := class.Send(sel("sharedManager"))
	if manager == 0 {
		return fail(4, unavailable)
	}
	disconnect := cmd == "disconnect"
	method := "devices"
	if disconnect {
		method = "connectedDevices"
	}
	ds, msg := devices(manager, method)
	if msg != "" {
		return fail(4, msg)
	}
	if cmd == "list" {
		if len(ds) == 0 {
			return fail(2, "no reachable Sidecar devices found")
		}
		for _, d := range sorted(ds) {
			fmt.Println(d.name)
		}
		return 0
	}
	d, rc, msg := selectDevice(ds, args, disconnect)
	if msg != "" {
		if rc == 0 {
			fmt.Println(msg)
			return 0
		}
		if len(ds) > 0 {
			heading := "available devices:"
			if len(args) == 0 {
				heading = "multiple reachable Sidecar devices found:"
				if disconnect {
					heading = "multiple Sidecar devices are connected:"
				}
			}
			fail(rc, heading)
			for _, item := range sorted(ds) {
				fail(rc, "  "+item.name)
			}
		}
		return fail(rc, msg)
	}
	method = "disconnectFromDevice:completion:"
	if !disconnect {
		connected, msg := devices(manager, "connectedDevices")
		if msg != "" {
			return fail(4, msg)
		}
		for _, item := range connected {
			if strings.EqualFold(item.name, d.name) {
				fmt.Println("already connected:", d.name)
				return 0
			}
		}
		method = "connectToDevice:completion:"
	}
	if rc := operate(manager, d, method); rc != 0 {
		return rc
	}
	fmt.Println(cmd+"ed:", d.name)
	return 0
}
