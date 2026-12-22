package main

import (
	"os"

	"github.com/philipota/minicloud/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.DefaultEnv()))
}
