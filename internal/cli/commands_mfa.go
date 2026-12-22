package cli

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"strings"
)

func runIdentityMFA(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: identity mfa status|setup|confirm|disable|recovery|reset")
	}
	switch args[0] {
	case "status":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/me/mfa", nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "principalUid"), strField(out, "enabled"), strField(out, "pending"), strField(out, "recoveryCodesRemaining")}}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "ENABLED", "PENDING", "RECOVERY_CODES"}, Rows: rows})
	case "setup":
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/me/mfa/totp/setup", nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "confirm":
		code := ""
		var codeFlag string
		rest, err := parseFlags(env, "identity mfa confirm", args[1:], func(fs *flag.FlagSet) { fs.StringVar(&codeFlag, "code", "", "TOTP code") })
		if err != nil {
			return err
		}
		if len(rest) > 0 {
			code = rest[0]
		}
		if code == "" {
			code = codeFlag
		}
		if strings.TrimSpace(code) == "" {
			return errors.New("code TOTP requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/me/mfa/totp/confirm", map[string]any{"code": strings.TrimSpace(code)}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "disable":
		var password, code string
		var passwordStdin bool
		if _, err := parseFlags(env, "identity mfa disable", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&password, "password", "", "current password (discouraged in shell history)")
			fs.BoolVar(&passwordStdin, "password-stdin", false, "read current password from stdin")
			fs.StringVar(&code, "code", "", "TOTP or recovery code")
		}); err != nil {
			return err
		}
		body := map[string]any{}
		if passwordStdin {
			line, err := readPasswordInput(env, true, "")
			if err != nil {
				return err
			}
			password = line
		}
		if password != "" {
			body["password"] = password
		}
		if code != "" {
			body["code"] = strings.TrimSpace(code)
		}
		if len(body) == 0 {
			return errors.New("--password-stdin, --password ou --code requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/me/mfa/totp/disable", body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "recovery":
		if len(args) < 2 || args[1] != "regenerate" {
			return errors.New("usage: identity mfa recovery regenerate --code CODE")
		}
		var code string
		if _, err := parseFlags(env, "identity mfa recovery regenerate", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&code, "code", "", "TOTP or recovery code") }); err != nil {
			return err
		}
		if strings.TrimSpace(code) == "" {
			return errors.New("--code requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/me/mfa/recovery-codes/regenerate", map[string]any{"code": strings.TrimSpace(code)}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "reset":
		var yes bool
		rest, err := parseFlags(env, "identity mfa reset", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm MFA reset") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("uid utilisateur requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, tenantBase(client)+"/directory/users/"+esc(rest[0])+"/mfa/reset", nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	default:
		return errors.New("sous-commande identity mfa inconnue")
	}
}
