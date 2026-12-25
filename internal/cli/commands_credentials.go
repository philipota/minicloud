package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"strings"
)

type credentialTarget struct {
	resource string
	project  string
	group    string
	provider string
	typ      string
	name     string
}

func bindCredentialTarget(fs *flag.FlagSet, target *credentialTarget) {
	fs.StringVar(&target.resource, "resource", "", "resource uid")
	fs.StringVar(&target.project, "project", "", "project")
	fs.StringVar(&target.group, "group", "", "resource group")
	fs.StringVar(&target.provider, "provider", "", "provider")
	fs.StringVar(&target.typ, "type", "", "resource type")
	fs.StringVar(&target.name, "name", "", "resource name")
}

func (t credentialTarget) path(ctx context.Context, client *APIClient) (string, error) {
	if strings.TrimSpace(t.resource) != "" {
		project, group, provider, typ, name, err := resolveResourceCoords(ctx, client, strings.TrimSpace(t.resource))
		if err != nil {
			return "", err
		}
		return resourceQualifiedPath(client, project, group, provider, typ, name), nil
	}
	values := []struct {
		flag  string
		value string
	}{
		{"--project", t.project}, {"--group", t.group}, {"--provider", t.provider},
		{"--type", t.typ}, {"--name", t.name},
	}
	for _, item := range values {
		if strings.TrimSpace(item.value) == "" {
			return "", fmt.Errorf("%s requis (ou --resource)", item.flag)
		}
	}
	return resourceQualifiedPath(client, strings.TrimSpace(t.project), strings.TrimSpace(t.group), strings.TrimSpace(t.provider), strings.TrimSpace(t.typ), strings.TrimSpace(t.name)), nil
}

func runDB(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) < 2 || args[0] != "credentials" {
		return errors.New("usage: minicloudctl db credentials list|issue|revoke [options]")
	}
	switch args[1] {
	case "list":
		var target credentialTarget
		if _, err := parseFlags(env, "db credentials list", args[2:], func(fs *flag.FlagSet) {
			bindCredentialTarget(fs, &target)
		}); err != nil {
			return err
		}
		path, err := target.path(ctx, client)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, path+"/credentials", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{
				strField(item, "uid"),
				strField(item, "username"),
				strField(item, "status"),
				strField(item, "expiresAt"),
				strField(item, "secretRef"),
				strField(item, "createdAt"),
			})
		}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"UID", "USERNAME", "STATUS", "EXPIRES AT", "SECRET REF", "CREATED AT"},
			Rows:    rows,
		})
	case "issue":
		var target credentialTarget
		var user string
		var ttlSeconds int
		if _, err := parseFlags(env, "db credentials issue", args[2:], func(fs *flag.FlagSet) {
			bindCredentialTarget(fs, &target)
			fs.StringVar(&user, "user", "", "database username")
			fs.IntVar(&ttlSeconds, "ttl-seconds", 3600, "lease lifetime in seconds")
		}); err != nil {
			return err
		}
		user = strings.TrimSpace(user)
		if user == "" {
			return errors.New("--user requis")
		}
		path, err := target.path(ctx, client)
		if err != nil {
			return err
		}
		body := map[string]any{"user": user, "ttlSeconds": ttlSeconds}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, path+"/credentials:issue", body, &out); err != nil {
			return err
		}
		lease := asObject(out["lease"])
		rows := [][]string{{
			strField(lease, "uid"),
			strField(lease, "username"),
			strField(lease, "status"),
			strField(lease, "expiresAt"),
			strField(out, "password"),
		}}
		return writeCommandOutput(env, globals, out, &Table{
			Columns: []string{"LEASE", "USERNAME", "STATUS", "EXPIRES AT", "PASSWORD"},
			Rows:    rows,
		})
	case "revoke":
		var target credentialTarget
		var leaseUID string
		var confirm bool
		rest, err := parseFlags(env, "db credentials revoke", args[2:], func(fs *flag.FlagSet) {
			bindCredentialTarget(fs, &target)
			fs.StringVar(&leaseUID, "lease", "", "credential lease uid")
			fs.BoolVar(&confirm, "yes", false, "confirm revocation")
		})
		if err != nil {
			return err
		}
		if leaseUID == "" && len(rest) > 0 {
			leaseUID = rest[0]
		}
		leaseUID = strings.TrimSpace(leaseUID)
		if leaseUID == "" {
			return errors.New("--lease ou UID de lease requis")
		}
		if err := requireYes(env, confirm); err != nil {
			return err
		}
		path, err := target.path(ctx, client)
		if err != nil {
			return err
		}
		if err := client.Do(ctx, http.MethodDelete, path+"/credentials/"+esc(leaseUID), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"revoked": leaseUID}, nil)
	default:
		return errors.New("sous-commande credentials inconnue")
	}
}
