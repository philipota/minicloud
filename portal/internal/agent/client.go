package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var ErrDisabled = errors.New("agent d'opérations non configuré")

type UnitStatus struct {
	Unit          string `json:"unit"`
	LoadState     string `json:"load_state"`
	ActiveState   string `json:"active_state"`
	SubState      string `json:"sub_state"`
	UnitFileState string `json:"unit_file_state"`
	MainPID       int    `json:"main_pid"`
	ExecMainCode  int    `json:"exec_main_code"`
}

type ActionResult struct {
	Unit   string `json:"unit"`
	Action string `json:"action"`
	Force  bool   `json:"force,omitempty"`
	Result string `json:"result"`
	OK     bool   `json:"ok"`
}

type CPUInfo struct {
	Percent float64 `json:"percent"`
	Count   int     `json:"count"`
	Load1   float64 `json:"load1"`
	Load5   float64 `json:"load5"`
	Load15  float64 `json:"load15"`
}

type MemoryInfo struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	Percent        float64 `json:"percent"`
	SwapTotalBytes uint64  `json:"swap_total_bytes"`
	SwapUsedBytes  uint64  `json:"swap_used_bytes"`
	SwapPercent    float64 `json:"swap_percent"`
}

type DiskInfo struct {
	Label      string  `json:"label"`
	Path       string  `json:"path"`
	Mount      string  `json:"mount"`
	Filesystem string  `json:"filesystem"`
	TotalBytes uint64  `json:"total_bytes"`
	UsedBytes  uint64  `json:"used_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	Percent    float64 `json:"percent"`
}

type SystemInfo struct {
	Hostname      string     `json:"hostname"`
	Timestamp     time.Time  `json:"timestamp"`
	UptimeSeconds float64    `json:"uptime_seconds"`
	CPU           CPUInfo    `json:"cpu"`
	Memory        MemoryInfo `json:"memory"`
	Disks         []DiskInfo `json:"disks"`
}

type LogsResult struct {
	Unit  string   `json:"unit"`
	Lines []string `json:"lines"`
}

type AgentError struct {
	Status  int
	Code    string
	Message string
}

func (e *AgentError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

type Client struct {
	socketPath string
	token      string
	http       *http.Client
}

func New(socketPath, tokenFile string) (*Client, error) {
	socketPath = strings.TrimSpace(socketPath)
	if socketPath == "" {
		return &Client{}, nil
	}
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		return nil, fmt.Errorf("lecture token agent: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return nil, errors.New("token agent vide")
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{
		socketPath: socketPath,
		token:      token,
		http:       &http.Client{Transport: transport, Timeout: 35 * time.Second},
	}, nil
}

func (c *Client) Enabled() bool { return c != nil && c.socketPath != "" }

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://portal-agent"+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("agent indisponible: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &envelope)
		msg := envelope.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &AgentError{Status: resp.StatusCode, Code: envelope.Error.Code, Message: msg}
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("réponse agent invalide: %w", err)
	}
	return nil
}

func (c *Client) Status(ctx context.Context) ([]UnitStatus, error) {
	var out struct {
		Units []UnitStatus `json:"units"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/units", nil, &out); err != nil {
		return nil, err
	}
	return out.Units, nil
}

func (c *Client) Action(ctx context.Context, unit, action string, force bool) (ActionResult, error) {
	var out ActionResult
	path := "/v1/units/" + url.PathEscape(unit) + "/action"
	body := map[string]any{"action": action}
	if force {
		body["force"] = true
	}
	if err := c.do(ctx, http.MethodPost, path, body, &out); err != nil {
		return ActionResult{}, err
	}
	return out, nil
}

func (c *Client) System(ctx context.Context) (SystemInfo, error) {
	var out SystemInfo
	if err := c.do(ctx, http.MethodGet, "/v1/system", nil, &out); err != nil {
		return SystemInfo{}, err
	}
	return out, nil
}

func (c *Client) Logs(ctx context.Context, unit string, lines int) (LogsResult, error) {
	var out LogsResult
	path := "/v1/units/" + url.PathEscape(unit) + "/logs?lines=" + url.QueryEscape(fmt.Sprintf("%d", lines))
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return LogsResult{}, err
	}
	return out, nil
}
