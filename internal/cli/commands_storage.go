package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/philipota/minicloud/internal/vfs"
)

const storageUsage = `usage:
  minicloudctl storage init --volume DIR --passphrase-file FILE
  minicloudctl storage import --volume DIR --source FILE --path /virt/file --passphrase-file FILE [--json]
  minicloudctl storage sync --volume DIR --source DIR --path /prefix --passphrase-file FILE [--delete] [--json]
  minicloudctl storage list --volume DIR --passphrase-file FILE [--path /] [--json]
  minicloudctl storage stat --volume DIR --path /virt/file --passphrase-file FILE [--json]
  minicloudctl storage export --volume DIR --path /virt/path --output PATH --passphrase-file FILE
  minicloudctl storage remove --volume DIR --path /virt/path --passphrase-file FILE [--recursive] [--yes] [--json]
  minicloudctl storage check --volume DIR --passphrase-file FILE [--json]
  minicloudctl storage gc --volume DIR --passphrase-file FILE [--yes] [--json]
  minicloudctl storage rotate-passphrase --volume DIR --passphrase-file FILE --new-passphrase-file FILE`

func writeLocalJSON(w io.Writer, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

func runStorage(ctx context.Context, env *Env, globals Globals, args []string) int {
	_ = ctx
	_ = globals
	out, errOut := io.Writer(env.Stdout), io.Writer(env.Stderr)
	if out == nil {
		out = io.Discard
	}
	if errOut == nil {
		errOut = io.Discard
	}
	if len(args) == 0 {
		fmt.Fprintln(errOut, storageUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(errOut, err)
		return 1
	}
	parse := func(name string, args []string, configure func(fs *flag.FlagSet)) (bool, error) {
		fs := flag.NewFlagSet(name, flag.ContinueOnError)
		fs.SetOutput(errOut)
		configure(fs)
		if err := fs.Parse(args); err != nil {
			return false, err
		}
		return true, nil
	}
	switch args[0] {
	case "init":
		var volume, pass string
		if ok, err := parse("storage init", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		if err := vfs.InitVolume(volume, pass); err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "volume de stockage virtuel initialisé:", volume)
		return 0
	case "import":
		var volume, pass, source, virtualPath string
		var asJSON bool
		if ok, err := parse("storage import", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.StringVar(&source, "source", "", "source file")
			fs.StringVar(&virtualPath, "path", "", "virtual destination path")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" || source == "" || virtualPath == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		result, err := vfs.PutFile(volume, pass, virtualPath, source)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := writeLocalJSON(out, result); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "fichier importé: %s (%d octets, %d chunk(s))\n", result.Path, result.Size, result.Chunks)
		return 0
	case "sync":
		var volume, pass, source, virtualRoot string
		var deleteMissing, asJSON bool
		if ok, err := parse("storage sync", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.StringVar(&source, "source", "", "source directory")
			fs.StringVar(&virtualRoot, "path", "/", "virtual destination prefix")
			fs.BoolVar(&deleteMissing, "delete", false, "remove virtual entries missing from source")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" || source == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		result, err := vfs.SyncDirectory(volume, pass, source, virtualRoot, deleteMissing)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := writeLocalJSON(out, result); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "synchronisation terminée: %d ajouté(s), %d mis à jour, %d inchangé(s), %d supprimé(s)\n",
			result.Added, result.Updated, result.Unchanged, result.Removed)
		return 0
	case "list":
		var volume, pass, virtualPath string
		var asJSON bool
		if ok, err := parse("storage list", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.StringVar(&virtualPath, "path", "/", "virtual path prefix")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		entries, err := vfs.ListEntries(volume, pass, virtualPath)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := writeLocalJSON(out, entries); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "%-40s %12s %-20s %s\n", "PATH", "SIZE", "MODIFIED", "SHA256")
		for _, entry := range entries {
			fmt.Fprintf(out, "%-40s %12d %-20s %s\n", entry.Path, entry.Size, entry.ModTime.UTC().Format("2006-01-02T15:04:05Z"), entry.SHA256)
		}
		return 0
	case "stat":
		var volume, pass, virtualPath string
		var asJSON bool
		if ok, err := parse("storage stat", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.StringVar(&virtualPath, "path", "", "virtual path")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" || virtualPath == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		entry, err := vfs.StatEntry(volume, pass, virtualPath)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := writeLocalJSON(out, entry); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "%s\nsize: %d\nsha256: %s\nchunks: %d\n", entry.Path, entry.Size, entry.SHA256, len(entry.Chunks))
		return 0
	case "export":
		var volume, pass, virtualPath, outputPath string
		if ok, err := parse("storage export", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.StringVar(&virtualPath, "path", "", "virtual file or directory path")
			fs.StringVar(&outputPath, "output", "", "destination file or directory")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" || virtualPath == "" || outputPath == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		if err := vfs.ExportPath(volume, pass, virtualPath, outputPath); err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "export terminé: %s -> %s\n", virtualPath, outputPath)
		return 0
	case "remove":
		var volume, pass, virtualPath string
		var recursive, yes, asJSON bool
		if ok, err := parse("storage remove", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.StringVar(&virtualPath, "path", "", "virtual path")
			fs.BoolVar(&recursive, "recursive", false, "remove a directory recursively")
			fs.BoolVar(&yes, "yes", false, "confirm removal")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" || virtualPath == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		if !yes {
			return fail(errors.New("--yes requis pour supprimer des entrées du volume"))
		}
		removed, err := vfs.RemovePath(volume, pass, virtualPath, recursive)
		if err != nil {
			return fail(err)
		}
		result := vfs.RemoveResult{Removed: removed}
		if asJSON {
			if err := writeLocalJSON(out, result); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "%d entrée(s) supprimée(s)\n", removed)
		return 0
	case "check":
		var volume, pass string
		var asJSON bool
		if ok, err := parse("storage check", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		report, err := vfs.Check(volume, pass)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := writeLocalJSON(out, report); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "volume valide: %d fichier(s), %d chunk(s) uniques, %d objet(s), %d orphelin(s)\n",
			report.Files, report.UniqueChunks, report.Objects, report.UnreferencedObjects)
		return 0
	case "gc":
		var volume, pass string
		var yes, asJSON bool
		if ok, err := parse("storage gc", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
			fs.BoolVar(&yes, "yes", false, "confirm garbage collection")
			fs.BoolVar(&asJSON, "json", false, "output JSON")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		if !yes {
			return fail(errors.New("--yes requis pour supprimer les chunks orphelins"))
		}
		result, err := vfs.GC(volume, pass)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := writeLocalJSON(out, result); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Fprintf(out, "%d chunk(s) orphelin(s) supprimé(s), %d octets libérés\n", result.RemovedObjects, result.FreedBytes)
		return 0
	case "rotate-passphrase", "rotate":
		var volume, pass, newPass string
		if ok, err := parse("storage rotate-passphrase", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&volume, "volume", "", "volume directory")
			fs.StringVar(&pass, "passphrase-file", "", "current passphrase file")
			fs.StringVar(&newPass, "new-passphrase-file", "", "new passphrase file")
		}); !ok {
			return 2
		} else if err != nil {
			return 1
		}
		if volume == "" || pass == "" || newPass == "" {
			fmt.Fprintln(errOut, storageUsage)
			return 2
		}
		if err := vfs.RotatePassphrase(volume, pass, newPass); err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "mot de passe du volume modifié")
		return 0
	default:
		fmt.Fprintln(errOut, storageUsage)
		return 2
	}
}
