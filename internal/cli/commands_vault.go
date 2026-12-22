package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

func parseVaultEntries(rawJSON string, pairs []string, clear bool) (map[string]string, bool, error) {
	hasInput := strings.TrimSpace(rawJSON) != "" || len(pairs) > 0 || clear
	if !hasInput {
		return nil, false, nil
	}
	entries := map[string]string{}
	if strings.TrimSpace(rawJSON) != "" {
		content := rawJSON
		if strings.HasPrefix(content, "@") {
			raw, err := os.ReadFile(strings.TrimPrefix(content, "@"))
			if err != nil {
				return nil, false, err
			}
			content = string(raw)
		}
		if err := json.Unmarshal([]byte(content), &entries); err != nil {
			return nil, false, fmt.Errorf("entries-json invalide: %w", err)
		}
		if entries == nil {
			entries = map[string]string{}
		}
	}
	if clear {
		entries = map[string]string{}
	}
	for _, pair := range pairs {
		idx := strings.Index(pair, "=")
		if idx <= 0 {
			return nil, false, errors.New("entrée invalide, format clé=valeur attendu")
		}
		entries[strings.TrimSpace(pair[:idx])] = pair[idx+1:]
	}
	return entries, true, nil
}

func vaultIfMatch(version int) map[string]string {
	if version <= 0 {
		return nil
	}
	return map[string]string{"If-Match": `"` + strconv.Itoa(version) + `"`}
}

func runVault(ctx context.Context, env *Env, globals Globals, rest []string) int {
	if len(rest) < 2 {
		fmt.Fprintln(env.Stderr, "usage: vault list|show|create|update|reveal|rotate|delete|history <args>")
		return 2
	}
	client, err := newCoreClient(env, globals)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	runErr := runVaultCommand(ctx, client, env, globals, rest[1], rest[2:])
	if runErr != nil {
		fmt.Fprintln(env.Stderr, runErr)
		return 1
	}
	return 0
}

func runVaultCommand(ctx context.Context, client *APIClient, env *Env, globals Globals, sub string, args []string) error {
	base := tenantBase(client) + "/vault/sets"
	switch sub {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name"), strField(item, "entryCount"), strField(item, "keyVersion"), strField(item, "version"), strField(item, "updatedAt")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME", "ENTRIES", "KEY_VERSION", "VERSION", "UPDATED"}, Rows: rows})
	case "show":
		if len(args) < 1 {
			return errors.New("uid requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base+"/"+esc(args[0]), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "create":
		var name, entriesJSON string
		var pairs stringListFlag
		if _, err := parseFlags(env, "vault create", args, func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "set name")
			fs.Var(&pairs, "entry", "entry key=value (repeatable)")
			fs.StringVar(&entriesJSON, "entries-json", "", "entries JSON object or @file")
		}); err != nil {
			return err
		}
		if strings.TrimSpace(name) == "" {
			return errors.New("--name requis")
		}
		entries, _, err := parseVaultEntries(entriesJSON, pairs, false)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, map[string]any{"name": strings.TrimSpace(name), "entries": entries}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "update":
		if len(args) < 1 {
			return errors.New("uid requis")
		}
		uid := args[0]
		var name, entriesJSON string
		var pairs stringListFlag
		var clear bool
		var version int
		if _, err := parseFlags(env, "vault update", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "new name")
			fs.Var(&pairs, "entry", "entry key=value (repeatable)")
			fs.StringVar(&entriesJSON, "entries-json", "", "entries JSON object or @file")
			fs.BoolVar(&clear, "clear-entries", false, "replace entries with an empty map")
			fs.IntVar(&version, "version", 0, "expected set version")
		}); err != nil {
			return err
		}
		var entries map[string]string
		var hasEntries bool
		var err error
		if len(pairs) > 0 && strings.TrimSpace(entriesJSON) == "" && !clear {
			// Partial update: merge the supplied entries with the current set.
			var current map[string]any
			if revealErr := client.Do(ctx, http.MethodPost, base+"/"+esc(uid)+"/reveal", nil, &current); revealErr != nil {
				return fmt.Errorf("lecture des entrées pour la fusion impossible (vault/reveal requis): %w", revealErr)
			}
			entries = map[string]string{}
			if rawEntries, ok := current["entries"].(map[string]any); ok {
				for k, v := range rawEntries {
					entries[k] = fmt.Sprint(v)
				}
			}
			additions, _, parseErr := parseVaultEntries("", pairs, false)
			if parseErr != nil {
				return parseErr
			}
			for k, v := range additions {
				entries[k] = v
			}
			hasEntries = true
		} else {
			entries, hasEntries, err = parseVaultEntries(entriesJSON, pairs, clear)
			if err != nil {
				return err
			}
		}
		body := map[string]any{"name": strings.TrimSpace(name)}
		if hasEntries {
			body["entries"] = entries
		}
		var out map[string]any
		if err := client.DoWithHeaders(ctx, http.MethodPut, base+"/"+esc(uid), body, vaultIfMatch(version), &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "reveal":
		if len(args) < 1 {
			return errors.New("uid requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/"+esc(args[0])+"/reveal", nil, &out); err != nil {
			return err
		}
		if strings.EqualFold(globals.Output, "table") || strings.EqualFold(globals.Output, "tsv") {
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "key"), strField(item, "value")})
			}
			if entries, ok := out["entries"].(map[string]any); ok {
				for k, v := range entries {
					rows = append(rows, []string{k, fmt.Sprint(v)})
				}
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"KEY", "VALUE"}, Rows: rows})
		}
		return writeCommandOutput(env, globals, out, nil)
	case "rotate":
		if len(args) < 1 {
			return errors.New("uid requis")
		}
		var version int
		rest, err := parseFlags(env, "vault rotate", args[1:], func(fs *flag.FlagSet) { fs.IntVar(&version, "version", 0, "expected set version") })
		if err != nil {
			return err
		}
		if len(rest) > 0 {
			return fmt.Errorf("arguments inattendus: %s", strings.Join(rest, " "))
		}
		var out map[string]any
		if err := client.DoWithHeaders(ctx, http.MethodPost, base+"/"+esc(args[0])+"/rotate", nil, vaultIfMatch(version), &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		if len(args) < 1 {
			return errors.New("uid requis")
		}
		var version int
		var yes bool
		rest, err := parseFlags(env, "vault delete", args[1:], func(fs *flag.FlagSet) {
			fs.IntVar(&version, "version", 0, "expected set version")
			fs.BoolVar(&yes, "yes", false, "confirm deletion")
		})
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) > 0 {
			return fmt.Errorf("arguments inattendus: %s", strings.Join(rest, " "))
		}
		if err := client.DoWithHeaders(ctx, http.MethodDelete, base+"/"+esc(args[0]), nil, vaultIfMatch(version), nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": args[0]}, nil)
	case "history", "versions":
		if len(args) < 1 {
			return errors.New("uid requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base+"/"+esc(args[0])+"/versions", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "version"), strField(item, "reason"), strField(item, "name"), strField(item, "keyVersion"), strField(item, "entryCount"), strField(item, "createdBy"), strField(item, "createdAt")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"VERSION", "REASON", "NAME", "KEY_VERSION", "ENTRIES", "BY", "CREATED"}, Rows: rows})
	default:
		return errors.New("sous-commande vault inconnue")
	}
}
