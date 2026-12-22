package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func splitCSV(raw string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func readPasswordInput(env *Env, useStdin bool, value string) (string, error) {
	if useStdin || value == "" {
		if env.Stdin == nil {
			return "", errors.New("stdin indisponible")
		}
		line, err := bufio.NewReader(env.Stdin).ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" && value == "" {
			return "", errors.New("mot de passe requis sur stdin")
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			return "", errors.New("mot de passe requis sur stdin")
		}
		return line, nil
	}
	return value, nil
}

func joinAnyList(raw any) string {
	items, ok := raw.([]any)
	if !ok {
		if list, ok := raw.([]string); ok {
			return strings.Join(list, ", ")
		}
		return ""
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, fmt.Sprintf("%v", item))
	}
	return strings.Join(out, ", ")
}

func runIdentityUser(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: identity user list|create|update|delete|password")
	}
	base := tenantBase(client) + "/directory/users"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name"), strField(item, "email"), joinAnyList(item["groups"]), strField(item, "authSource")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME", "EMAIL", "GROUPS", "TYPE"}, Rows: rows})
	case "create":
		var name, email, password, groups string
		var passwordStdin bool
		if _, err := parseFlags(env, "identity user create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "full name")
			fs.StringVar(&email, "email", "", "email")
			fs.StringVar(&password, "password", "", "password (discouraged in shell history)")
			fs.BoolVar(&passwordStdin, "password-stdin", false, "read password from stdin")
			fs.StringVar(&groups, "groups", "", "comma separated local groups")
		}); err != nil {
			return err
		}
		if name == "" || email == "" {
			return errors.New("--name et --email requis")
		}
		pass, err := readPasswordInput(env, passwordStdin, password)
		if err != nil {
			return err
		}
		body := map[string]any{"name": name, "email": email, "password": pass}
		if list := splitCSV(groups); len(list) > 0 {
			body["groups"] = list
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "update":
		if len(args) < 2 {
			return errors.New("uid requis")
		}
		uid := args[1]
		var name, email, disabled string
		if _, err := parseFlags(env, "identity user update", args[2:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "name")
			fs.StringVar(&email, "email", "", "email")
			fs.StringVar(&disabled, "disabled", "", "true or false")
		}); err != nil {
			return err
		}
		body := map[string]any{}
		if name != "" {
			body["name"] = name
		}
		if email != "" {
			body["email"] = email
		}
		if disabled != "" {
			val, err := strconv.ParseBool(disabled)
			if err != nil {
				return errors.New("--disabled doit être true ou false")
			}
			body["disabled"] = val
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPatch, base+"/"+esc(uid), body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "identity user delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("uid requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0], "uid": rest[0]}, nil)
	case "password":
		if len(args) < 2 {
			return errors.New("uid requis")
		}
		uid := args[1]
		var password string
		var passwordStdin bool
		if _, err := parseFlags(env, "identity user password", args[2:], func(fs *flag.FlagSet) {
			fs.StringVar(&password, "password", "", "password (discouraged in shell history)")
			fs.BoolVar(&passwordStdin, "password-stdin", false, "read password from stdin")
		}); err != nil {
			return err
		}
		pass, err := readPasswordInput(env, passwordStdin, password)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/"+esc(uid)+"/password", map[string]any{"password": pass}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	default:
		return errors.New("sous-commande identity user inconnue")
	}
}

func runIdentityGroup(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: identity group list|create|delete|members")
	}
	base := tenantBase(client) + "/groups"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			members := []string{}
			if list, ok := item["members"].([]any); ok {
				for _, m := range list {
					mm := asObject(m)
					name := strField(mm, "name")
					if name == "" {
						name = strField(mm, "uid")
					}
					members = append(members, name)
				}
			}
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name"), strings.Join(members, ", ")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME", "MEMBERS"}, Rows: rows})
	case "create":
		var name string
		if _, err := parseFlags(env, "identity group create", args[1:], func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "group name") }); err != nil {
			return err
		}
		if name == "" {
			return errors.New("--name requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, map[string]any{"name": name}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "identity group delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("uid requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	case "members":
		if len(args) < 2 {
			return errors.New("usage: identity group members list|add|remove")
		}
		switch args[1] {
		case "list":
			if len(args) < 3 {
				return errors.New("group uid requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, base+"/"+esc(args[2])+"/members", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "uid"), strField(item, "kind"), strField(item, "name")})
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "KIND", "NAME"}, Rows: rows})
		case "add":
			var principal string
			rest, err := parseFlags(env, "identity group members add", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&principal, "principal", "", "principal uid") })
			if err != nil {
				return err
			}
			if len(rest) < 1 || principal == "" {
				return errors.New("groupUid et --principal requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodPost, base+"/"+esc(rest[0])+"/members", map[string]any{"principalUid": principal}, &out); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, out, nil)
		case "remove":
			var yes bool
			rest, err := parseFlags(env, "identity group members remove", args[2:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
			if err != nil {
				return err
			}
			if len(rest) < 2 {
				return errors.New("groupUid et principalUid requis")
			}
			if err := requireYes(env, yes); err != nil {
				return err
			}
			if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0])+"/members/"+esc(rest[1]), nil, nil); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, map[string]any{"removed": rest[1], "groupUid": rest[0]}, nil)
		default:
			return errors.New("sous-commande identity group members inconnue")
		}
	default:
		return errors.New("sous-commande identity group inconnue")
	}
}

func runIdentityApplication(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: identity application list|show|create|delete|rotate-secret|role|mapping")
	}
	base := tenantBase(client) + "/applications"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			typ := "confidentiel"
			if strField(item, "public") == "true" || item["public"] == true {
				typ = "public"
			}
			rows = append(rows, []string{strField(item, "clientId"), strField(item, "name"), typ})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"CLIENTID", "NAME", "TYPE"}, Rows: rows})
	case "show":
		if len(args) < 2 {
			return errors.New("clientId requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base+"/"+esc(args[1]), nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "create":
		var name, scopes string
		var public, trusted bool
		var uris stringListFlag
		if _, err := parseFlags(env, "identity application create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "name")
			fs.Var(&uris, "redirect-uri", "redirect URI (repeatable)")
			fs.StringVar(&scopes, "scopes", "", "scopes")
			fs.BoolVar(&public, "public", false, "public client")
			fs.BoolVar(&trusted, "trusted", false, "trusted client")
		}); err != nil {
			return err
		}
		if name == "" || len(uris) == 0 {
			return errors.New("--name et au moins un --redirect-uri requis")
		}
		body := map[string]any{"name": name, "public": public, "trusted": trusted, "redirectUris": []string(uris)}
		if list := splitCSV(scopes); len(list) > 0 {
			body["scopes"] = list
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, body, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "identity application delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("clientId requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	case "rotate-secret":
		if len(args) < 2 {
			return errors.New("clientId requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base+"/"+esc(args[1])+"/secret", nil, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "role":
		if len(args) < 2 {
			return errors.New("usage: identity application role list|add|delete <clientId> ...")
		}
		switch args[1] {
		case "list":
			if len(args) < 3 {
				return errors.New("clientId requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, base+"/"+esc(args[2])+"/roles", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "role"), strField(item, "description")})
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"ROLE", "DESCRIPTION"}, Rows: rows})
		case "add":
			var description string
			rest, err := parseFlags(env, "identity application role add", args[2:], func(fs *flag.FlagSet) { fs.StringVar(&description, "description", "", "description") })
			if err != nil {
				return err
			}
			if len(rest) < 2 {
				return errors.New("clientId et rôle requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodPost, base+"/"+esc(rest[0])+"/roles", map[string]any{"role": rest[1], "description": description}, &out); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, out, nil)
		case "delete":
			var yes bool
			rest, err := parseFlags(env, "identity application role delete", args[2:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
			if err != nil {
				return err
			}
			if len(rest) < 2 {
				return errors.New("clientId et rôle requis")
			}
			if err := requireYes(env, yes); err != nil {
				return err
			}
			if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0])+"/roles/"+esc(rest[1]), nil, nil); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, map[string]any{"deleted": rest[1]}, nil)
		default:
			return errors.New("sous-commande identity application role inconnue")
		}
	case "mapping":
		if len(args) < 2 {
			return errors.New("usage: identity application mapping list|add|delete <clientId> ...")
		}
		switch args[1] {
		case "list":
			if len(args) < 3 {
				return errors.New("clientId requis")
			}
			var out map[string]any
			if err := client.Do(ctx, http.MethodGet, base+"/"+esc(args[2])+"/roleMappings", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, raw := range asItems(out) {
				item := asObject(raw)
				rows = append(rows, []string{strField(item, "group"), strField(item, "role")})
			}
			return writeCommandOutput(env, globals, out, &Table{Columns: []string{"GROUP", "ROLE"}, Rows: rows})
		case "add", "delete":
			var group, role string
			var yes bool
			rest, err := parseFlags(env, "identity application mapping "+args[1], args[2:], func(fs *flag.FlagSet) {
				fs.StringVar(&group, "group", "", "group name")
				fs.StringVar(&role, "role", "", "role")
				fs.BoolVar(&yes, "yes", false, "confirm deletion")
			})
			if err != nil {
				return err
			}
			if len(rest) < 1 || group == "" || role == "" {
				return errors.New("clientId, --group et --role requis")
			}
			clientID := rest[0]
			if args[1] == "add" {
				var out map[string]any
				if err := client.Do(ctx, http.MethodPost, base+"/"+esc(clientID)+"/roleMappings", map[string]any{"group": group, "role": role}, &out); err != nil {
					return err
				}
				return writeCommandOutput(env, globals, out, nil)
			}
			if err := requireYes(env, yes); err != nil {
				return err
			}
			if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(clientID)+"/roleMappings/"+esc(group)+"/"+esc(role), nil, nil); err != nil {
				return err
			}
			return writeCommandOutput(env, globals, map[string]any{"deleted": true, "group": group, "role": role}, nil)
		default:
			return errors.New("sous-commande identity application mapping inconnue")
		}
	default:
		return errors.New("sous-commande identity application inconnue")
	}
}

func runServicePrincipal(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: identity service-principal list|create|delete")
	}
	base := tenantBase(client) + "/servicePrincipals"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "name")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "NAME"}, Rows: rows})
	case "create":
		var name string
		if _, err := parseFlags(env, "identity service-principal create", args[1:], func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "name") }); err != nil {
			return err
		}
		if name == "" {
			return errors.New("--name requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, map[string]any{"name": name}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "identity service-principal delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("uid requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	default:
		return errors.New("sous-commande identity service-principal inconnue")
	}
}

func runRoleAssignment(ctx context.Context, client *APIClient, env *Env, globals Globals, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: identity role-assignment list|create|delete")
	}
	base := tenantBase(client) + "/roleAssignments"
	switch args[0] {
	case "list":
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, base, nil, &out); err != nil {
			return err
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "principalUid"), strField(item, "role"), strField(item, "scopeType") + ":" + strField(item, "scopeUid")})
		}
		return writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "PRINCIPAL", "ROLE", "SCOPE"}, Rows: rows})
	case "create":
		var principal, role, scopeType, scopeUID string
		if _, err := parseFlags(env, "identity role-assignment create", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&principal, "principal", "", "principal uid")
			fs.StringVar(&role, "role", "", "role")
			fs.StringVar(&scopeType, "scope-type", "", "scope type")
			fs.StringVar(&scopeUID, "scope-uid", "", "scope uid")
		}); err != nil {
			return err
		}
		if principal == "" || role == "" || scopeType == "" || scopeUID == "" {
			return errors.New("--principal, --role, --scope-type et --scope-uid requis")
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodPost, base, map[string]any{"principalUid": principal, "role": role, "scopeType": scopeType, "scopeUid": scopeUID}, &out); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, out, nil)
	case "delete":
		var yes bool
		rest, err := parseFlags(env, "identity role-assignment delete", args[1:], func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "confirm deletion") })
		if err != nil {
			return err
		}
		if err := requireYes(env, yes); err != nil {
			return err
		}
		if len(rest) < 1 {
			return errors.New("uid requis")
		}
		if err := client.Do(ctx, http.MethodDelete, base+"/"+esc(rest[0]), nil, nil); err != nil {
			return err
		}
		return writeCommandOutput(env, globals, map[string]any{"deleted": rest[0]}, nil)
	default:
		return errors.New("sous-commande identity role-assignment inconnue")
	}
}

func runIdentity(ctx context.Context, env *Env, globals Globals, rest []string) int {
	if len(rest) < 2 {
		fmt.Fprintln(env.Stderr, "usage: identity user|group|mfa|application|principal|service-principal|managed-identity|role|role-assignment ...")
		return 2
	}
	client, err := newCoreClient(env, globals)
	if err != nil {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	var runErr error
	switch rest[1] {
	case "user":
		runErr = runIdentityUser(ctx, client, env, globals, rest[2:])
	case "group":
		runErr = runIdentityGroup(ctx, client, env, globals, rest[2:])
	case "application":
		runErr = runIdentityApplication(ctx, client, env, globals, rest[2:])
	case "service-principal":
		runErr = runServicePrincipal(ctx, client, env, globals, rest[2:])
	case "role-assignment":
		runErr = runRoleAssignment(ctx, client, env, globals, rest[2:])
	case "role":
		runErr = runRoles(ctx, client, env, globals, rest[2:])
	case "principal":
		if len(rest) < 3 || rest[2] != "list" {
			runErr = errors.New("usage: identity principal list")
			break
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, tenantBase(client)+"/directory/principals", nil, &out); err != nil {
			runErr = err
			break
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "uid"), strField(item, "kind"), strField(item, "name"), strField(item, "email")})
		}
		runErr = writeCommandOutput(env, globals, out, &Table{Columns: []string{"UID", "KIND", "NAME", "EMAIL"}, Rows: rows})
	case "mfa":
		runErr = runIdentityMFA(ctx, client, env, globals, rest[2:])
	case "managed-identity":
		if len(rest) < 3 || rest[2] != "list" {
			runErr = errors.New("usage: identity managed-identity list")
			break
		}
		var out map[string]any
		if err := client.Do(ctx, http.MethodGet, tenantBase(client)+"/managedIdentities", nil, &out); err != nil {
			runErr = err
			break
		}
		rows := [][]string{}
		for _, raw := range asItems(out) {
			item := asObject(raw)
			rows = append(rows, []string{strField(item, "principalId"), strField(item, "resourceName"), strField(item, "name")})
		}
		runErr = writeCommandOutput(env, globals, out, &Table{Columns: []string{"PRINCIPALID", "RESOURCE", "NAME"}, Rows: rows})
	default:
		fmt.Fprintln(env.Stderr, "sous-commande identity inconnue")
		return 2
	}
	if runErr != nil {
		fmt.Fprintln(env.Stderr, runErr)
		return 1
	}
	return 0
}
