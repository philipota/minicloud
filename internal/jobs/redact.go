package jobs

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	// authorizationPattern aggressively removes the value of Authorization
	// headers/fields (including prefixed/suffixed keys such as
	// authorization_header), including scheme-prefixed credentials such as
	// "Authorization: Basic <token>". Optional quotes around the key/value
	// cover JSON error bodies such as {"authorization":"Basic ..."}.
	authorizationPattern = regexp.MustCompile(`(?i)("?[A-Za-z0-9_-]*authorization[A-Za-z0-9_-]*"?)(\s*[:=]\s*|\s+)("[^"]*"|'[^']*'|[^\r\n,;}]+)`)
	// secretPattern matches common credential keywords with arbitrary
	// snake/kebab/case prefixes or suffixes (access_token, GITHUB_TOKEN,
	// client_secret, x-api-key, ...), explicit ":"/"=" separators, optional
	// JSON quotes around keys/values, and whitespace-separated values
	// including short copulas ("password is ...").
	secretPattern = regexp.MustCompile(`(?i)("?[A-Za-z0-9_-]*(?:token|secret|password|passwd|pwd|api[_-]?key|private[_-]?key|credential)[A-Za-z0-9_-]*"?)(\s*[:=]\s*|\s+(?:(?:is|are|was|were|be|equals|as|to)\s+)?)("[^"]*"|'[^']*'|[^\s,;}]+)`)
	bearerPattern = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._~+/=-]+`)
)

// SanitizeError caps and redacts common secret-bearing fragments from errors
// before they are persisted on a job definition/run, reported, or audited.
func SanitizeError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	msg = bearerPattern.ReplaceAllString(msg, "bearer=[redacted]")
	msg = redactPattern(msg, authorizationPattern)
	msg = redactPattern(msg, secretPattern)
	const maxLen = 512
	if len(msg) > maxLen {
		cut := maxLen
		for cut > 0 && !utf8.RuneStart(msg[cut]) {
			cut--
		}
		msg = msg[:cut] + "…"
	}
	return msg
}

func redactPattern(msg string, pattern *regexp.Regexp) string {
	return pattern.ReplaceAllStringFunc(msg, func(match string) string {
		parts := pattern.FindStringSubmatch(match)
		if len(parts) < 4 {
			return match
		}
		return parts[1] + parts[2] + redactedValue(parts[3])
	})
}

func redactedValue(value string) string {
	switch {
	case strings.HasPrefix(value, `"`):
		return `"[redacted]"`
	case strings.HasPrefix(value, "'"):
		return "'[redacted]'"
	default:
		return "[redacted]"
	}
}
