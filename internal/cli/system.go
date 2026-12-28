package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/backup"
	"github.com/philipota/minicloud/internal/bootstrap"
	"github.com/philipota/minicloud/internal/version"
)

func versionString() string { return version.Version }

const systemUsage = `usage:
  minicloudctl system install [--archive PATH|URL | --github-repo OWNER/REPO --version latest|VERSION] [options]
    options incluent --database sqlite|mariadb|postgresql|mariadb-external|postgresql-external|tidb-external et --app-user
  minicloudctl system update [--archive PATH|URL | --github-repo OWNER/REPO --version latest|VERSION] [options]
  minicloudctl system rollback [--restore-state --yes] [--prefix DIR]
  minicloudctl system status [--prefix DIR] [--json]
  minicloudctl system provider install [--prefix DIR] [--from-version VERSION] [--to DIR] [--tfrc FILE]
  minicloudctl system bootstrap --state-dir DIR [--listen ADDR] [--public-url URL] [--admin-email EMAIL] [--database MODE] [--systemd]
  minicloudctl system backup --state-dir DIR --output FILE --passphrase-file FILE
  minicloudctl system restore --archive FILE --state-dir DIR --passphrase-file FILE [--resource UID]
  minicloudctl system edge-restore --state-dir DIR --file FILE [--yes]
  minicloudctl system backup-repo init|snapshot|list|restore|check|prune [options]
  minicloudctl release build --version VERSION --output DIR [--os linux] [--arch amd64]`

func systemEnv(env Env) (io.Writer, io.Writer, *time.Time) {
	out, errOut := env.Stdout, env.Stderr
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	return out, errOut, nil
}

func RunSystem(args []string, env Env) int {
	out, errOut, _ := systemEnv(env)
	if len(args) == 0 {
		fmt.Fprintln(errOut, systemUsage)
		return 2
	}
	switch args[0] {
	case "--version":
		fmt.Fprintln(out, version.Version)
		return 0
	case "--help", "-h", "help":
		fmt.Fprintln(out, systemUsage)
		return 0
	case "install", "update", "rollback", "status", "provider":
		return runSystemLifecycle(context.Background(), env, args)
	case "bootstrap":
		fs := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
		fs.SetOutput(errOut)
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		listen := fs.String("listen", "127.0.0.1:8443", "listen address")
		public := fs.String("public-url", "https://localhost", "public URL")
		email := fs.String("admin-email", "", "admin email")
		systemd := fs.Bool("systemd", false, "install systemd unit")
		dbMode := fs.String("database", "", "control-plane database mode")
		dbDSNFile := fs.String("database-dsn-file", "", "file containing external database DSN")
		appUser := fs.String("app-user", "", "Unix account owning container-generated files")
		appGroup := fs.String("app-group", "", "Unix group owning container-generated files")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		res, err := bootstrap.Bootstrap(context.Background(), bootstrap.Options{StateDir: *state, ListenAddr: *listen, PublicURL: *public, AdminEmail: *email, Systemd: *systemd, DatabaseMode: *dbMode, DatabaseDSNFile: *dbDSNFile, AppUser: *appUser, AppGroup: *appGroup})
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		raw, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(out, string(raw))
		return 0
	case "backup-repo":
		return runSystemBackupRepo(context.Background(), args[1:], out, errOut)
	case "backup":
		fs := flag.NewFlagSet("backup", flag.ContinueOnError)
		fs.SetOutput(errOut)
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		output := fs.String("output", "", "archive file")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *output == "" || *pass == "" {
			fmt.Fprintln(errOut, systemUsage)
			return 2
		}
		if err := backup.Create(context.Background(), *state, *output, *pass); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, "sauvegarde créée:", *output)
		return 0
	case "edge-restore":
		fs := flag.NewFlagSet("edge-restore", flag.ContinueOnError)
		fs.SetOutput(errOut)
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		file := fs.String("file", "", "edge backup file (absolute or relative to <state-dir>/edge/backups)")
		yes := fs.Bool("yes", false, "confirm destructive Corvus restore and runtime restart")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if strings.TrimSpace(*file) == "" || !*yes {
			fmt.Fprintln(errOut, "usage: minicloudctl system edge-restore --state-dir DIR --file FILE --yes")
			return 2
		}
		mgr, closeFn, err := bootstrap.OpenEdgeManager(context.Background(), *state)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		defer func() { _ = closeFn() }()
		if err := mgr.RestoreBackupFile(context.Background(), *file); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, "restauration edge terminée:", *file)
		return 0
	case "restore":
		fs := flag.NewFlagSet("restore", flag.ContinueOnError)
		fs.SetOutput(errOut)
		archive := fs.String("archive", "", "archive file")
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		resource := fs.String("resource", "", "restore only one resource UID")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *archive == "" || *pass == "" {
			fmt.Fprintln(errOut, systemUsage)
			return 2
		}
		if err := backup.Restore(context.Background(), *archive, *state, *pass, *resource); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, "restauration terminée vers", *state)
		return 0
	default:
		fmt.Fprintln(errOut, systemUsage)
		return 2
	}
}
