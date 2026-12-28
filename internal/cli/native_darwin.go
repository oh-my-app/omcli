package cli

import (
	"os"
	"runtime"

	"github.com/oh-my-brew/omcli/internal/lockscreen"
	"github.com/oh-my-brew/omcli/internal/sidecar"
)

// Bind only a native child to the startup thread, before main can migrate.
func init() {
	if len(os.Args) > 1 && (os.Args[1] == lockMode || os.Args[1] == sidecarMode) {
		runtime.LockOSThread()
	}
}

func native(mode string, args []string) int {
	if mode == lockMode {
		return lockscreen.Run(args)
	}
	return sidecar.Run(args)
}
