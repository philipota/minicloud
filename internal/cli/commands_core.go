package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type commandRun func(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error

func esc(v string) string { return url.PathEscape(v) }

func tenantBase(c *APIClient) string { return "/api/v1/tenants/" + esc(c.Tenant) }

func projectPath(c *APIClient, project string) string {
	return tenantBase(c) + "/projects/" + esc(project)
}

func groupPath(c *APIClient, project, group string) string {
	return projectPath(c, project) + "/resourceGroups/" + esc(group)
}

func resourceQualifiedPath(c *APIClient, project, group, provider, typ, name string) string {
	return groupPath(c, project, group) + "/providers/" + esc(provider) + "/" + esc(typ) + "/" + esc(name)
}

func parseJSONInput(raw string) (any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if strings.HasPrefix(raw, "@") {
		file := strings.TrimPrefix(raw, "@")
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		raw = string(data)
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, err
	}
	return value, nil
}

func readJSONFile(path string) (any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func requireYes(env *Env, yes bool) error {
	if yes {
		return nil
	}
	if env != nil && env.Stdin != nil {
		if file, ok := env.Stdin.(*os.File); ok {
			if info, err := file.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				fmt.Fprint(env.Stderr, "Confirmer la suppression ? [y/N] ")
				line, _ := bufio.NewReader(file).ReadString('\n')
				answer := strings.ToLower(strings.TrimSpace(line))
				if answer == "y" || answer == "yes" || answer == "o" || answer == "oui" {
					return nil
				}
				return errors.New("suppression annulée")
			}
		}
	}
	return errors.New("--yes requis pour cette suppression")
}

func asObject(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func asItems(v any) []any {
	if m, ok := v.(map[string]any); ok {
		if items, ok := m["items"].([]any); ok {
			return items
		}
	}
	return []any{}
}

func strField(m map[string]any, key string) string {
	if v, ok := m[key]; ok && v != nil {
		switch t := v.(type) {
		case string:
			return t
		case float64:
			return fmt.Sprintf("%v", t)
		case bool:
			return fmt.Sprintf("%v", t)
		default:
			return fmt.Sprintf("%v", t)
		}
	}
	return ""
}

func nestedString(m map[string]any, parent, key string) string {
	if child, ok := m[parent].(map[string]any); ok {
		return strField(child, key)
	}
	return ""
}

func listTable(columns []string, rows ...[]string) *Table {
	return &Table{Columns: columns, Rows: rows}
}

func writeCommandOutput(env *Env, globals Globals, value any, table *Table) error {
	return WriteOutput(env.Stdout, globals.Output, value, table)
}

func parseFlags(env *Env, name string, args []string, configure func(fs *flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	if configure != nil {
		configure(fs)
	}
	flags := []string{}
	positional := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			if strings.Contains(arg, "=") {
				continue
			}
			key := strings.TrimLeft(arg, "-")
			if key == "h" || key == "help" {
				continue
			}
			flagDef := fs.Lookup(key)
			if flagDef == nil {
				continue
			}
			if boolFlag, ok := flagDef.Value.(interface{ IsBoolFlag() bool }); ok && boolFlag.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			positional = append(positional, arg)
		}
	}
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return positional, nil
}

func newCoreClient(env *Env, globals Globals) (*APIClient, error) {
	return NewAPIClient(env, globals)
}

func resolveResourceCoords(ctx context.Context, client *APIClient, uid string) (project, group, provider, typ, name string, err error) {
	var res map[string]any
	if err := client.Do(ctx, http.MethodGet, tenantBase(client)+"/resources/"+esc(uid), nil, &res); err != nil {
		return "", "", "", "", "", err
	}
	return strField(res, "project"), strField(res, "resourceGroup"), strField(res, "provider"), strField(res, "type"), strField(res, "name"), nil
}

func runSubscriptions(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: subscription list|create|delete")
	}
	base := tenantBase(client) + "/subscriptions"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name"), strField(item, "state")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME", "STATE"}, Rows: rows})
	case "create":
		var name string
		if _, err := parseFlags(env, "subscription create", args[1:], func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "subscription name") }); err != nil {
			return err
		}
		if strings.TrimSpace(name) == "" {
			return errors.New("--name requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, map[string]any{"name": strings.TrimSpace(name)}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "subscription delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("référence de souscription requise")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	default:
		return errors.New("sous-commande subscription inconnue")
	}
}

func runProjects(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: project list|create|delete")
	}
	base := tenantBase(client) + "/projects"
	switch args[0] {
	case "list":
		path := base
		if client.Subscription != "" {
			path += "?subscription=" + url.QueryEscape(client.Subscription)
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name"), strField(item, "subscription")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME", "SUBSCRIPTION"}, Rows: rows})
	case "create":
		var name, subscription string
		if _, err := parseFlags(env, "project create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "project name")
			fs.StringVar(&subscription, "subscription", "", "subscription")
		}); err != nil {
			return err
		}
		if strings.TrimSpace(name) == "" {
			return errors.New("--name requis")
		}
		if subscription == "" {
			subscription = client.Subscription
		}
		body := map[string]any{"name": strings.TrimSpace(name)}
		if subscription != "" {
			body["subscription"] = subscription
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "project delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de projet requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	default:
		return errors.New("sous-commande project inconnue")
	}
}

func runResourceGroups(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: resource-group list|create|delete")
	}
	switch args[0] {
	case "list":
		var project string
		if _, err := parseFlags(env, "resource-group list", args[1:], func(fs *flag.FlagSet) { fs.StringVar(&project, "project", "", "project") }); err != nil {
			return err
		}
		if project == "" {
			return errors.New("--project requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, projectPath(client, project)+"/resourceGroups", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME"}, Rows: rows})
	case "create":
		var project, name string
		if _, err := parseFlags(env, "resource-group create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "project")
			fs.StringVar(&name, "name", "", "group name")
		}); err != nil {
			return err
		}
		if project == "" || name == "" {
			return errors.New("--project et --name requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, projectPath(client, project)+"/resourceGroups", map[string]any{"name": name}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var project, name string
		var yes bool
		if _, err := parseFlags(env, "resource-group delete", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "project")
			fs.StringVar(&name, "name", "", "group name")
			fs.BoolVar(&yes, "yes", false, "confirm deletion")
		}); err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if project == "" || name == "" {
			return errors.New("--project et --name requis")
		}
		if err := client.Do(ctx, http.MethodDelete, projectPath(client, project)+"/resourceGroups/"+esc(name), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": name}, nil)
	default:
		return errors.New("sous-commande resource-group inconnue")
	}
}

func runResources(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: resource list|show|create|delete|action|secret|lock|identity")
	}
	sub := args[0]
	switch sub {
	case "list":
		var project, group, typ, query string
		if _, err := parseFlags(env, "resource list", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "project")
			fs.StringVar(&group, "group", "", "resource group")
			fs.StringVar(&typ, "type", "", "provider/type")
			fs.StringVar(&query, "query", "", "search query")
		}); err != nil {
			return err
		}
		q := url.Values{}
		if query != "" {
			q.Set("q", query)
		}
		if typ != "" {
			q.Set("type", typ)
		}
		if client.Subscription != "" {
			q.Set("subscription", client.Subscription)
		}
		path := tenantBase(client) + "/resources"
		if encoded := q.Encode(); encoded != "" {
			path += "?" + encoded
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
			return err
		}
		filtered := []any{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			if project != "" && strField(item, "project") != project {
				continue
			}
			if group != "" && strField(item, "resourceGroup") != group {
				continue
			}
			filtered = append(filtered, item)
		}
		resp := map[string]any{"items": filtered, "total": len(filtered)}
		rows := [][]string{}
		for _, raw := range filtered {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name"), strField(item, "provider") + "/" + strField(item, "type"), nestedString(item, "status", "provisioningState")})
		}
		return writeCommandOutput(env, globals, resp, &Table{Columns: []string{"UID", "NAME", "TYPE", "STATE"}, Rows: rows})
	case "show":
		if len(args) < 2 {
			return errors.New("uid requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, tenantBase(client)+"/resources/"+esc(args[1]), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "create", "update":
		var project, group, provider, typ, name, plan, spec string
		if _, err := parseFlags(env, "resource create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "project")
			fs.StringVar(&group, "group", "", "resource group")
			fs.StringVar(&provider, "provider", "", "provider")
			fs.StringVar(&typ, "type", "", "resource type")
			fs.StringVar(&name, "name", "", "resource name")
			fs.StringVar(&plan, "plan", "small", "plan")
			fs.StringVar(&spec, "spec", "{}", "spec JSON or @file")
		}); err != nil {
			return err
		}
		if project == "" || group == "" || provider == "" || typ == "" || name == "" {
			return errors.New("--project, --group, --provider, --type et --name requis")
		}
		specValue, err := parseJSONInput(spec)
		if err != nil {
			return err
		}
		body := map[string]any{"plan": plan, "spec": specValue}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPut, resourceQualifiedPath(client, project, group, provider, typ, name), body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "resource delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("uid requis")
		}
		project, group, provider, typ, name, err := resolveResourceCoords(ctx, client, rest[0])
		if err != nil {
			return err
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodDelete, resourceQualifiedPath(client, project, group, provider, typ, name), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "action":
		if len(args) < 3 {
			return errors.New("usage: resource action <uid> <action> [--params JSON]")
		}
		uid, action := args[1], args[2]
		var params string
		if _, err := parseFlags(env, "resource action", args[3:], func(fs *flag.FlagSet) { fs.StringVar(&params, "params", "", "action params JSON or @file") }); err != nil {
			return err
		}
		paramValue, err := parseJSONInput(params)
		if err != nil {
			return err
		}
		project, group, provider, typ, name, err := resolveResourceCoords(ctx, client, uid)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, resourceQualifiedPath(client, project, group, provider, typ, name)+"/actions/"+esc(action), paramValue, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "secret":
		if len(args) < 2 {
			return errors.New("usage: resource secret reveal|rotate <uid> <secret>")
		}
		action := args[1]
		if len(args) < 4 {
			return errors.New("uid et nom de secret requis")
		}
		uid, secret := args[2], args[3]
		project, group, provider, typ, name, err := resolveResourceCoords(ctx, client, uid)
		if err != nil {
			return err
		}
		path := resourceQualifiedPath(client, project, group, provider, typ, name) + "/secrets/" + esc(secret)
		switch action {
		case "reveal":
			var out map[string]any
			if err := client.Do(ctx, http.MethodPost, path+"/reveal", nil, &out); err != nil {
				return err
			}
			fmt.Fprintln(env.Stdout, strField(out, "value"))
			return nil
		case "rotate":
			var out map[string]any
			if err := client.Do(ctx, http.MethodPost, path+"/rotate", nil, &out); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, out, nil)
		default:
			return errors.New("sous-commande secret inconnue")
		}
	case "lock":
		if len(args) < 2 {
			return errors.New("usage: resource lock set|delete --project P --group G --name N [--kind K]")
		}
		action := args[1]
		var project, group, name, kind string
		var yes bool
		if _, err := parseFlags(env, "resource lock", args[2:], func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "project")
			fs.StringVar(&group, "group", "", "resource group")
			fs.StringVar(&name, "name", "", "lock name")
			fs.StringVar(&kind, "kind", "CanNotDelete", "lock kind")
			fs.BoolVar(&yes, "yes", false, "confirm deletion")
		}); err != nil {
			return err
		}
		if project == "" || group == "" || name == "" {
			return errors.New("--project, --group et --name requis")
		}
		path := groupPath(client, project, group) + "/locks/" + esc(name)
		switch action {
		case "set":
			var out map[string]any
			if err := client.Do(ctx, http.MethodPut, path, map[string]any{"kind": kind}, &out); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, out, nil)
		case "delete":
			if err := requireYes(env, yes); err != nil {
				return err
			}
			if err := client.Do(ctx, http.MethodDelete, path, nil, nil); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, map[string]any{"deleted": name}, nil)
		default:
			return errors.New("sous-commande lock inconnue")
		}
	case "identity":
		if len(args) < 2 {
			return errors.New("usage: resource identity show|enable|delete")
		}
		action := args[1]
		var project, group, provider, typ, name string
		var yes bool
		if _, err := parseFlags(env, "resource identity", args[2:], func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "project")
			fs.StringVar(&group, "group", "", "resource group")
			fs.StringVar(&provider, "provider", "", "provider")
			fs.StringVar(&typ, "type", "", "type")
			fs.StringVar(&name, "name", "", "name")
			fs.BoolVar(&yes, "yes", false, "confirm deletion")
		}); err != nil {
			return err
		}
		if project == "" || group == "" || provider == "" || typ == "" || name == "" {
			return errors.New("--project, --group, --provider, --type et --name requis")
		}
		path := resourceQualifiedPath(client, project, group, provider, typ, name) + "/identity"
		var out map[string]any
		var err error
		switch action {
		case "show":
			err = client.Do(ctx, http.MethodGet, path, nil, &out)
		case "enable":
			err = client.Do(ctx, http.MethodPut, path, nil, &out)
		case "delete":
			if err = requireYes(env, yes); err == nil {
				err = client.Do(ctx, http.MethodDelete, path, nil, nil)
				out = map[string]any{"deleted": name}
			}
		default:
			return errors.New("sous-commande identity inconnue")
		}
		if err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	default:
		return errors.New("sous-commande resource inconnue")
	}
}

func runTerraform(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 || args[0] != "export" {
		return errors.New("usage: terraform export --scope tenant|project|group|resource [--output-file FILE]")
	}
	var scope, project, group, provider, typ, name, outFile string
	if _, err := parseFlags(env, "terraform export", args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&scope, "scope", "tenant", "scope")
		fs.StringVar(&project, "project", "", "project")
		fs.StringVar(&group, "group", "", "resource group")
		fs.StringVar(&provider, "provider", "", "provider")
		fs.StringVar(&typ, "type", "", "type")
		fs.StringVar(&name, "name", "", "name")
		fs.StringVar(&outFile, "output-file", "", "output file")
	}); err != nil {
		return err
	}
	path := tenantBase(client) + "/terraform"
	switch scope {
	case "tenant":
	case "project":
		if project == "" {
			return errors.New("--project requis")
		}
		path = projectPath(client, project) + "/terraform"
	case "group":
		if project == "" || group == "" {
			return errors.New("--project et --group requis")
		}
		path = groupPath(client, project, group) + "/terraform"
	case "resource":
		if project == "" || group == "" || provider == "" || typ == "" || name == "" {
			return errors.New("--project, --group, --provider, --type et --name requis")
		}
		path = resourceQualifiedPath(client, project, group, provider, typ, name) + "/terraform"
	default:
		return errors.New("scope terraform invalide")
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, path)
	if err != nil {
		return err
	}
	if outFile != "" {
		return os.WriteFile(outFile, raw, 0o600)
	}
	_, err = env.Stdout.Write(raw)
	return err
}

func runNotify(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) < 2 || args[0] != "message" {
		return errors.New("usage: notify message list|publish --resource UID ...")
	}
	switch args[1] {
	case "list":
		var resource string
		if _, err := parseFlags(env, "notify message list", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&resource, "resource", "", "resource uid") }); err != nil {
			return err
		}
		if resource == "" {
			return errors.New("--resource requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/notify/"+esc(resource)+"/messages", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		if messages, ok := out["messages"].([]any); ok {
			for i, raw := range messages {
				msg := asObject(raw)
				rows = append(rows, []string{fmt.Sprintf("%d", i), strField(msg, "title"), strField(msg, "message"), strField(msg, "createdAt")})
			}
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"INDEX", "TITLE", "MESSAGE", "CREATEDAT"}, Rows: rows})
	case "publish":
		var resource, title, message, channel string
		if _, err := parseFlags(env, "notify message publish", args[2:], func(fs *flag.FlagSet) {
			fs.StringVar(&resource, "resource", "", "resource uid")
			fs.StringVar(&title, "title", "", "title")
			fs.StringVar(&message, "message", "", "message")
			fs.StringVar(&channel, "channel", "", "channel")
		}); err != nil {
			return err
		}
		if resource == "" || strings.TrimSpace(message) == "" {
			return errors.New("--resource et --message requis")
		}
		body := map[string]any{"title": title, "message": message, "channel": channel}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/notify/"+esc(resource)+"/messages", body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	default:
		return errors.New("sous-commande notify inconnue")
	}
}

func runPlatformCatalog(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage invalide")
	}
	switch args[0] {
	case "platform":
		if len(args) >= 2 && args[1] == "health" {
			if len(args) > 2 {
				return errors.New("usage: platform health")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, "/api/v1/health", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			if components, ok := out["components"].([]any); ok {
				for _, raw := range components {
					item := asObject(raw)
					rows = append(rows, []string{strField(item, "name"), strField(item, "status"), strField(item, "latencyMs"), strField(item, "message")})
				}
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"COMPONENT", "STATUS", "LATENCY MS", "MESSAGE"}, Rows: rows})
		}
		if len(args) >= 2 && args[1] == "vpn" {
			if len(args) < 3 {
				return errors.New("usage: platform vpn status | peers list|create|config|revoke")
			}
			switch args[2] {
			case "status":
				if len(args) != 3 {
					return errors.New("usage: platform vpn status")
				}
				var accessOut map[string]any
				if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/access"), nil, &accessOut); err != nil {
					return err
				}
				var accountsOut map[string]any
				if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/vpn/accounts"), nil, &accountsOut); err != nil {
					return err
				}
				vpnAccess := map[string]any{}
				for _, raw := range asItems(accessOut) {
					item := asObject(raw)
					if strField(item, "serviceId") == "vpn" {
						vpnAccess = item
						break
					}
				}
				statuses := []string{}
				for _, raw := range asItems(accountsOut) {
					item := asObject(raw)
					statuses = append(statuses, strField(item, "status"))
				}
				peersOut := map[string]any{"items": []any{}}
				peerManagementAvailable := false
				peerManagementLabel := "permission requise"
				if vpnAccess["canConnect"] == true {
					err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/vpn/peers"), nil, &peersOut)
					if err == nil {
						peerManagementAvailable = true
						peerManagementLabel = "disponible"
					} else if apiErr, ok := err.(*APIError); ok && (apiErr.Status == http.StatusForbidden || apiErr.Status == http.StatusServiceUnavailable || apiErr.Status == http.StatusNotFound) {
						peerManagementLabel = apiErr.Message
					} else {
						return err
					}
				}
				out := map[string]any{
					"access":                  vpnAccess,
					"accounts":                asItems(accountsOut),
					"peers":                   asItems(peersOut),
					"peerManagementAvailable": peerManagementAvailable,
				}
				rows := [][]string{{
					fmt.Sprintf("%v", vpnAccess["canConnect"]),
					fmt.Sprintf("%v", vpnAccess["canManageOwn"]),
					strings.Join(statuses, ", "),
					fmt.Sprintf("%d", len(asItems(peersOut))),
					peerManagementLabel,
				}}
				return writeCommandOutput(env, globals, out, &Table{Columns: []string{"CONNECT", "MANAGE OWN", "ACCOUNT STATUS", "PEERS", "PEER MANAGEMENT"}, Rows: rows})
			case "peers":
				if len(args) < 4 {
					return errors.New("usage: platform vpn peers list|create|config|revoke")
				}
				switch args[3] {
				case "list":
					if len(args) != 4 {
						return errors.New("usage: platform vpn peers list")
					}
					var out map[string]any
					if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/vpn/peers"), nil, &out); err != nil {
						return err
					}
					rows := [][]string{}
					for _, raw := range asItems(out) {
						item := asObject(raw)
						rows = append(rows, []string{
							strField(item, "id"), strField(item, "name"), strField(item, "address"),
							strField(item, "publicKey"), strField(item, "createdAt"), strField(item, "expiresAt"),
						})
					}
					return writeCommandOutput(env, globals, out, &Table{Columns: []string{"PEER", "NAME", "ADDRESS", "PUBLIC KEY", "CREATED AT", "EXPIRES AT"}, Rows: rows})
				case "create":
					var name, expiresAt string
					if _, err := parseFlags(env, "platform vpn peers create", args[4:], func(f *flag.FlagSet) {
						f.StringVar(&name, "name", "", "peer name")
						f.StringVar(&expiresAt, "expires-at", "", "optional RFC3339 expiration")
					}); err != nil {
						return err
					}
					body := map[string]any{}
					if strings.TrimSpace(name) != "" {
						body["name"] = strings.TrimSpace(name)
					}
					if strings.TrimSpace(expiresAt) != "" {
						if _, err := time.Parse(time.RFC3339, strings.TrimSpace(expiresAt)); err != nil {
							return errors.New("--expires-at doit être au format RFC3339")
						}
						body["expiresAt"] = strings.TrimSpace(expiresAt)
					}
					var out map[string]any
					if err := client.Do(ctx, http.MethodPost, client.TenantPath("/shared-services/vpn/peers"), body, &out); err != nil {
						return err
					}
					rows := [][]string{{
						strField(out, "id"), strField(out, "name"), strField(out, "address"), strField(out, "publicKey"),
					}}
					return writeCommandOutput(env, globals, out, &Table{Columns: []string{"PEER", "NAME", "ADDRESS", "PUBLIC KEY"}, Rows: rows})
				case "config":
					var raw bool
					rest, err := parseFlags(env, "platform vpn peers config", args[4:], func(f *flag.FlagSet) {
						f.BoolVar(&raw, "raw", false, "print the WireGuard configuration only")
					})
					if err != nil {
						return err
					}
					if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
						return errors.New("identifiant de peer requis")
					}
					var out map[string]any
					if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/vpn/peers/%s/config", esc(rest[0])), nil, &out); err != nil {
						return err
					}
					if raw {
						fmt.Fprintln(env.Stdout, strField(out, "config"))
						return nil
					}
					rows := [][]string{{strField(out, "id"), strField(out, "name"), strField(out, "address"), strField(out, "config")}}
					return writeCommandOutput(env, globals, out, &Table{Columns: []string{"PEER", "NAME", "ADDRESS", "CONFIG"}, Rows: rows})
				case "revoke":
					var peerID string
					var yes bool
					rest, err := parseFlags(env, "platform vpn peers revoke", args[4:], func(f *flag.FlagSet) {
						f.StringVar(&peerID, "peer", "", "peer id")
						f.BoolVar(&yes, "yes", false, "confirm revocation")
					})
					if err != nil {
						return err
					}
					if peerID == "" && len(rest) > 0 {
						peerID = rest[0]
					}
					peerID = strings.TrimSpace(peerID)
					if peerID == "" {
						return errors.New("identifiant de peer requis")
					}
					if err := requireYes(env, yes); err != nil {
						return err
					}
					if err := client.Do(ctx, http.MethodDelete, client.TenantPath("/shared-services/vpn/peers/%s", esc(peerID)), nil, nil); err != nil {
						return err
					}
					return writeCommandOutput(env, globals, map[string]any{"revoked": peerID}, nil)
				default:
					return errors.New("sous-commande vpn peers inconnue")
				}
			default:
				return errors.New("sous-commande vpn inconnue")
			}
		}
		if len(args) >= 2 && args[1] == "access" {
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/access"), nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				canUse := item["canUse"] == true
				canCreate := item["canCreate"] == true
				canConnect := item["canConnect"] == true
				canManageOwn := item["canManageOwn"] == true
				allowed := canUse || canCreate || canConnect || canManageOwn
				rows = append(rows, []string{
					strField(item, "serviceId"),
					fmt.Sprintf("%v", allowed),
					fmt.Sprintf("%v", canUse),
					fmt.Sprintf("%v", canCreate),
					fmt.Sprintf("%v", canConnect),
					fmt.Sprintf("%v", canManageOwn),
				})
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"SERVICE", "AUTHORIZED", "USE", "CREATE", "CONNECT", "MANAGE OWN"}, Rows: rows})
		}
		if len(args) >= 2 && args[1] == "shared-accounts" {
			service := "chat"
			if _, err := parseFlags(env, "platform shared-accounts", args[2:], func(f *flag.FlagSet) { f.StringVar(&service, "service", "chat", "shared service id") }); err != nil {
				return err
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/%s/accounts", esc(service)), nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "serviceId"), strField(item, "externalId"), strField(item, "status"), strField(item, "principalUid")})
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"SERVICE", "EXTERNAL ID", "STATUS", "PRINCIPAL"}, Rows: rows})
		}
		if len(args) >= 2 && args[1] == "meet" {
			if len(args) < 3 {
				return errors.New("usage: platform meet create|list|show|delete")
			}
			switch args[2] {
			case "list":
				if len(args) != 3 {
					return errors.New("usage: platform meet list")
				}
				var out map[string]any
				if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/meet/meetings"), nil, &out); err != nil {
					return err
				}
				rows := [][]string{}
				for _, raw := range asItems(out) {
					item := asObject(raw)
					rows = append(rows, []string{strField(item, "uid"), strField(item, "room"), strField(item, "joinUrl"), strField(item, "title"), strField(item, "expiresAt")})
				}
				return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "ROOM", "JOIN URL", "TITLE", "EXPIRES AT"}, Rows: rows})
			case "create":
				var title, password string
				var lobby = true
				var minutes = 60
				var maxParticipants int
				if _, err := parseFlags(env, "platform meet create", args[3:], func(f *flag.FlagSet) {
					f.StringVar(&title, "title", "", "meeting title")
					f.BoolVar(&lobby, "lobby", true, "enable lobby")
					f.StringVar(&password, "password", "", "optional meeting password")
					f.IntVar(&minutes, "minutes", 60, "expiration in minutes")
					f.IntVar(&maxParticipants, "max-participants", 0, "optional participant limit")
				}); err != nil {
					return err
				}
				title = strings.TrimSpace(title)
				if title == "" {
					return errors.New("--title requis")
				}
				body := map[string]any{"title": title, "lobby": lobby, "expiresInMinutes": minutes}
				if password != "" {
					body["password"] = password
				}
				if maxParticipants > 0 {
					body["maxParticipants"] = maxParticipants
				}
				var out map[string]any
				if err := client.Do(ctx, http.MethodPost, client.TenantPath("/shared-services/meet/meetings"), body, &out); err != nil {
					return err
				}
				return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "ROOM", "JOIN URL", "TITLE"}, Rows: [][]string{{strField(out, "uid"), strField(out, "room"), strField(out, "joinUrl"), strField(out, "title")}}})
			case "show", "get":
				rest, err := parseFlags(env, "platform meet show", args[3:], nil)
				if err != nil {
					return err
				}
				if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
					return errors.New("UID de réunion requis")
				}
				uid := strings.TrimSpace(rest[0])
				var out map[string]any
				if err := client.Do(ctx, http.MethodGet, client.TenantPath("/shared-services/meet/meetings/%s", esc(uid)), nil, &out); err != nil {
					return err
				}
				if strings.Contains(mustJSONString(out), "passwordHash") {
					// defensive: server must never return password hashes
					delete(out, "passwordHash")
				}
				rows := [][]string{{strField(out, "uid"), strField(out, "room"), strField(out, "joinUrl"), strField(out, "title"), strField(out, "expiresAt")}}
				return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "ROOM", "JOIN URL", "TITLE", "EXPIRES AT"}, Rows: rows})
			case "delete", "revoke":
				var yes bool
				rest, err := parseFlags(env, "platform meet delete", args[3:], func(f *flag.FlagSet) {
					f.BoolVar(&yes, "yes", false, "confirm meeting revocation")
				})
				if err != nil {
					return err
				}
				if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
					return errors.New("UID de réunion requis")
				}
				if err := requireYes(env, yes); err != nil {
					return err
				}
				uid := strings.TrimSpace(rest[0])
				if err := client.Do(ctx, http.MethodDelete, client.TenantPath("/shared-services/meet/meetings/%s", esc(uid)), nil, nil); err != nil {
					return err
				}
				return writeCommandOutput(env, globals, map[string]any{"revoked": uid}, nil)
			default:
				return errors.New("sous-commande meet inconnue")
			}
		}
		if len(args) >= 2 && args[1] == "config" {
			return runPlatformSharedConfig(ctx, client, env, globals, args[2:])
		}
		if len(args) >= 2 && args[1] == "resync" {
			return runPlatformSharedResync(ctx, client, env, globals, args[2:])
		}
		if len(args) >= 2 && args[1] == "dbstudio" {
			return runPlatformDBStudio(ctx, client, env, globals, args[2:])
		}
		if len(args) >= 2 && args[1] == "jobs" {
			return runPlatformJobs(ctx, client, env, globals, args[2:])
		}
		if len(args) >= 3 && args[1] == "service" && args[2] == "status" {
			return runPlatformServiceStatus(ctx, client, env, globals, args[3:])
		}
		if len(args) < 3 || args[1] != "service" || args[2] != "list" {
			return errors.New("usage: platform service list|status | access | shared-accounts | config list|get|set | resync | dbstudio status|connections|config|resync|client-secret | jobs list|run | meet create|list|show|delete | health | vpn status|peers list|create|config|revoke")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/platform/services", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "id"), strField(item, "name"), strField(item, "category")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"ID", "NAME", "CATEGORY"}, Rows: rows})
	case "catalog":
		if len(args) < 2 || args[1] != "list" {
			return errors.New("usage: catalog list")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/catalog", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "provider"), strField(item, "kind"), strField(item, "name")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"PROVIDER", "KIND", "NAME"}, Rows: rows})
	default:
		return errors.New("commande inconnue")
	}
}

func runSettings(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: settings list|get|set|plan")
	}
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/settings", nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "get":
		if len(args) < 2 {
			return errors.New("section requise")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/settings/"+esc(args[1]), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "set":
		if len(args) < 2 {
			return errors.New("section requise")
		}
		section := args[1]
		var file string
		var version int64
		hasVersion := false
		if _, err := parseFlags(env, "settings set", args[2:], func(fs *flag.FlagSet) {
			fs.StringVar(&file, "file", "", "JSON file")
			fs.Int64Var(&version, "version", 0, "expected version")
		}); err != nil {
			return err
		}
		if file == "" {
			return errors.New("--file requis")
		}
		value, err := readJSONFile(file)
		if err != nil {
			return err
		}
		if !hasVersion {
			if version == 0 {
				var current map[string]any
				if err := client.Do(ctx, http.MethodGet, "/api/v1/settings/"+esc(section), nil, &current); err != nil {
					return err
				}
				if v, ok := current["version"].(float64); ok {
					version = int64(v)
				}
			}
		}
		var out map[string]any
		if err := client.DoWithHeaders(ctx, http.MethodPut, "/api/v1/settings/"+esc(section), value, map[string]string{"If-Match": fmt.Sprintf("\"%d\"", version)}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "plan":
		if len(args) < 2 {
			return errors.New("section requise")
		}
		section := args[1]
		var file string
		if _, err := parseFlags(env, "settings plan", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&file, "file", "", "JSON file") }); err != nil {
			return err
		}
		if file == "" {
			return errors.New("--file requis")
		}
		value, err := readJSONFile(file)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/settings/"+esc(section)+"/plan", value, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	default:
		return errors.New("sous-commande settings inconnue")
	}
}

func isTerminalOperationStatus(status string) bool {
	switch status {
	case "Succeeded", "Failed", "Canceled", "Cancelled":
		return true
	default:
		return false
	}
}

func waitCLIOperation(ctx context.Context, client *APIClient, uid string, op map[string]any) (map[string]any, error) {
	if isTerminalOperationStatus(strField(op, "status")) {
		return op, nil
	}
	pollCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	delay := 200 * time.Millisecond
	for {
		if err := pollCtx.Err(); err != nil {
			return op, fmt.Errorf("attente de l'opération %s interrompue: %w", uid, err)
		}
		var next map[string]any
		if err := client.Do(pollCtx, http.MethodGet, "/api/v1/operations/"+esc(uid), nil, &next); err != nil {
			return op, err
		}
		op = next
		if isTerminalOperationStatus(strField(op, "status")) {
			return op, nil
		}
		timer := time.NewTimer(delay)
		select {
		case <-pollCtx.Done():
			timer.Stop()
			return op, fmt.Errorf("attente de l'opération %s interrompue: %w", uid, pollCtx.Err())
		case <-timer.C:
		}
		delay *= 2
		if delay > 2*time.Second {
			delay = 2 * time.Second
		}
	}
}

func runAuditOperations(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: audit list|operations ...")
	}
	switch args[0] {
	case "audit":
		if len(args) < 2 || args[1] != "list" {
			return errors.New("usage: audit list --project P")
		}
		var project string
		if _, err := parseFlags(env, "audit list", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&project, "project", "", "project") }); err != nil {
			return err
		}
		if project == "" {
			return errors.New("--project requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, projectPath(client, project)+"/audit", nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "operations":
		if len(args) < 2 {
			return errors.New("usage: operations list|show|run")
		}
		switch args[1] {
		case "list":
			var project string
			if _, err := parseFlags(env, "operations list", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&project, "project", "", "project") }); err != nil {
				return err
			}
			if project == "" {
				return errors.New("--project requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, projectPath(client, project)+"/operations", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "uid"), strField(item, "kind"), strField(item, "status"), strField(item, "targetId")})
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "KIND", "STATUS", "TARGET"}, Rows: rows})
		case "show":
			if len(args) < 3 {
				return errors.New("id requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, "/api/v1/operations/"+esc(args[2]), nil, &out); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, out, nil)
		case "run":
			if len(args) < 3 {
				return errors.New("id requis")
			}
			uid := args[2]
			var out map[string]any
			if err := client.Do(ctx, http.MethodPost, "/api/v1/operations/"+esc(uid)+"/run", nil, &out); err != nil {
				return err
			}
			out, err := waitCLIOperation(ctx, client, uid, out)
			if err != nil {
				return err
			}
			switch status := strField(out, "status"); status {
			case "Failed", "Canceled", "Cancelled":
				if msg := strField(out, "error"); msg != "" {
					return fmt.Errorf("opération %s %s: %s", uid, strings.ToLower(status), msg)
				}
				return fmt.Errorf("opération %s %s", uid, strings.ToLower(status))
			}
			return writeCommandOutput(env, globals, out, nil)
		default:
			return errors.New("sous-commande operations inconnue")
		}
	default:
		return errors.New("commande inconnue")
	}
}

func runRoles(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: role list|create|delete")
	}
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, "/api/v1/roles", nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			perms := []string{}
			if list, ok := item["permissions"].([]any); ok {
				for _, p := range list {
					perms = append(perms, fmt.Sprintf("%v", p))
				}
			}
			rows = append(rows, []string{strField(item, "name"), strField(item, "builtIn"), strings.Join(perms, ",")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"NAME", "BUILTIN", "PERMISSIONS"}, Rows: rows})
	case "create":
		var name, perms string
		if _, err := parseFlags(env, "role create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "role name")
			fs.StringVar(&perms, "permissions", "", "comma separated permissions")
		}); err != nil {
			return err
		}
		if name == "" || perms == "" {
			return errors.New("--name et --permissions requis")
		}
		list := []string{}
		for _, p := range strings.Split(perms, ",") {
			if p = strings.TrimSpace(p); p != "" {
				list = append(list, p)
			}
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, "/api/v1/roles", map[string]any{"name": name, "permissions": list}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "role delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("nom de rôle requis")
		}
		if err := client.Do(ctx, http.MethodDelete, "/api/v1/roles/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	default:
		return errors.New("sous-commande role inconnue")
	}
}

func runCore(ctx context.Context, env *Env, globals Globals, rest []string) int {
	if len(rest) == 0 {
		fmt.Fprintln(env.Stderr, cliUsage)
		return 2
	}
	client, err := newCoreClient(env, globals)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	var runErr error
	switch rest[0] {
	case "subscription":
		runErr = runSubscriptions(ctx, client, env, globals, rest[1:])
	case "project":
		runErr = runProjects(ctx, client, env, globals, rest[1:])
	case "resource-group":
		runErr = runResourceGroups(ctx, client, env, globals, rest[1:])
	case "resource":
		runErr = runResources(ctx, client, env, globals, rest[1:])
	case "terraform":
		runErr = runTerraform(ctx, client, env, globals, rest[1:])
	case "notify":
		runErr = runNotify(ctx, client, env, globals, rest[1:])
	case "platform", "catalog":
		runErr = runPlatformCatalog(ctx, client, env, globals, rest)
	case "settings":
		runErr = runSettings(ctx, client, env, globals, rest[1:])
	case "audit", "operations":
		runErr = runAuditOperations(ctx, client, env, globals, rest)
	case "role":
		runErr = runRoles(ctx, client, env, globals, rest[1:])
	case "pki":
		runErr = runPKI(ctx, client, env, globals, rest[1:])
	case "db":
		runErr = runDB(ctx, client, env, globals, rest[1:])
	case "messaging":
		runErr = runMessaging(ctx, client, env, globals, rest[1:])
	case "dns":
		runErr = runDNS(ctx, client, env, globals, rest[1:])
	default:
		fmt.Fprintln(env.Stderr, cliUsage)
		return 2
	}
	if runErr != nil {
		fmt.Fprintln(env.Stderr, runErr)
		return 1
	}
	return 0
}
