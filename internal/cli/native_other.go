//go:build !darwin

package cli

import (
	"fmt"
	"os"
)

func native(mode string, _ []string) int {
	fmt.Fprintln(os.Stderr, "omcli: native operation requires macOS")
	if mode == lockMode {
		return 3
	}
	return 4
}
