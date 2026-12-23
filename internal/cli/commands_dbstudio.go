package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"strconv"
)

func runPlatformDBStudio(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: platform dbstudio status | connections | config get|set | resync | client-secret")
	}
	switch args[0] {
	case "status":
		if len(args) != 1 {
			return errors.New("usage: platform dbstudio status")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, client.TenantPath("/dbstudio/status"), nil, &out); err != nil {
			return err
		}
		status := asObject(out["status"])
		cfg := asObject(out["config"])
		rows := [][]string{{
			strField(status, "state"), strField(status, "message"), strField(cfg, "enabled"),
			strField(out, "effectiveUrl"), strField(out, "oidcIssuer"), strField(status, "instanceId"),
			strField(status, "listenerState"), strField(status, "canaryOk"),
		}}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"STATE", "MESSAGE", "ENABLED", "URL", "ISSUER", "INSTANCE", "LISTENER", "CANARY"},
			Rows:    rows,
		})
	case "connections":
		if len(args) != 1 {
			return errors.New("usage: platform dbstudio connections")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, client.TenantPath("/dbstudio/connections"), nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{
				strField(item, "id"), strField(item, "name"), strField(item, "engine"),
				strField(item, "database"), strField(item, "group"), strField(item, "readOnly"),
			})
		}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"ID", "NAME", "ENGINE", "DATABASE", "GROUP", "READ ONLY"},
			Rows:    rows,
		})
	case "config":
		if len(args) < 2 {
			return errors.New("usage: platform dbstudio config get | set [--enabled] [--studio-url URL] [--governance-schema S] [--instance-id ID] [--sealer-kid KID] [--sealer-public-key KEY] [--version N]")
		}
		switch args[1] {
		case "get":
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, client.TenantPath("/dbstudio/config"), nil, &out); err != nil {
				return err
			}
			cfg := asObject(out["config"])
			rows := [][]string{{
				strField(cfg, "enabled"), strField(out, "effectiveUrl"), strField(cfg, "governanceSchema"),
				strField(cfg, "instanceId"), strField(cfg, "sealerKid"), strField(cfg, "sealerPublicKey"),
				strField(out, "version"),
			}}
			return writeCommandOutput(env, globals, out, &Table{
				Columns: []string{"ENABLED", "EFFECTIVE URL", "SCHEMA", "INSTANCE", "KID", "PUBLIC KEY", "VERSION"},
				Rows:    rows,
			})
		case "set":
			var studioURL, schema, instanceID, kid, publicKey string
			var enabled bool
			var version int64
			rest, err := parseFlags(env, "platform dbstudio config set", args[2:], func(fs *flag.FlagSet) {
				fs.BoolVar(&enabled, "enabled", true, "enable DB Studio")
				fs.StringVar(&studioURL, "studio-url", "", "public LibreDB Studio URL")
				fs.StringVar(&schema, "governance-schema", "bridge", "PostgreSQL governance schema")
				fs.StringVar(&instanceID, "instance-id", "", "Studio instance id")
				fs.StringVar(&kid, "sealer-kid", "", "lsb1 sealing key id")
				fs.StringVar(&publicKey, "sealer-public-key", "", "base64url raw X25519 public key")
				fs.Int64Var(&version, "version", 0, "expected config version (If-Match)")
			})
			if err != nil {
				return err
			}
			if len(rest) > 0 {
				return errors.New("arguments positionnels inattendus")
			}
			payload := map[string]any{"enabled": enabled, "studioUrl": studioURL, "governanceSchema": schema}
			if instanceID != "" {
				payload["instanceId"] = instanceID
			}
			if kid != "" {
				payload["sealerKid"] = kid
			}
			if publicKey != "" {
				payload["sealerPublicKey"] = publicKey
			}
			headers := map[string]string{}
			if version > 0 {
				headers["If-Match"] = `"` + strconv.FormatInt(version, 10) + `"`
			}
			var out map[string]any
			if err := client.DoWithHeaders(ctx, http.MethodPut, client.TenantPath("/dbstudio/config"), payload, headers, &out); err != nil {
				return err
			}
			cfg := asObject(out["config"])
			return writeCommandOutput(env, globals, out, &Table{
				Columns: []string{"ENABLED", "EFFECTIVE URL", "SCHEMA", "VERSION"},
				Rows:    [][]string{{strField(cfg, "enabled"), strField(out, "effectiveUrl"), strField(cfg, "governanceSchema"), strField(out, "version")}},
			})
		default:
			return errors.New("sous-commande config DB Studio inconnue")
		}
	case "resync":
		if len(args) != 1 {
			return errors.New("usage: platform dbstudio resync")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, client.TenantPath("/dbstudio/resync"), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"STATUS", "CONNECTIONS", "GRANTS", "SYNCED"},
			Rows:    [][]string{{strField(out, "status"), strField(out, "connections"), strField(out, "grants"), strField(out, "synced")}},
		})
	case "client-secret":
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, client.TenantPath("/dbstudio/client-secret"), nil, &out); err != nil {
			return err
		}
		rows := [][]string{{strField(out, "clientId"), strField(out, "issuer"), strField(out, "redirectUri")}}
		if globals.Output == "table" {
			fmt.Fprintln(env.Stdout, strField(out, "clientSecret"))
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"CLIENT ID", "ISSUER", "REDIRECT URI"}, Rows: rows})
	default:
		return errors.New("sous-commande dbstudio inconnue")
	}
}
