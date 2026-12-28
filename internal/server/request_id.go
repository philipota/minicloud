package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
)

type requestIDContextKey struct{}

var serverRequestIDRE = regexp.MustCompile(`^[A-Za-z0-9._-]{8,128}$`)

func newServerRequestID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "mc-request-id-fallback"
	}
	return hex.EncodeToString(buf)
}

func sanitizeRequestID(raw string) string {
	raw = strings.TrimSpace(raw)
	if serverRequestIDRE.MatchString(raw) {
		return raw
	}
	return ""
}

func requestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}
