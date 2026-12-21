package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/philipota/arp-homelab/cloud/internal/backup"
	"github.com/philipota/arp-homelab/cloud/internal/bootstrap"
	"github.com/philipota/arp-homelab/cloud/internal/version"
)

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  cloudctl bootstrap --state-dir DIR [--listen ADDR] [--public-url URL] [--systemd]
  cloudctl backup --state-dir DIR --output FILE --passphrase-file FILE
  cloudctl restore --archive FILE --state-dir DIR --passphrase-file FILE [--resource UID]`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "--version":
		fmt.Println(version.Version)
	case "bootstrap":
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
	case "backup":
		fs := flag.NewFlagSet("backup", flag.ExitOnError)
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		output := fs.String("output", "", "archive file")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		_ = fs.Parse(os.Args[2:])
		if *output == "" || *pass == "" {
			usage()
			os.Exit(2)
		}
		if err := backup.Create(context.Background(), *state, *output, *pass); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("sauvegarde créée:", *output)
	case "restore":
		fs := flag.NewFlagSet("restore", flag.ExitOnError)
		archive := fs.String("archive", "", "archive file")
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		resource := fs.String("resource", "", "restore only one resource UID")
		_ = fs.Parse(os.Args[2:])
		if *archive == "" || *pass == "" {
			usage()
			os.Exit(2)
		}
		if err := backup.Restore(context.Background(), *archive, *state, *pass, *resource); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("restauration terminée vers", *state)
	default:
		usage()
		os.Exit(2)
	}
}
