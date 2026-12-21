package main

import (
	"fmt"
	"os"

	"github.com/philipota/arp-homelab/cloud/internal/version"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version.Version)
		return
	}
	fmt.Fprintln(os.Stderr, "cloudctl: not implemented")
	os.Exit(2)
}
