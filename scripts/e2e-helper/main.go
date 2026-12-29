// Command e2e-helper prepares and cleans dedicated test accounts directly in
// the control-plane store. The generated password is written only to a
// 0600 file (--password-file) and is never printed to stdout/stderr.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: e2e-helper create|cleanup [flags]")
		os.Exit(2)
	}
	sub := os.Args[1]
	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	stateDir := fs.String("state-dir", "/home/app/.local/share/minicloud", "MiniCloud state directory")
	prefix := fs.String("prefix", "e2e-", "email/name prefix for test accounts")
	tenantName := fs.String("tenant", "homelab", "tenant name")
	groups := fs.String("groups", "admins", "comma-separated groups for created test user")
	passwordFile := fs.String("password-file", "", "file receiving the generated password (0600)")
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}
	ctx := context.Background()
	st, _, err := database.OpenStateStore(ctx, *stateDir)
	if err != nil {
		fatal(err)
	}
	defer st.Close()
	tenants, err := st.ListTenants(ctx)
	if err != nil {
		fatal(err)
	}
	var tenant domain.Tenant
	for _, t := range tenants {
		if strings.EqualFold(t.Name, *tenantName) || t.UID == *tenantName {
			tenant = t
			break
		}
	}
	if tenant.UID == "" {
		fatal(fmt.Errorf("tenant %q introuvable", *tenantName))
	}
	switch sub {
	case "cleanup":
		if err := cleanup(ctx, st, tenant, *prefix); err != nil {
			fatal(err)
		}
	case "create":
		if strings.TrimSpace(*passwordFile) == "" {
			fatal(errors.New("--password-file requis"))
		}
		if err := create(ctx, st, tenant, *prefix, *groups, *passwordFile); err != nil {
			fatal(err)
		}
	default:
		fatal(fmt.Errorf("sous-commande inconnue: %s", sub))
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "e2e-helper:", err)
	os.Exit(1)
}

func cleanup(ctx context.Context, st *store.Store, tenant domain.Tenant, prefix string) error {
	all, err := st.ListPrincipals(ctx, tenant.UID)
	if err != nil {
		return err
	}
	removed := 0
	for _, p := range all {
		if p.Kind != "user" {
			continue
		}
		if !strings.HasPrefix(p.Email, prefix) && !strings.HasPrefix(p.Name, prefix) && !strings.HasPrefix(p.Subject, prefix) {
			continue
		}
		if err := st.DeletePrincipal(ctx, p.UID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("suppression %s: %w", p.Email, err)
		}
		removed++
	}
	out, _ := json.Marshal(map[string]any{"removed": removed})
	fmt.Println(string(out))
	return nil
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func create(ctx context.Context, st *store.Store, tenant domain.Tenant, prefix, groups, passwordFile string) error {
	if strings.TrimSpace(prefix) == "" {
		return errors.New("prefix vide")
	}
	suffix, err := randomToken(6)
	if err != nil {
		return err
	}
	suffix = strings.ToLower(strings.ReplaceAll(suffix, "_", "x"))
	suffix = strings.ReplaceAll(suffix, "-", "y")
	name := prefix + suffix
	email := prefix + suffix + "@example.test"
	password, err := randomToken(24)
	if err != nil {
		return err
	}
	hash, err := auth.HashSecret(password)
	if err != nil {
		return err
	}
	user, err := st.UpsertUserBySubject(ctx, tenant.UID, email, email, name, nil)
	if err != nil {
		return err
	}
	if err := st.UpdatePrincipalSecretHash(ctx, user.UID, hash); err != nil {
		return err
	}
	if _, err := st.RotateSecurityStamp(ctx, user.UID); err != nil {
		return err
	}
	for _, raw := range strings.Split(groups, ",") {
		groupName := strings.TrimSpace(raw)
		if groupName == "" {
			continue
		}
		group, err := st.GetGroupByName(ctx, tenant.UID, groupName)
		if errors.Is(err, store.ErrNotFound) {
			group, err = st.CreateGroup(ctx, tenant.UID, groupName)
			if err != nil {
				return err
			}
			uid, _ := domain.NewUID()
			if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: uid, PrincipalUID: group.UID, Role: "owner", ScopeType: string(domain.ScopeTenant), ScopeUID: tenant.UID, TenantUID: tenant.UID}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := st.AddGroupMember(ctx, group.UID, user.UID); err != nil && !errors.Is(err, store.ErrConflict) {
			return err
		}
	}
	if err := os.WriteFile(passwordFile, []byte(password), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(passwordFile, 0o600); err != nil {
		return err
	}
	out, _ := json.Marshal(map[string]any{"uid": user.UID, "name": name, "email": email, "tenant": tenant.Name})
	fmt.Println(string(out))
	return nil
}
