package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/philipota/minicloud/internal/backup"
)

func runSystemBackupRepo(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo init|snapshot|list|restore|check|prune [options]")
		return 2
	}
	writeJSONOut := func(value any) int {
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, string(raw))
		return 0
	}
	switch args[0] {
	case "init":
		fs := flag.NewFlagSet("backup-repo init", flag.ContinueOnError)
		fs.SetOutput(errOut)
		repo := fs.String("repo", "", "backup repository directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *repo == "" || *pass == "" {
			fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo init --repo DIR --passphrase-file FILE [--json]")
			return 2
		}
		if err := backup.InitRepo(*repo, *pass); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if *asJSON {
			return writeJSONOut(map[string]any{"path": *repo})
		}
		fmt.Fprintln(out, "dépôt de sauvegarde initialisé:", *repo)
		return 0
	case "snapshot":
		fs := flag.NewFlagSet("backup-repo snapshot", flag.ContinueOnError)
		fs.SetOutput(errOut)
		repo := fs.String("repo", "", "backup repository directory")
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *repo == "" || *pass == "" {
			fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo snapshot --repo DIR --state-dir DIR --passphrase-file FILE [--json]")
			return 2
		}
		snap, err := backup.CreateSnapshot(ctx, *repo, *state, *pass)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		var size int64
		for _, f := range snap.Files {
			size += f.Size
		}
		if *asJSON {
			return writeJSONOut(map[string]any{"snapshotId": snap.ID, "files": len(snap.Files), "size": size})
		}
		fmt.Fprintf(out, "snapshot créé: %s (%d fichiers, %d octets)\n", snap.ID, len(snap.Files), size)
		return 0
	case "list":
		fs := flag.NewFlagSet("backup-repo list", flag.ContinueOnError)
		fs.SetOutput(errOut)
		repo := fs.String("repo", "", "backup repository directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *repo == "" || *pass == "" {
			fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo list --repo DIR --passphrase-file FILE [--json]")
			return 2
		}
		snaps, err := backup.ListSnapshots(*repo, *pass)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if *asJSON {
			if snaps == nil {
				snaps = []backup.SnapshotSummary{}
			}
			return writeJSONOut(snaps)
		}
		fmt.Fprintf(out, "%-38s %-20s %-16s %6s %12s\n", "ID", "CREATED", "SOURCE", "FILES", "BYTES")
		for _, snap := range snaps {
			fmt.Fprintf(out, "%-38s %-20s %-16s %6d %12d\n",
				snap.ID, snap.CreatedAt.UTC().Format(time.RFC3339), snap.Source, snap.Files, snap.Size)
		}
		return 0
	case "restore":
		fs := flag.NewFlagSet("backup-repo restore", flag.ContinueOnError)
		fs.SetOutput(errOut)
		repo := fs.String("repo", "", "backup repository directory")
		state := fs.String("state-dir", "/var/lib/minicloud", "state directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		snapshot := fs.String("snapshot", "latest", "snapshot ID or latest")
		resource := fs.String("resource", "", "restore only one resource UID")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *repo == "" || *pass == "" {
			fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo restore --repo DIR --snapshot ID|latest --state-dir DIR --passphrase-file FILE [--resource UID] [--json]")
			return 2
		}
		if err := backup.RestoreSnapshot(ctx, *repo, *pass, *snapshot, *state, *resource); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if *asJSON {
			restoredID := *snapshot
			if restoredID == "" || restoredID == "latest" {
				if snaps, lerr := backup.ListSnapshots(*repo, *pass); lerr == nil && len(snaps) > 0 {
					restoredID = snaps[0].ID
				}
			}
			return writeJSONOut(map[string]any{"restored": true, "snapshotId": restoredID})
		}
		fmt.Fprintf(out, "restauration terminée vers %s (snapshot %s)\n", *state, *snapshot)
		return 0
	case "check":
		fs := flag.NewFlagSet("backup-repo check", flag.ContinueOnError)
		fs.SetOutput(errOut)
		repo := fs.String("repo", "", "backup repository directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		snapshot := fs.String("snapshot", "", "snapshot ID or latest (default: all snapshots)")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *repo == "" || *pass == "" {
			fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo check --repo DIR --passphrase-file FILE [--snapshot ID|latest] [--json]")
			return 2
		}
		report, err := backup.VerifyRepo(*repo, *pass, *snapshot)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if *asJSON {
			return writeJSONOut(report)
		}
		fmt.Fprintf(out, "dépôt valide: %d snapshot(s), %d fichier(s), %d chunk(s) uniques, %d objet(s)\n",
			report.Snapshots, report.Files, report.UniqueChunks, report.Objects)
		return 0
	case "prune":
		fs := flag.NewFlagSet("backup-repo prune", flag.ContinueOnError)
		fs.SetOutput(errOut)
		repo := fs.String("repo", "", "backup repository directory")
		pass := fs.String("passphrase-file", "", "backup passphrase file")
		keepLast := fs.Int("keep-last", 0, "keep the N most recent snapshots")
		keepDaily := fs.Int("keep-daily", 0, "keep the most recent snapshot per day for N days")
		keepWeekly := fs.Int("keep-weekly", 0, "keep the most recent snapshot per ISO week for N weeks")
		keepMonthly := fs.Int("keep-monthly", 0, "keep the most recent snapshot per month for N months")
		dryRun := fs.Bool("dry-run", false, "show what would be removed")
		yes := fs.Bool("yes", false, "confirm deletion")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *repo == "" || *pass == "" {
			fmt.Fprintln(errOut, "usage: minicloudctl system backup-repo prune --repo DIR --passphrase-file FILE [--keep-last N] [--keep-daily N] [--keep-weekly N] [--keep-monthly N] [--dry-run] [--yes]")
			return 2
		}
		if !*dryRun && !*yes {
			fmt.Fprintln(errOut, "--yes requis pour supprimer des snapshots (ou utiliser --dry-run)")
			return 1
		}
		report, err := backup.PruneRepo(*repo, *pass, backup.PruneOptions{
			KeepLast: *keepLast, KeepDaily: *keepDaily, KeepWeekly: *keepWeekly, KeepMonthly: *keepMonthly, DryRun: *dryRun,
		})
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if *asJSON {
			return writeJSONOut(report)
		}
		mode := "supprimés"
		if report.DryRun {
			mode = "à supprimer (dry-run)"
		}
		fmt.Fprintf(out, "conservés: %d, %s: %d, objets supprimés: %d (%d octets)\n",
			len(report.Kept), mode, len(report.Removed), report.RemovedObjects, report.FreedBytes)
		for _, id := range report.Kept {
			fmt.Fprintln(out, "keep", id)
		}
		for _, id := range report.Removed {
			fmt.Fprintln(out, "remove", id)
		}
		return 0
	default:
		fmt.Fprintln(errOut, "sous-commande backup-repo inconnue")
		return 2
	}
}
