package pipelines

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type RunnerRegistration struct {
	ID    int64  `json:"id"`
	UUID  string `json:"uuid"`
	Token string `json:"token"`
	Name  string `json:"name,omitempty"`
}

type ForgejoAdminClient struct {
	BaseURL    string
	Username   string
	Password   string
	Token      string
	HTTPClient *http.Client
}

func (c *ForgejoAdminClient) client() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *ForgejoAdminClient) do(ctx context.Context, method, rawURL string, body any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(c.Username) != "" {
		req.SetBasicAuth(strings.TrimSpace(c.Username), c.Password)
	} else if strings.TrimSpace(c.Token) != "" {
		req.Header.Set("Authorization", "token "+strings.TrimSpace(c.Token))
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return raw, resp.StatusCode, nil
}

func (c *ForgejoAdminClient) base() (string, error) {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		return "", errors.New("pipelines: URL Forgejo requise")
	}
	if _, err := url.Parse(base); err != nil {
		return "", err
	}
	return base, nil
}

// RegisterRunner uses the Forgejo >=15 direct runner registration API
// (POST /api/v1/admin/actions/runners). The returned token is shown once and
// must be persisted only in KeyVault.
func (c *ForgejoAdminClient) RegisterRunner(ctx context.Context, name, description string, ephemeral bool) (*RunnerRegistration, error) {
	base, err := c.base()
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("pipelines: nom de runner requis")
	}
	payload := map[string]any{"name": name, "description": strings.TrimSpace(description), "ephemeral": ephemeral}
	raw, status, err := c.do(ctx, http.MethodPost, base+"/api/v1/admin/actions/runners", payload)
	if err != nil {
		return nil, err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return nil, fmt.Errorf("API Forgejo register runner: HTTP %d", status)
	}
	var reg RunnerRegistration
	if err := json.Unmarshal(raw, &reg); err != nil {
		return nil, fmt.Errorf("réponse register runner invalide: %w", err)
	}
	if reg.ID <= 0 || strings.TrimSpace(reg.UUID) == "" || strings.TrimSpace(reg.Token) == "" {
		return nil, errors.New("réponse register runner incomplète")
	}
	reg.Name = name
	return &reg, nil
}

func (c *ForgejoAdminClient) DeleteRunner(ctx context.Context, id int64) error {
	base, err := c.base()
	if err != nil {
		return err
	}
	if id <= 0 {
		return errors.New("pipelines: id de runner invalide")
	}
	_, status, err := c.do(ctx, http.MethodDelete, fmt.Sprintf("%s/api/v1/admin/actions/runners/%d", base, id), nil)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent || status == http.StatusOK || status == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("API Forgejo delete runner: HTTP %d", status)
}

type AgentConfig struct {
	InstanceURL      string
	UUID             string
	Token            string
	Name             string
	Labels           []string
	Capacity         int
	DockerHost       string
	WorkDirParent    string
	Timeout          string
	FetchInterval    string
	Insecure         bool
	Envs             map[string]string
	ContainerOptions string
	ValidVolumes     []string
}

func validLabel(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" || strings.ContainsAny(label, "\r\n\x00\"'") {
		return false
	}
	return true
}

func (c AgentConfig) RenderYAML() (string, error) {
	if strings.TrimSpace(c.InstanceURL) == "" || strings.TrimSpace(c.UUID) == "" || strings.TrimSpace(c.Token) == "" {
		return "", errors.New("pipelines: instanceURL, uuid et token requis")
	}
	if len(c.Labels) == 0 {
		c.Labels = []string{"linux", "podman"}
	}
	for _, label := range c.Labels {
		if !validLabel(label) {
			return "", fmt.Errorf("pipelines: label invalide: %q", label)
		}
	}
	if c.Capacity <= 0 {
		c.Capacity = 1
	}
	if strings.TrimSpace(c.DockerHost) == "" {
		c.DockerHost = "unix:///run/podman/podman.sock"
	}
	if strings.TrimSpace(c.Timeout) == "" {
		c.Timeout = "3h"
	}
	if strings.TrimSpace(c.FetchInterval) == "" {
		c.FetchInterval = "30s"
	}
	var b strings.Builder
	b.WriteString("log:\n  level: info\n")
	b.WriteString("runner:\n")
	b.WriteString(fmt.Sprintf("  capacity: %d\n", c.Capacity))
	b.WriteString(fmt.Sprintf("  timeout: %s\n", c.Timeout))
	b.WriteString("  labels:\n")
	for _, label := range c.Labels {
		b.WriteString("    - " + strings.TrimSpace(label) + "\n")
	}
	if c.Insecure {
		b.WriteString("  insecure: true\n")
	}
	if len(c.Envs) > 0 {
		b.WriteString("  envs:\n")
		keys := make([]string, 0, len(c.Envs))
		for key := range c.Envs {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			val := strings.ReplaceAll(strings.TrimSpace(c.Envs[key]), "\n", "")
			b.WriteString(fmt.Sprintf("    %s: %q\n", key, val))
		}
	}
	b.WriteString("server:\n  connections:\n    forgejo:\n")
	b.WriteString(fmt.Sprintf("      url: %s\n", strings.TrimSpace(c.InstanceURL)))
	b.WriteString(fmt.Sprintf("      uuid: %s\n", strings.TrimSpace(c.UUID)))
	b.WriteString(fmt.Sprintf("      token: %s\n", strings.TrimSpace(c.Token)))
	b.WriteString(fmt.Sprintf("      fetch_interval: %s\n", c.FetchInterval))
	b.WriteString("container:\n")
	b.WriteString(fmt.Sprintf("  docker_host: %s\n", strings.TrimSpace(c.DockerHost)))
	b.WriteString("  network: host\n")
	b.WriteString("  privileged: false\n")
	if len(c.ValidVolumes) == 0 {
		b.WriteString("  valid_volumes: []\n")
	} else {
		b.WriteString("  valid_volumes:\n")
		for _, volume := range c.ValidVolumes {
			b.WriteString("    - " + strings.TrimSpace(volume) + "\n")
		}
	}
	if strings.TrimSpace(c.ContainerOptions) != "" {
		b.WriteString(fmt.Sprintf("  options: %q\n", strings.TrimSpace(c.ContainerOptions)))
	}
	b.WriteString("  force_pull: false\n")
	if strings.TrimSpace(c.WorkDirParent) != "" {
		b.WriteString("host:\n")
		b.WriteString(fmt.Sprintf("  workdir_parent: %s\n", strings.TrimSpace(c.WorkDirParent)))
	}
	return b.String(), nil
}
