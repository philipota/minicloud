package main

import (
	"os"

	"github.com/philipota/arp-homelab/cloud/internal/cli"
)

func main() {
	os.Exit(cli.RunSystem(os.Args[1:], cli.DefaultEnv()))
}
