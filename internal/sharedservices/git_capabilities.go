package sharedservices

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

var ErrCapabilityNotSupported = errors.New("capacité non supportée par le backend")

type GitRunnerRegistration struct {
	ID    int64  `json:"id"`
	UUID  string `json:"uuid"`
	Token string `json:"token"`
	Name  string `json:"name,omitempty"`
}

// GitCapabilities is the optional administration contract implemented by the
// shared Git bridge. Backends that do not implement Actions/runners/releases
// return ErrCapabilityNotSupported; MiniCloud surfaces an explicit error
// without falling back to direct Forgejo admin access.
type GitCapabilities interface {
	ActionsEnabled(ctx context.Context) (bool, error)
	RegisterRunner(ctx context.Context, name, description string, ephemeral bool) (GitRunnerRegistration, error)
	DeleteRunner(ctx context.Context, id int64) error
	LatestReleaseAsset(ctx context.Context, repo, asset string) (tag string, content []byte, err error)
	PutRepoSecret(ctx context.Context, repo, name, value string) error
}

var _ GitCapabilities = (*GitAdapter)(nil)

func capabilityError(op string, err error) error {
	if err == nil {
		return nil
	}
	if isHTTPStatus(err, http.StatusNotFound) || isHTTPStatus(err, http.StatusNotImplemented) {
		return fmt.Errorf("%s: %w", op, ErrCapabilityNotSupported)
	}
	return fmt.Errorf("%s: %w", op, err)
}

func (a *GitAdapter) ActionsEnabled(ctx context.Context) (bool, error) {
	var out struct {
		Enabled bool `json:"enabled"`
	}
	if err := a.svc.doJSON(ctx, http.MethodGet, "/actions", nil, &out); err != nil {
		return false, capabilityError("actions", err)
	}
	return out.Enabled, nil
}

func (a *GitAdapter) RegisterRunner(ctx context.Context, name, description string, ephemeral bool) (GitRunnerRegistration, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return GitRunnerRegistration{}, errors.New("git bridge: nom de runner requis")
	}
	payload := map[string]any{"name": name, "description": strings.TrimSpace(description), "ephemeral": ephemeral}
	var out GitRunnerRegistration
	if err := a.svc.doJSON(ctx, http.MethodPost, "/runners", payload, &out); err != nil {
		return GitRunnerRegistration{}, capabilityError("register runner", err)
	}
	if out.ID <= 0 || strings.TrimSpace(out.UUID) == "" || strings.TrimSpace(out.Token) == "" {
		return GitRunnerRegistration{}, errors.New("git bridge: réponse register runner incomplète")
	}
	out.Name = name
	return out, nil
}

func (a *GitAdapter) DeleteRunner(ctx context.Context, id int64) error {
	if id <= 0 {
		return errors.New("git bridge: id de runner invalide")
	}
	err := a.svc.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/runners/%d", id), nil, nil)
	if isHTTPStatus(err, http.StatusNotFound) {
		return nil
	}
	return capabilityError("delete runner", err)
}

func splitGitRepo(repo string) (string, string, error) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(repo), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("git bridge: dépôt invalide (owner/repo attendu): %q", repo)
	}
	return parts[0], parts[1], nil
}

func (a *GitAdapter) LatestReleaseAsset(ctx context.Context, repo, asset string) (string, []byte, error) {
	owner, name, err := splitGitRepo(repo)
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(asset) == "" {
		asset = "release.json"
	}
	suffix := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/releases/latest?asset=" + url.QueryEscape(asset)
	var out struct {
		Tag           string `json:"tag"`
		ContentBase64 string `json:"contentBase64"`
	}
	if err := a.svc.doJSON(ctx, http.MethodGet, suffix, nil, &out); err != nil {
		return "", nil, capabilityError("latest release", err)
	}
	if strings.TrimSpace(out.Tag) == "" || out.ContentBase64 == "" {
		return "", nil, errors.New("git bridge: réponse release incomplète")
	}
	content, err := base64.StdEncoding.DecodeString(out.ContentBase64)
	if err != nil {
		return "", nil, errors.New("git bridge: contenu release invalide")
	}
	return out.Tag, content, nil
}

func (a *GitAdapter) PutRepoSecret(ctx context.Context, repo, secretName, value string) error {
	owner, name, err := splitGitRepo(repo)
	if err != nil {
		return err
	}
	secretName = strings.TrimSpace(secretName)
	if secretName == "" || strings.ContainsAny(secretName, " /\\?#") {
		return fmt.Errorf("git bridge: nom de secret invalide: %q", secretName)
	}
	suffix := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/secrets/" + url.PathEscape(secretName)
	err = a.svc.doJSON(ctx, http.MethodPut, suffix, map[string]string{"value": value}, nil)
	if err != nil {
		return capabilityError("put repo secret", err)
	}
	return nil
}
