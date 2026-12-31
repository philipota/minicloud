package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/minicloud/internal/cryptomigration"
	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/secrets"
)

const securityUsage = `usage:
  minicloudctl security migrate-crypto --state-dir DIR (--dry-run | --apply) [--resume] [--batch-size N] [--json]

  --dry-run       analyse les lignes sans aucune écriture
  --apply         migre les lignes legacy vers les enveloppes Tink par lots
  --resume        reprend après le curseur persisté (après interruption)
  La lecture legacy reste assurée; aucun secret n'est affiché.`

func runSecurity(ctx context.Context, env *Env, globals Globals, args []string) int {
	_ = globals
	out, errOut := io.Writer(env.Stdout), io.Writer(env.Stderr)
	if out == nil {
		out = io.Discard
	}
	if errOut == nil {
		errOut = io.Discard
	}
	if len(args) == 0 {
		fmt.Fprintln(errOut, securityUsage)
		return 2
	}
	if args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprintln(out, securityUsage)
		return 0
	}
	if args[0] != "migrate-crypto" {
		fmt.Fprintln(errOut, securityUsage)
		return 2
	}
	fs := flag.NewFlagSet("security migrate-crypto", flag.ContinueOnError)
	fs.SetOutput(errOut)
	stateDir := fs.String("state-dir", "/var/lib/minicloud", "state directory")
	dryRun := fs.Bool("dry-run", false, "report pending rows without modifying data")
	apply := fs.Bool("apply", false, "migrate legacy rows to Tink envelopes")
	resume := fs.Bool("resume", false, "resume from the persisted cursor")
	batchSize := fs.Int("batch-size", 50, "rows per batch")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() > 0 || *dryRun == *apply || *batchSize <= 0 || strings.TrimSpace(*stateDir) == "" {
		fmt.Fprintln(errOut, securityUsage)
		return 2
	}
	keyPath := ""
	if env.Getenv != nil {
		keyPath = strings.TrimSpace(env.Getenv("MINICLOUD_MASTER_KEY_FILE"))
	}
	if keyPath == "" {
		keyPath = filepath.Join(*stateDir, "secrets.key")
	}
	if _, err := os.Stat(keyPath); err != nil {
		fmt.Fprintln(errOut, "clé maître introuvable")
		return 1
	}
	key, err := secrets.LoadOrCreateKey(keyPath)
	if err != nil {
		fmt.Fprintln(errOut, "clé maître invalide")
		return 1
	}
	st, _, err := database.OpenStateStore(ctx, *stateDir)
	if err != nil {
		fmt.Fprintln(errOut, "ouverture de la base impossible:", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	sec, err := secrets.NewService(st, key)
	if err != nil {
		fmt.Fprintln(errOut, "initialisation du chiffrement impossible")
		return 1
	}
	migrator := cryptomigration.New(st, sec)
	if !*asJSON {
		migrator.OnBatch = func(rep cryptomigration.Report) {
			fmt.Fprintf(out, "lot %d: analysés=%d migrés=%d déjà=%d en_attente=%d\n",
				rep.Batches, rep.Scanned, rep.Migrated, rep.AlreadyMigrated, rep.Pending)
		}
	}
	report, err := migrator.Run(ctx, cryptomigration.Options{
		DryRun: *dryRun, Apply: *apply, Resume: *resume, BatchSize: *batchSize,
	})
	if err != nil {
		if *asJSON {
			_ = writeLocalJSON(out, report)
		}
		fmt.Fprintln(errOut, err)
		return 1
	}
	if *asJSON {
		if err := writeLocalJSON(out, report); err != nil {
			fmt.Fprintln(errOut, "encodage JSON impossible")
			return 1
		}
		return 0
	}
	fmt.Fprintf(out, "migration chiffrement: mode=%s analysés=%d migrés=%d déjà=%d en_attente=%d conflits=%d illisibles=%d lots=%d terminé=%t\n",
		report.Mode, report.Scanned, report.Migrated, report.AlreadyMigrated, report.Pending,
		report.Conflicts, report.Unreadable, report.Batches, report.Completed)
	return 0
}
