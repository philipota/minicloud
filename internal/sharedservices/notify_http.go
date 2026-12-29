package sharedservices

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// notifyHTTP is a small sanitized JSON transport shared by the Gotify and ntfy
// adapters. It builds requests against the configured backend base URL and
// never includes response bodies, credentials or transport error strings in
// returned errors.
type notifyHTTP struct {
	service string
	base    *url.URL
	client  *http.Client
}

func newNotifyHTTP(service string, opts HTTPOptions) (*notifyHTTP, error) {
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
	return &notifyHTTP{service: service, base: base, client: client}, nil
}

func (n *notifyHTTP) endpoint(path string) string {
	basePath := strings.TrimRight(n.base.EscapedPath(), "/")
	rawPath := basePath + path
	u := *n.base
	if unescaped, err := url.PathUnescape(rawPath); err == nil {
		u.Path = unescaped
		u.RawPath = rawPath
	} else {
		u.Path = rawPath
	}
	return u.String()
}

func (n *notifyHTTP) do(ctx context.Context, method, path, basicUser, basicPass string, headers http.Header, payload any, out any) error {
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("%s: sérialisation de la requête impossible", n.service)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, n.endpoint(path), reader)
	if err != nil {
		return &UpstreamError{Service: n.service, Method: method, Path: path, cause: err}
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if basicUser != "" || basicPass != "" {
		req.SetBasicAuth(basicUser, basicPass)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return &UpstreamError{Service: n.service, Method: method, Path: path, cause: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscardedErrorBody))
		return &UpstreamError{Service: n.service, Method: method, Path: path, StatusCode: resp.StatusCode}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent || method == http.MethodHead {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscardedErrorBody))
		return nil
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("%s: réponse JSON invalide", n.service)
	}
	return nil
}
