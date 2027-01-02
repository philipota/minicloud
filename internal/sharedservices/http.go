package sharedservices

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultHTTPTimeout    = 15 * time.Second
	defaultPathPrefix     = "/api/v1"
	maxResponseBodyBytes  = 4 << 20
	maxDiscardedErrorBody = 64 << 10
)

// HTTPOptions configures an injectable adapter HTTP transport.
//
// Client takes precedence and is meant for tests or callers that already own
// an HTTP client. When Client is nil, NewHTTPClient builds a TLS 1.2+ client
// trusting the platform roots plus CAPEM/CAFile (or RootCAs).
type HTTPOptions struct {
	BaseURL    string
	PathPrefix string
	Client     *http.Client

	CAPEM      []byte
	CAFile     string
	RootCAs    *x509.CertPool
	ServerName string
	Timeout    time.Duration

	BearerToken string
	Headers     http.Header
}

// UpstreamError is the sanitised error returned for backend failures. It
// intentionally never includes the response body, request body, headers or a
// transport error string, because those may contain secrets echoed by a faulty
// backend.
type UpstreamError struct {
	Service    string `json:"service"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	StatusCode int    `json:"statusCode,omitempty"`
	cause      error
}

func (e *UpstreamError) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("%s: %s %s: statut HTTP %d", e.Service, e.Method, e.Path, e.StatusCode)
	}
	return fmt.Sprintf("%s: %s %s: requête vers le service impossible", e.Service, e.Method, e.Path)
}

func (e *UpstreamError) Unwrap() error { return e.cause }

// InternalCAPool builds a certificate pool from one or more PEM bundles.
func InternalCAPool(caPEM []byte) (*x509.CertPool, error) {
	if len(bytes.TrimSpace(caPEM)) == 0 {
		return nil, errors.New("bundle CA interne vide")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("bundle CA interne invalide")
	}
	return pool, nil
}

// NewHTTPClient returns the injected client when provided, otherwise a TLS
// client trusting the internal CA. InsecureSkipVerify is never enabled.
func NewHTTPClient(opts HTTPOptions) (*http.Client, error) {
	if opts.Client != nil {
		return opts.Client, nil
	}
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: strings.TrimSpace(opts.ServerName),
	}
	if len(opts.CAPEM) > 0 || strings.TrimSpace(opts.CAFile) != "" || opts.RootCAs != nil {
		var pool *x509.CertPool
		if opts.RootCAs != nil {
			pool = opts.RootCAs.Clone()
		} else {
			p, err := x509.SystemCertPool()
			if err != nil || p == nil {
				p = x509.NewCertPool()
			}
			pool = p
		}
		if len(opts.CAPEM) > 0 {
			if !pool.AppendCertsFromPEM(opts.CAPEM) {
				return nil, errors.New("bundle CA interne invalide")
			}
		}
		if path := strings.TrimSpace(opts.CAFile); path != "" {
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, errors.New("lecture du bundle CA interne impossible")
			}
			if !pool.AppendCertsFromPEM(raw) {
				return nil, errors.New("bundle CA interne invalide")
			}
		}
		tlsCfg.RootCAs = pool
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	} else {
		transport = transport.Clone()
	}
	transport.TLSClientConfig = tlsCfg
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("trop de redirections")
			}
			if len(via) > 0 && !sameOrigin(via[0].URL, req.URL) {
				return errors.New("redirection cross-origin refusée")
			}
			return nil
		},
	}
	return client, nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

type httpService struct {
	service string
	base    *url.URL
	prefix  string
	client  *http.Client
	headers http.Header
}

func newHTTPService(service string, opts HTTPOptions) (*httpService, error) {
	rawBase := strings.TrimSpace(opts.BaseURL)
	if rawBase == "" {
		return nil, fmt.Errorf("%s: URL du backend requise", service)
	}
	base, err := url.Parse(rawBase)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, fmt.Errorf("%s: URL du backend invalide", service)
	}
	if base.User != nil {
		return nil, fmt.Errorf("%s: identifiants intégrés à l'URL interdits", service)
	}
	base.Fragment = ""
	base.RawQuery = ""
	client, err := NewHTTPClient(opts)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSpace(opts.PathPrefix)
	if prefix == "" {
		prefix = defaultPathPrefix
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	prefix = strings.TrimRight(prefix, "/")
	if prefix == "" {
		return nil, fmt.Errorf("%s: préfixe d'API invalide", service)
	}
	headers := make(http.Header)
	for k, values := range opts.Headers {
		for _, v := range values {
			headers.Add(k, v)
		}
	}
	if token := strings.TrimSpace(opts.BearerToken); token != "" {
		headers.Set("Authorization", "Bearer "+token)
	}
	return &httpService{
		service: service,
		base:    base,
		prefix:  prefix,
		client:  client,
		headers: headers,
	}, nil
}

func (s *httpService) endpoint(suffix string) string {
	pathPart, rawQuery, _ := strings.Cut(suffix, "?")
	basePath := strings.TrimRight(s.base.EscapedPath(), "/")
	rawPath := basePath + s.prefix + pathPart
	u := *s.base
	u.RawQuery = rawQuery
	if unescaped, err := url.PathUnescape(rawPath); err == nil {
		u.Path = unescaped
		u.RawPath = rawPath
	} else {
		u.Path = rawPath
	}
	return u.String()
}

func (s *httpService) doJSON(ctx context.Context, method, suffix string, payload any, out any) error {
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("%s: sérialisation de la requête impossible", s.service)
		}
		reader = bytes.NewReader(raw)
	}
	endpoint := s.endpoint(suffix)
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return &UpstreamError{Service: s.service, Method: method, Path: suffix, cause: err}
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, values := range s.headers {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return &UpstreamError{Service: s.service, Method: method, Path: suffix, cause: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscardedErrorBody))
		return &UpstreamError{
			Service:    s.service,
			Method:     method,
			Path:       suffix,
			StatusCode: resp.StatusCode,
		}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent || method == http.MethodHead {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscardedErrorBody))
		return nil
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: réponse JSON invalide", s.service)
	}
	return nil
}

func (s *httpService) accountPath(id string) string {
	return "/accounts/" + url.PathEscape(id)
}

func (s *httpService) ensureAccount(ctx context.Context, id string, payload any) error {
	return s.doJSON(ctx, http.MethodPut, s.accountPath(id), payload, nil)
}

func (s *httpService) updateAccount(ctx context.Context, id string, payload any) error {
	return s.doJSON(ctx, http.MethodPut, s.accountPath(id), payload, nil)
}

func (s *httpService) disableAccount(ctx context.Context, id string) error {
	return s.doJSON(ctx, http.MethodPost, s.accountPath(id)+"/disable", map[string]bool{"disabled": true}, nil)
}

func (s *httpService) deleteAccount(ctx context.Context, id string) error {
	err := s.doJSON(ctx, http.MethodDelete, s.accountPath(id), nil, nil)
	if isHTTPStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func (s *httpService) reconcile(ctx context.Context) error {
	return s.doJSON(ctx, http.MethodGet, "/health", nil, nil)
}

func isHTTPStatus(err error, status int) bool {
	var up *UpstreamError
	if errors.As(err, &up) {
		return up.StatusCode == status
	}
	return false
}
