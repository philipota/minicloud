package jobs

import (
	"regexp"
	"strings"
)

var (
	secretPattern = regexp.MustCompile(`(?i)\b(token|secret|password|passwd|pwd|api[_-]?key|private[_-]?key|credential|authorization|bearer)\b(\s*[:=]\s*|\s+)?([^\s,;]+)`)
	bearerPattern = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]+`)
)

// SanitizeError caps and redacts common secret-bearing fragments from errors
// before they are persisted on a job definition/run, reported, or audited.
func SanitizeError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	msg = bearerPattern.ReplaceAllString(msg, "bearer [redacted]")
	msg = secretPattern.ReplaceAllString(msg, "$1=[redacted]")
	const maxLen = 512
	if len(msg) > maxLen {
		msg = msg[:maxLen] + "…"
	}
	return msg
}
