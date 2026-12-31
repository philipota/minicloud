package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
)

var messagingNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/*-]{0,127}$`)

type messagingPrincipalDecl struct {
	Name           string `json:"name"`
	PasswordSecret string `json:"passwordSecret,omitempty"`
	// CredentialMode is the optional credential policy. Only "static" (default)
	// is reconciled by this provider; "lease" maps to the MSI token gateway
	// (short-lived) and is rejected here to avoid a long-lived app password.
	CredentialMode string          `json:"credentialMode,omitempty"`
	Permissions    json.RawMessage `json:"permissions,omitempty"`
	Addresses      []string        `json:"addresses,omitempty"`
	Queues         []string        `json:"queues,omitempty"`
	Topics         []string        `json:"topics,omitempty"`
}

type messagingDestinationDecl struct {
	Name        string          `json:"name"`
	Permissions json.RawMessage `json:"permissions,omitempty"`
	Durable     bool            `json:"durable,omitempty"`
}

type messagingSpec struct {
	Vault       string                   `json:"vault"`
	Host        string                   `json:"host"`
	ConsoleHost string                   `json:"consoleHost"`
	Exposure    string                   `json:"exposure"`
	Users       []messagingPrincipalDecl `json:"users"`
	Clients     []messagingPrincipalDecl `json:"clients"`
	Addresses   json.RawMessage          `json:"addresses"`
	Queues      json.RawMessage          `json:"queues"`
	Topics      json.RawMessage          `json:"topics"`
}

type messagingAdmin interface {
	EnsureUser(ctx context.Context, user messagingPrincipalDecl, password string) error
	DeleteUser(ctx context.Context, name string) error
	EnsureClient(ctx context.Context, client messagingPrincipalDecl, password string) error
	DeleteClient(ctx context.Context, name string) error
	EnsureAddress(ctx context.Context, dest messagingDestinationDecl) error
	DeleteAddress(ctx context.Context, name string) error
	EnsureQueue(ctx context.Context, dest messagingDestinationDecl) error
	DeleteQueue(ctx context.Context, name string) error
	EnsureTopic(ctx context.Context, dest messagingDestinationDecl) error
	DeleteTopic(ctx context.Context, name string) error
	// Console account management: Artemis web-console logins (distinct from
	// messaging clients/users). Secrets must be sent via env/stdin only.
	EnsureConsoleUser(ctx context.Context, username, password string) error
	DisableConsoleUser(ctx context.Context, username string) error
	DeleteConsoleUser(ctx context.Context, username string) error
}

type messagingAdminFactory func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (messagingAdmin, error)

type messagingProvider struct {
	*simpleProvider
	adminFactory messagingAdminFactory
	declarative  bool
}

func validateMessagingName(kind, name string) error {
	if !messagingNameRE.MatchString(name) {
		return fmt.Errorf("%s messaging invalide: %q", kind, name)
	}
	return nil
}

func parseMessagingDestinations(raw json.RawMessage) ([]messagingDestinationDecl, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err == nil {
		out := make([]messagingDestinationDecl, 0, len(items))
		for _, item := range items {
			var asString string
			if err := json.Unmarshal(item, &asString); err == nil {
				if err := validateMessagingName("destination", asString); err != nil {
					return nil, err
				}
				out = append(out, messagingDestinationDecl{Name: asString})
				continue
			}
			var decl messagingDestinationDecl
			if err := json.Unmarshal(item, &decl); err != nil {
				return nil, fmt.Errorf("destination messaging invalide: %w", err)
			}
			if decl.Name == "" {
				var alt struct {
					Address string `json:"address"`
					Queue   string `json:"queue"`
					Topic   string `json:"topic"`
				}
				_ = json.Unmarshal(item, &alt)
				if alt.Address != "" {
					decl.Name = alt.Address
				} else if alt.Queue != "" {
					decl.Name = alt.Queue
				} else if alt.Topic != "" {
					decl.Name = alt.Topic
				}
			}
			if err := validateMessagingName("destination", decl.Name); err != nil {
				return nil, err
			}
			out = append(out, decl)
		}
		return out, nil
	}
	var mapped map[string]string
	if err := json.Unmarshal(raw, &mapped); err != nil {
		return nil, errors.New("destinations messaging invalides")
	}
	keys := make([]string, 0, len(mapped))
	for k := range mapped {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]messagingDestinationDecl, 0, len(keys))
	for _, k := range keys {
		if err := validateMessagingName("destination", k); err != nil {
			return nil, err
		}
		decl := messagingDestinationDecl{Name: k}
		if v := mapped[k]; v != "" {
			rawPerm, _ := json.Marshal(v)
			decl.Permissions = rawPerm
		}
		out = append(out, decl)
	}
	return out, nil
}

func parseMessagingSpec(raw json.RawMessage) (messagingSpec, []messagingDestinationDecl, []messagingDestinationDecl, []messagingDestinationDecl, error) {
	var spec messagingSpec
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return spec, nil, nil, nil, fmt.Errorf("spec messaging invalide: %w", err)
		}
	}
	for _, user := range spec.Users {
		if err := validateMessagingName("utilisateur", user.Name); err != nil {
			return spec, nil, nil, nil, err
		}
		if err := validateStaticCredentialMode(user.CredentialMode); err != nil {
			return spec, nil, nil, nil, fmt.Errorf("utilisateur messaging %q: %w", user.Name, err)
		}
	}
	for _, client := range spec.Clients {
		if err := validateMessagingName("client", client.Name); err != nil {
			return spec, nil, nil, nil, err
		}
		if err := validateStaticCredentialMode(client.CredentialMode); err != nil {
			return spec, nil, nil, nil, fmt.Errorf("client messaging %q: %w", client.Name, err)
		}
	}
	addresses, err := parseMessagingDestinations(spec.Addresses)
	if err != nil {
		return spec, nil, nil, nil, err
	}
	queues, err := parseMessagingDestinations(spec.Queues)
	if err != nil {
		return spec, nil, nil, nil, err
	}
	topics, err := parseMessagingDestinations(spec.Topics)
	if err != nil {
		return spec, nil, nil, nil, err
	}
	return spec, addresses, queues, topics, nil
}

func (p *messagingProvider) validateVaultSecrets(ctx context.Context, r domain.Resource, spec messagingSpec) error {
	needsVault := false
	for _, list := range [][]messagingPrincipalDecl{spec.Users, spec.Clients} {
		for _, principal := range list {
			if principal.PasswordSecret != "" {
				needsVault = true
				break
			}
		}
	}
	if !needsVault {
		return nil
	}
	vault, err := p.findVaultResource(ctx, r, spec.Vault)
	if err != nil {
		return err
	}
	for _, list := range [][]messagingPrincipalDecl{spec.Users, spec.Clients} {
		for _, principal := range list {
			if principal.PasswordSecret != "" {
				if _, err := revealVaultNamedSecret(ctx, p.sec, r, vault, principal.PasswordSecret); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (p *messagingProvider) resolvePrincipals(ctx context.Context, r domain.Resource, spec messagingSpec, refs map[string]string) (map[string]string, map[string]string, error) {
	return resolveMessagingPrincipals(ctx, p.simpleProvider, r, spec, refs)
}

func resolveMessagingPrincipals(ctx context.Context, p *simpleProvider, r domain.Resource, spec messagingSpec, refs map[string]string) (map[string]string, map[string]string, error) {
	var vault *domain.Resource
	needsVault := false
	for _, list := range [][]messagingPrincipalDecl{spec.Users, spec.Clients} {
		for _, principal := range list {
			if principal.PasswordSecret != "" {
				needsVault = true
			}
		}
	}
	if needsVault {
		v, err := p.findVaultResource(ctx, r, spec.Vault)
		if err != nil {
			return nil, nil, err
		}
		vault = &v
	}
	resolve := func(principals []messagingPrincipalDecl, kind string) (map[string]string, error) {
		passwords := map[string]string{}
		for _, principal := range principals {
			if principal.PasswordSecret != "" {
				pass, err := revealVaultNamedSecret(ctx, p.sec, r, *vault, principal.PasswordSecret)
				if err != nil {
					return nil, err
				}
				passwords[principal.Name] = pass
				continue
			}
			key := kind + "-" + principal.Name
			if refs[key] == "" && r.SecretRefs[key] != "" {
				refs[key] = r.SecretRefs[key]
			}
			if ref := refs[key]; ref != "" {
				plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
				if err != nil {
					return nil, fmt.Errorf("secret généré pour %s %q introuvable: %w", kind, principal.Name, err)
				}
				passwords[principal.Name] = string(plain)
				continue
			}
			value, err := password()
			if err != nil {
				return nil, err
			}
			if _, err := storeGeneratedSecret(ctx, p.sec, r, refs, key, []byte(value)); err != nil {
				return nil, err
			}
			passwords[principal.Name] = value
		}
		return passwords, nil
	}
	userPasswords, err := resolve(spec.Users, "user")
	if err != nil {
		return nil, nil, err
	}
	clientPasswords, err := resolve(spec.Clients, "client")
	if err != nil {
		return nil, nil, err
	}
	return userPasswords, clientPasswords, nil
}

func messagingConfigHash(spec messagingSpec, addresses, queues, topics []messagingDestinationDecl, userPasswords, clientPasswords map[string]string) string {
	userHashes := map[string]string{}
	for k, v := range userPasswords {
		userHashes[k] = sha256Hex(v)
	}
	clientHashes := map[string]string{}
	for k, v := range clientPasswords {
		clientHashes[k] = sha256Hex(v)
	}
	payload := map[string]any{
		"users": spec.Users, "clients": spec.Clients,
		"addresses": addresses, "queues": queues, "topics": topics,
		"userPasswords": userHashes, "clientPasswords": clientHashes,
	}
	raw, _ := json.Marshal(payload)
	return sha256Hex(string(raw))
}

func preserveMessagingMetadata(r domain.Resource, out map[string]any) map[string]any {
	merged := copyOutputs(out)
	for _, key := range []string{"messagingConfigHash", "messagingManagedUsers", "messagingManagedClients", "messagingManagedAddresses", "messagingManagedQueues", "messagingManagedTopics"} {
		if _, ok := merged[key]; !ok {
			if v, ok := r.Outputs[key]; ok {
				merged[key] = v
			}
		}
	}
	return merged
}

func makeNameList[T any](list []T, nameOf func(T) string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, nameOf(item))
	}
	return out
}

func (p *messagingProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, addresses, queues, topics, err := parseMessagingSpec(r.Spec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	if err := p.validateVaultSecrets(ctx, r, spec); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	status, out, refs, err := p.simpleProvider.Apply(ctx, op, r)
	if err != nil {
		return status, out, refs, err
	}
	outputs := preserveMessagingMetadata(r, out)
	mergedRefs := mergeRefs(r.SecretRefs, refs)
	userPasswords, clientPasswords, err := p.resolvePrincipals(ctx, r, spec, mergedRefs)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	hash := messagingConfigHash(spec, addresses, queues, topics, userPasswords, clientPasswords)
	prevHash, _ := r.Outputs["messagingConfigHash"].(string)
	prevUsers := stringSliceFromAny(r.Outputs["messagingManagedUsers"])
	prevClients := stringSliceFromAny(r.Outputs["messagingManagedClients"])
	prevAddresses := stringSliceFromAny(r.Outputs["messagingManagedAddresses"])
	prevQueues := stringSliceFromAny(r.Outputs["messagingManagedQueues"])
	prevTopics := stringSliceFromAny(r.Outputs["messagingManagedTopics"])
	if prevHash == hash {
		outputs["messagingConfigHash"] = hash
		return status, outputs, mergedRefs, nil
	}
	if len(spec.Users) == 0 && len(spec.Clients) == 0 && len(addresses) == 0 && len(queues) == 0 && len(topics) == 0 && len(prevUsers) == 0 && len(prevClients) == 0 && len(prevAddresses) == 0 && len(prevQueues) == 0 && len(prevTopics) == 0 {
		outputs["messagingConfigHash"] = hash
		return status, outputs, mergedRefs, nil
	}
	if p.declarative && usesDefaultMessagingAdminFactory(p) {
		outputs["messagingManagedUsers"] = makeNameList(spec.Users, func(u messagingPrincipalDecl) string { return u.Name })
		outputs["messagingManagedClients"] = makeNameList(spec.Clients, func(c messagingPrincipalDecl) string { return c.Name })
		outputs["messagingManagedAddresses"] = makeNameList(addresses, func(d messagingDestinationDecl) string { return d.Name })
		outputs["messagingManagedQueues"] = makeNameList(queues, func(d messagingDestinationDecl) string { return d.Name })
		outputs["messagingManagedTopics"] = makeNameList(topics, func(d messagingDestinationDecl) string { return d.Name })
		outputs["messagingConfigHash"] = hash
		return status, outputs, mergedRefs, nil
	}
	factory := p.adminFactory
	if factory == nil {
		factory = openMessagingAdmin
	}
	var admin messagingAdmin
	if err := retryTransient(ctx, func() error {
		var openErr error
		admin, openErr = factory(ctx, p.simpleProvider, r, outputs)
		return openErr
	}); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	for _, user := range spec.Users {
		if err := admin.EnsureUser(ctx, user, userPasswords[user.Name]); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("utilisateur messaging %q: %w", user.Name, err)
		}
	}
	for _, client := range spec.Clients {
		if err := admin.EnsureClient(ctx, client, clientPasswords[client.Name]); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("client messaging %q: %w", client.Name, err)
		}
	}
	for _, address := range addresses {
		if err := admin.EnsureAddress(ctx, address); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("adresse messaging %q: %w", address.Name, err)
		}
	}
	for _, queue := range queues {
		if err := admin.EnsureQueue(ctx, queue); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("queue messaging %q: %w", queue.Name, err)
		}
	}
	for _, topic := range topics {
		if err := admin.EnsureTopic(ctx, topic); err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("topic messaging %q: %w", topic.Name, err)
		}
	}
	desiredUsers := stringSet(makeNameList(spec.Users, func(u messagingPrincipalDecl) string { return u.Name }))
	desiredClients := stringSet(makeNameList(spec.Clients, func(c messagingPrincipalDecl) string { return c.Name }))
	desiredAddresses := stringSet(makeNameList(addresses, func(d messagingDestinationDecl) string { return d.Name }))
	desiredQueues := stringSet(makeNameList(queues, func(d messagingDestinationDecl) string { return d.Name }))
	desiredTopics := stringSet(makeNameList(topics, func(d messagingDestinationDecl) string { return d.Name }))
	for _, old := range prevUsers {
		if !desiredUsers[old] {
			if err := admin.DeleteUser(ctx, old); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression utilisateur messaging %q: %w", old, err)
			}
			deleteMessagingSecretRef(ctx, p, r, mergedRefs, "user-"+old)
		}
	}
	for _, old := range prevClients {
		if !desiredClients[old] {
			if err := admin.DeleteClient(ctx, old); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression client messaging %q: %w", old, err)
			}
			deleteMessagingSecretRef(ctx, p, r, mergedRefs, "client-"+old)
		}
	}
	for _, old := range prevAddresses {
		if !desiredAddresses[old] {
			if err := admin.DeleteAddress(ctx, old); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression adresse messaging %q: %w", old, err)
			}
		}
	}
	for _, old := range prevQueues {
		if !desiredQueues[old] {
			if err := admin.DeleteQueue(ctx, old); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression queue messaging %q: %w", old, err)
			}
		}
	}
	for _, old := range prevTopics {
		if !desiredTopics[old] {
			if err := admin.DeleteTopic(ctx, old); err != nil {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("suppression topic messaging %q: %w", old, err)
			}
		}
	}
	outputs["messagingManagedUsers"] = makeNameList(spec.Users, func(u messagingPrincipalDecl) string { return u.Name })
	outputs["messagingManagedClients"] = makeNameList(spec.Clients, func(c messagingPrincipalDecl) string { return c.Name })
	outputs["messagingManagedAddresses"] = makeNameList(addresses, func(d messagingDestinationDecl) string { return d.Name })
	outputs["messagingManagedQueues"] = makeNameList(queues, func(d messagingDestinationDecl) string { return d.Name })
	outputs["messagingManagedTopics"] = makeNameList(topics, func(d messagingDestinationDecl) string { return d.Name })
	outputs["messagingConfigHash"] = hash
	return status, outputs, mergedRefs, nil
}

func deleteMessagingSecretRef(ctx context.Context, p *messagingProvider, r domain.Resource, refs map[string]string, key string) {
	if ref := refs[key]; ref != "" {
		_ = p.sec.Delete(ctx, r.TenantUID, ref)
		delete(refs, key)
	}
}

type messagingLister interface {
	ListUsers(ctx context.Context) ([]string, error)
	ListClients(ctx context.Context) ([]string, error)
	ListAddresses(ctx context.Context) ([]string, error)
	ListQueues(ctx context.Context) ([]string, error)
	ListTopics(ctx context.Context) ([]string, error)
}

func (p *messagingProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	status, err := p.simpleProvider.Observe(ctx, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || status.Health != "Healthy" {
		return status, err
	}
	if p.declarative && usesDefaultMessagingAdminFactory(p) {
		return status, nil
	}
	spec, addresses, queues, topics, err := parseMessagingSpec(r.Spec)
	if err != nil {
		return status, err
	}
	factory := p.adminFactory
	if factory == nil {
		factory = openMessagingAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, r.Outputs)
	if err != nil {
		return status, err
	}
	lister, ok := admin.(messagingLister)
	if !ok {
		return status, nil
	}
	check := func(kind string, desired []string, listFn func(context.Context) ([]string, error)) error {
		if len(desired) == 0 {
			return nil
		}
		list, err := listFn(ctx)
		if err != nil {
			return err
		}
		existing := stringSet(list)
		for _, name := range desired {
			if !existing[name] {
				status.Health = "Degraded"
			}
		}
		return nil
	}
	if err := check("users", makeNameList(spec.Users, func(u messagingPrincipalDecl) string { return u.Name }), lister.ListUsers); err != nil {
		return status, err
	}
	if err := check("clients", makeNameList(spec.Clients, func(c messagingPrincipalDecl) string { return c.Name }), lister.ListClients); err != nil {
		return status, err
	}
	if err := check("addresses", makeNameList(addresses, func(d messagingDestinationDecl) string { return d.Name }), lister.ListAddresses); err != nil {
		return status, err
	}
	if err := check("queues", makeNameList(queues, func(d messagingDestinationDecl) string { return d.Name }), lister.ListQueues); err != nil {
		return status, err
	}
	if err := check("topics", makeNameList(topics, func(d messagingDestinationDecl) string { return d.Name }), lister.ListTopics); err != nil {
		return status, err
	}
	return status, nil
}

func (p *execMessagingAdmin) ListUsers(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"messaging-admin", "list-users"})
}
func (p *execMessagingAdmin) ListClients(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"messaging-admin", "list-clients"})
}
func (p *execMessagingAdmin) ListAddresses(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"messaging-admin", "list-addresses"})
}
func (p *execMessagingAdmin) ListQueues(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"messaging-admin", "list-queues"})
}
func (p *execMessagingAdmin) ListTopics(ctx context.Context) ([]string, error) {
	return execListLines(ctx, p.p, p.r, []string{"messaging-admin", "list-topics"})
}

func (p *messagingProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		status, out, refs, err := p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
		if err != nil {
			return status, out, refs, err
		}
		rCopy := r
		rCopy.Outputs = preserveMessagingMetadata(r, out)
		rCopy.SecretRefs = mergeRefs(r.SecretRefs, refs)
		return p.Apply(ctx, op, rCopy)
	}
	return p.simpleProvider.ActionWithParams(ctx, op, r, action, params)
}

func openMessagingAdmin(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (messagingAdmin, error) {
	return &execMessagingAdmin{p: p, r: r}, nil
}

type execMessagingAdmin struct {
	p *simpleProvider
	r domain.Resource
}

func appendMessagingPermissionArgs(cmd []string, permissions json.RawMessage, durable bool) []string {
	if perms := strings.TrimSpace(string(permissions)); perms != "" && perms != "null" {
		cmd = append(cmd, "--permissions", perms)
	}
	if durable {
		cmd = append(cmd, "--durable")
	}
	return cmd
}

func appendMessagingPrincipalArgs(cmd []string, principal messagingPrincipalDecl) []string {
	cmd = appendMessagingPermissionArgs(cmd, principal.Permissions, false)
	if len(principal.Addresses) > 0 {
		cmd = append(cmd, "--addresses", strings.Join(principal.Addresses, ","))
	}
	if len(principal.Queues) > 0 {
		cmd = append(cmd, "--queues", strings.Join(principal.Queues, ","))
	}
	if len(principal.Topics) > 0 {
		cmd = append(cmd, "--topics", strings.Join(principal.Topics, ","))
	}
	return cmd
}

func (a *execMessagingAdmin) EnsureUser(ctx context.Context, user messagingPrincipalDecl, password string) error {
	cmd := appendMessagingPrincipalArgs([]string{"messaging-admin", "ensure-user", "--name", user.Name}, user)
	_, err := a.p.execInResource(ctx, a.r, cmd, map[string]string{"MESSAGING_PASSWORD": password}, []byte(password))
	return err
}
func (a *execMessagingAdmin) DeleteUser(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-user", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureClient(ctx context.Context, client messagingPrincipalDecl, password string) error {
	cmd := appendMessagingPrincipalArgs([]string{"messaging-admin", "ensure-client", "--name", client.Name}, client)
	_, err := a.p.execInResource(ctx, a.r, cmd, map[string]string{"MESSAGING_PASSWORD": password}, []byte(password))
	return err
}
func (a *execMessagingAdmin) DeleteClient(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-client", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureAddress(ctx context.Context, dest messagingDestinationDecl) error {
	cmd := appendMessagingPermissionArgs([]string{"messaging-admin", "ensure-address", "--name", dest.Name}, dest.Permissions, dest.Durable)
	_, err := a.p.execInResource(ctx, a.r, cmd, nil, nil)
	return err
}
func (a *execMessagingAdmin) DeleteAddress(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-address", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureQueue(ctx context.Context, dest messagingDestinationDecl) error {
	cmd := appendMessagingPermissionArgs([]string{"messaging-admin", "ensure-queue", "--name", dest.Name}, dest.Permissions, dest.Durable)
	_, err := a.p.execInResource(ctx, a.r, cmd, nil, nil)
	return err
}
func (a *execMessagingAdmin) DeleteQueue(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-queue", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureTopic(ctx context.Context, dest messagingDestinationDecl) error {
	cmd := appendMessagingPermissionArgs([]string{"messaging-admin", "ensure-topic", "--name", dest.Name}, dest.Permissions, dest.Durable)
	_, err := a.p.execInResource(ctx, a.r, cmd, nil, nil)
	return err
}
func (a *execMessagingAdmin) DeleteTopic(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-topic", "--name", name}, nil, nil)
	return err
}

// artemisConsoleUserScript manages Artemis web-console users through the
// broker's own management CLI inside the running Artemis container. The
// password is read from stdin (and also accepted through the environment by the
// caller contract) and written to a private @argfile; it never appears in the
// host process argv or in returned errors. The broker security store is
// in-memory for these users and the controller re-synchronises active accounts
// after a broker restart.
const artemisConsoleUserScript = `set -eu
umask 077
action="$1"
user="$2"
if [ -z "$user" ]; then exit 1; fi
out="/tmp/mc-console-user.$$.out"
args="/tmp/mc-console-user.$$.args"
cleanup() { rm -f "$out" "$args"; }
trap cleanup EXIT HUP INT TERM
run_user_cmd() {
  cmd="$1"
  shift
  {
    printf '%s\n' --user "$ARTEMIS_USER" --password "$ARTEMIS_PASSWORD" --url tcp://127.0.0.1:61616 --silent
    for arg in "$@"; do printf '%s\n' "$arg"; done
  } > "$args"
  ./bin/artemis user "$cmd" @"$args" >"$out" 2>&1 || true
}
case "$action" in
  ensure)
    pass=$(cat)
    if [ -z "$pass" ]; then exit 1; fi
    run_user_cmd reset --user-command-user "$user" --user-command-password "$pass" --role amq --plaintext
    if grep -q "reset successfully" "$out"; then exit 0; fi
    run_user_cmd add --user-command-user "$user" --user-command-password "$pass" --role amq --plaintext
    if grep -q "added successfully" "$out"; then exit 0; fi
    exit 1
    ;;
  remove)
    run_user_cmd rm --user-command-user "$user"
    if grep -q "removed successfully" "$out"; then exit 0; fi
    if grep -qi "does not exist" "$out"; then exit 0; fi
    exit 1
    ;;
  *)
    exit 1
    ;;
esac
`

func (a *execMessagingAdmin) EnsureConsoleUser(ctx context.Context, username, password string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"/bin/sh", "-c", artemisConsoleUserScript, "minicloud-console-user", "ensure", username}, map[string]string{"MESSAGING_PASSWORD": password}, []byte(password))
	return err
}

func (a *execMessagingAdmin) DisableConsoleUser(ctx context.Context, username string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"/bin/sh", "-c", artemisConsoleUserScript, "minicloud-console-user", "remove", username}, nil, nil)
	return err
}

func (a *execMessagingAdmin) DeleteConsoleUser(ctx context.Context, username string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"/bin/sh", "-c", artemisConsoleUserScript, "minicloud-console-user", "remove", username}, nil, nil)
	return err
}
