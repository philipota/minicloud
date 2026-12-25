package cli

import (
	"context"
	"errors"
	"net/http"
)

func runPKI(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 || args[0] != "status" {
		return errors.New("usage: minicloudctl pki status")
	}
	var out map[string]any
	if err := client.Do(ctx, http.MethodGet, "/api/v1/pki/status", nil, &out); err != nil {
		return err
	}
	rows := [][]string{}
	appendCA := func(name string, raw any) {
		item := asObject(raw)
		if len(item) == 0 {
			return
		}
		rows = append(rows, []string{name, strField(item, "subject"), strField(item, "notBefore"), strField(item, "notAfter")})
	}
	appendCA("root", out["root"])
	appendCA("intermediate", out["intermediate"])
	if leaves, ok := out["leaves"].([]any); ok {
		for _, raw := range leaves {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "name"), strField(item, "subject"), strField(item, "notBefore"), strField(item, "notAfter")})
		}
	}
	return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "SUBJECT", "NOT BEFORE", "NOT AFTER"}, Rows: rows})
}
