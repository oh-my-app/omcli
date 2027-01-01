package main

import (
	"os"

	"github.com/oh-my-app/omcli/internal/cli"
)

var version string

func main() {
	os.Exit(cli.Main(version, os.Args[1:]))
}
