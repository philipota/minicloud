package cli

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"strings"
)

func runPlatformJobs(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: platform jobs list|run --name <job> [--scope <scope>]")
	}
	switch args[0] {
	case "list":
		rest, err := parseFlags(env, "platform jobs list", args[1:], nil)
		if err != nil {
			return err
		}
		if len(rest) > 0 {
			return errors.New("usage: platform jobs list")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/jobs", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{
				strField(item, "jobName"),
				strField(item, "scopeKey"),
				strField(item, "status"),
				strField(item, "intervalSeconds"),
				strField(item, "nextRunAt"),
				strField(item, "lastRunAt"),
			})
		}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"JOB", "SCOPE", "STATUS", "INTERVAL", "NEXT RUN", "LAST RUN"},
			Rows:    rows,
		})
	case "run":
		var name, scope string
		rest, err := parseFlags(env, "platform jobs run", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "job name")
			fs.StringVar(&scope, "scope", "platform", "job scope key")
		})
		if err != nil {
			return err
		}
		if len(rest) > 0 {
			return errors.New("arguments positionnels inattendus")
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return errors.New("--name requis")
		}
		scope = strings.TrimSpace(scope)
		if scope == "" {
			scope = "platform"
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/jobs/"+esc(name)+"/run", map[string]any{"scopeKey": scope}, &out); err != nil {
			return err
		}
		rows := [][]string{{
			strField(out, "uid"),
			strField(out, "jobName"),
			strField(out, "scopeKey"),
			strField(out, "trigger"),
			strField(out, "status"),
		}}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"UID", "JOB", "SCOPE", "TRIGGER", "STATUS"},
			Rows:    rows,
		})
	default:
		return errors.New("sous-commande jobs inconnue")
	}
}
