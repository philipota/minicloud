package cli

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const transitUsage = `usage:
  minicloudctl transit keys create NAME [--type aes256-gcm96|aes128-gcm96|chacha20-poly1305] [--derived] [--convergent]
  minicloudctl transit keys list
  minicloudctl transit keys get NAME
  minicloudctl transit keys rotate NAME [--version N] [--min-encryption-version N]
  minicloudctl transit keys delete NAME --yes
  minicloudctl transit encrypt NAME (--plaintext TEXT | --plaintext-file FILE) [--context TEXT] [--associated-data TEXT] [--key-version N]
  minicloudctl transit decrypt NAME (--ciphertext CT | --ciphertext-file FILE) [--context TEXT] [--associated-data TEXT] [--raw]
  minicloudctl transit rewrap NAME (--ciphertext CT | --ciphertext-file FILE) [--context TEXT] [--associated-data TEXT]`

func readTransitText(env *Env, value, file, label string) ([]byte, error) {
	if value != "" && file != "" {
		return nil, fmt.Errorf("%s et %s-file sont exclusifs", label, label)
	}
	if file != "" {
		if file == "-" {
			if env.Stdin == nil {
				return nil, errors.New("stdin indisponible")
			}
			return io.ReadAll(env.Stdin)
		}
		return os.ReadFile(file)
	}
	if value != "" {
		return []byte(value), nil
	}
	return nil, fmt.Errorf("--%s ou --%s-file requis", label, label)
}

func runTransit(ctx context.Context, env *Env, globals Globals, rest []string) int {
	if len(rest) > 0 && rest[0] == "keys" {
		rest = rest[1:]
	}
	if len(rest) < 1 {
		fmt.Fprintln(env.Stderr, transitUsage)
		return 2
	}
	client, err := newCoreClient(env, globals)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	if err := runTransitCommand(ctx, client, env, globals, rest[0], rest[1:]); err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	return 0
}

func runTransitCommand(ctx context.Context, client *APIClient, env *Env, globals Globals, sub string, args []string) error {
	base := tenantBase(client) + "/transit"
	switch sub {
	case "create":
		var keyType string
		var derived, convergent bool
		rest, err := parseFlags(env, "transit keys create", args, func(fs *flag.FlagSet) {
			fs.StringVar(&keyType, "type", "aes256-gcm96", "key type")
			fs.BoolVar(&derived, "derived", false, "derive per-context keys")
			fs.BoolVar(&convergent, "convergent", false, "enable convergent encryption (requires --derived)")
		})
		if err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de clé requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/keys", map[string]any{"name": rest[0], "type": keyType, "derived": derived, "convergent": convergent}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base+"/keys", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{
				strField(item, "name"), strField(item, "type"), strField(item, "derived"), strField(item, "convergent"),
				strField(item, "latestVersion"), strField(item, "minEncryptionVersion"), strField(item, "updatedAt"),
			})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "TYPE", "DERIVED", "CONVERGENT", "LATEST", "MIN_VERSION", "UPDATED"}, Rows: rows})
	case "get":
		if len(args) < 1 {
			return errors.New("nom de clé requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base+"/keys/"+esc(args[0]), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "rotate":
		var expected, minVersion int
		rest, err := parseFlags(env, "transit keys rotate", args, func(fs *flag.FlagSet) {
			fs.IntVar(&expected, "version", 0, "expected latest version (If-Match)")
			fs.IntVar(&minVersion, "min-encryption-version", 0, "minimum version allowed for new encryptions")
		})
		if err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de clé requis")
		}
		headers := map[string]string{}
		if expected > 0 {
			headers["If-Match"] = fmt.Sprintf(`"%d"`, expected)
		}
		body := map[string]any{}
		if minVersion > 0 {
			body["minEncryptionVersion"] = minVersion
		}
		var out map[string]any
		if err := client.DoWithHeaders(ctx, http.MethodPost, base+"/keys/"+esc(rest[0])+"/rotate", body, headers, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "transit keys delete", args, func(fs *flag.FlagSet) {
			fs.BoolVar(&yes, "yes", false, "confirm key deletion")
		})
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de clé requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/keys/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	case "encrypt":
		var plaintext, plaintextFile, contextValue, aad string
		var keyVersion int
		rest, err := parseFlags(env, "transit encrypt", args, func(fs *flag.FlagSet) {
			fs.StringVar(&plaintext, "plaintext", "", "plaintext value")
			fs.StringVar(&plaintextFile, "plaintext-file", "", "plaintext file (or - for stdin)")
			fs.StringVar(&contextValue, "context", "", "key derivation context")
			fs.StringVar(&aad, "associated-data", "", "AEAD associated data")
			fs.IntVar(&keyVersion, "key-version", 0, "key version (0 = latest)")
		})
		if err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de clé requis")
		}
		rawPlain, err := readTransitText(env, plaintext, plaintextFile, "plaintext")
		if err != nil {
			return err
		}
		defer clear(rawPlain)
		body := map[string]any{
			"name":           rest[0],
			"plaintext":      base64.StdEncoding.EncodeToString(rawPlain),
			"context":        base64.StdEncoding.EncodeToString([]byte(contextValue)),
			"associatedData": base64.StdEncoding.EncodeToString([]byte(aad)),
			"keyVersion":     keyVersion,
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/encrypt", body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "decrypt":
		var ciphertext, ciphertextFile, contextValue, aad string
		var rawOutput bool
		rest, err := parseFlags(env, "transit decrypt", args, func(fs *flag.FlagSet) {
			fs.StringVar(&ciphertext, "ciphertext", "", "ciphertext value")
			fs.StringVar(&ciphertextFile, "ciphertext-file", "", "ciphertext file (or - for stdin)")
			fs.StringVar(&contextValue, "context", "", "key derivation context")
			fs.StringVar(&aad, "associated-data", "", "AEAD associated data")
			fs.BoolVar(&rawOutput, "raw", false, "write raw plaintext bytes instead of JSON")
		})
		if err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de clé requis")
		}
		rawCipher, err := readTransitText(env, ciphertext, ciphertextFile, "ciphertext")
		if err != nil {
			return err
		}
		body := map[string]any{
			"name":           rest[0],
			"ciphertext":     strings.TrimSpace(string(rawCipher)),
			"context":        base64.StdEncoding.EncodeToString([]byte(contextValue)),
			"associatedData": base64.StdEncoding.EncodeToString([]byte(aad)),
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/decrypt", body, &out); err != nil {
			return err
		}
		if rawOutput {
			encoded, _ := out["plaintext"].(string)
			plain, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return errors.New("plaintext base64 invalide dans la réponse")
			}
			defer clear(plain)
			if _, err := env.Stdout.Write(plain); err != nil {
				return err
			}
			return nil
		}
		return writeCommandOutput(env, globals, out, nil)
	case "rewrap":
		var ciphertext, ciphertextFile, contextValue, aad string
		rest, err := parseFlags(env, "transit rewrap", args, func(fs *flag.FlagSet) {
			fs.StringVar(&ciphertext, "ciphertext", "", "ciphertext value")
			fs.StringVar(&ciphertextFile, "ciphertext-file", "", "ciphertext file (or - for stdin)")
			fs.StringVar(&contextValue, "context", "", "key derivation context")
			fs.StringVar(&aad, "associated-data", "", "AEAD associated data")
		})
		if err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de clé requis")
		}
		rawCipher, err := readTransitText(env, ciphertext, ciphertextFile, "ciphertext")
		if err != nil {
			return err
		}
		body := map[string]any{
			"name":           rest[0],
			"ciphertext":     strings.TrimSpace(string(rawCipher)),
			"context":        base64.StdEncoding.EncodeToString([]byte(contextValue)),
			"associatedData": base64.StdEncoding.EncodeToString([]byte(aad)),
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/rewrap", body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	default:
		return errors.New("sous-commande transit inconnue")
	}
}
