package cli

import (
	"context"
	"errors"
	"net/http"
)

func runPKI(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 || args[0] != "status" {
		return errors.New("usage: minicloud pki status")
	}
	var out map[string]any
	if err := client.Do(ctx, http.MethodGet, "/api/v1/pki/status", nil, &out); err != nil {
		return err
	}
	rows := [][]string{}
	for _, raw := range asItems(out) {
		item := asObject(raw)
		rows = append(rows, []string{strField(item, "name"), strField(item, "subject"), strField(item, "notAfter")})
	}
	return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "SUBJECT", "NOT AFTER"}, Rows: rows})
}
