package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/philipota/arp-homelab/cloud/internal/bootstrap"
	"github.com/philipota/arp-homelab/cloud/internal/version"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version.Version)
		return
	}
	if len(os.Args) < 2 || os.Args[1] != "bootstrap" {
		fmt.Fprintln(os.Stderr, "usage: cloudctl bootstrap --state-dir DIR [--listen ADDR] [--public-url URL] [--systemd]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("bootstrap", flag.ExitOnError)
	state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
	listen := fs.String("listen", "127.0.0.1:8443", "listen address")
	public := fs.String("public-url", "https://localhost", "public URL")
	email := fs.String("admin-email", "", "admin email")
	systemd := fs.Bool("systemd", false, "install systemd unit")
	_ = fs.Parse(os.Args[2:])
	res, err := bootstrap.Bootstrap(context.Background(), bootstrap.Options{StateDir: *state, ListenAddr: *listen, PublicURL: *public, AdminEmail: *email, Systemd: *systemd})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(raw))
}
