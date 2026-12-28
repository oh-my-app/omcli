package sidecar

import "strings"

type device struct {
	name string
	id   uintptr
}

func selectDevice(devices []device, request []string, disconnect bool) (device, int, string) {
	if len(request) > 0 {
		for _, d := range devices {
			if strings.EqualFold(d.name, request[0]) {
				return d, 0, ""
			}
		}
		return device{}, 3, "device is not available: " + request[0]
	}
	switch len(devices) {
	case 0:
		if disconnect {
			return device{}, 0, "no Sidecar devices are connected"
		}
		return device{}, 2, "no reachable Sidecar devices found"
	case 1:
		return devices[0], 0, ""
	default:
		return device{}, 3, "specify a device name"
	}
}
