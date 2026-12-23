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
	Name           string          `json:"name"`
	PasswordSecret string          `json:"passwordSecret,omitempty"`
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
	Vault     string                   `json:"vault"`
	Users     []messagingPrincipalDecl `json:"users"`
	Clients   []messagingPrincipalDecl `json:"clients"`
	Addresses json.RawMessage          `json:"addresses"`
	Queues    json.RawMessage          `json:"queues"`
	Topics    json.RawMessage          `json:"topics"`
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
}

type messagingAdminFactory func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (messagingAdmin, error)

type messagingProvider struct {
	*simpleProvider
	adminFactory messagingAdminFactory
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
	}
	for _, client := range spec.Clients {
		if err := validateMessagingName("client", client.Name); err != nil {
			return spec, nil, nil, nil, err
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
	for _, key := range []string{"messagingManagedUsers", "messagingManagedClients", "messagingManagedAddresses", "messagingManagedQueues", "messagingManagedTopics"} {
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
	factory := p.adminFactory
	if factory == nil {
		factory = openMessagingAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, outputs)
	if err != nil {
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

func (p *messagingProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(action, "rotate-secret") {
		return p.Apply(ctx, op, r)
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

func (a *execMessagingAdmin) EnsureUser(ctx context.Context, user messagingPrincipalDecl, password string) error {
	cmd := []string{"messaging-admin", "ensure-user", "--name", user.Name}
	_, err := a.p.execInResource(ctx, a.r, cmd, map[string]string{"MESSAGING_PASSWORD": password}, []byte(password))
	return err
}
func (a *execMessagingAdmin) DeleteUser(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-user", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureClient(ctx context.Context, client messagingPrincipalDecl, password string) error {
	cmd := []string{"messaging-admin", "ensure-client", "--name", client.Name}
	_, err := a.p.execInResource(ctx, a.r, cmd, map[string]string{"MESSAGING_PASSWORD": password}, []byte(password))
	return err
}
func (a *execMessagingAdmin) DeleteClient(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-client", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureAddress(ctx context.Context, dest messagingDestinationDecl) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "ensure-address", "--name", dest.Name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) DeleteAddress(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-address", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureQueue(ctx context.Context, dest messagingDestinationDecl) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "ensure-queue", "--name", dest.Name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) DeleteQueue(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-queue", "--name", name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) EnsureTopic(ctx context.Context, dest messagingDestinationDecl) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "ensure-topic", "--name", dest.Name}, nil, nil)
	return err
}
func (a *execMessagingAdmin) DeleteTopic(ctx context.Context, name string) error {
	_, err := a.p.execInResource(ctx, a.r, []string{"messaging-admin", "delete-topic", "--name", name}, nil, nil)
	return err
}
