package main

import (
	"os"

	"github.com/oh-my-brew/omcli/internal/cli"
)

var version string

func main() {
	os.Exit(cli.Main(version, os.Args[1:]))
}
