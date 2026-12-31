package cryptox

import (
	"bytes"
	"encoding/base64"
	"strings"
)

const (
	EnvelopeVersionLegacy = 1
	EnvelopeVersionTink   = 2

	EnvelopeFormatLegacy = "aes-gcm"
	EnvelopeFormatTink   = "tink"

	LegacyPrefix = "mc-enc:v1:"
	TinkPrefix   = "mc-enc:v2:"
)

// Envelope is the versioned persisted ciphertext container. Version 1 carries
// a legacy AES-GCM nonce and ciphertext (read-only compatibility); version 2
// carries a Tink ciphertext and the logical key set ID.
type Envelope struct {
	Version    int    `json:"version"`
	Format     string `json:"format"`
	KeyID      string `json:"keyId"`
	Nonce      []byte `json:"nonce,omitempty"`
	Ciphertext []byte `json:"ciphertext"`
}

// NewLegacyEnvelope builds a v1 envelope from an existing AES-GCM row.
func NewLegacyEnvelope(keyID string, nonce, ciphertext []byte) Envelope {
	return Envelope{
		Version: EnvelopeVersionLegacy, Format: EnvelopeFormatLegacy, KeyID: keyID,
		Nonce: append([]byte(nil), nonce...), Ciphertext: append([]byte(nil), ciphertext...),
	}
}

func validEnvelopeKeyID(keyID string) bool {
	if keyID == "" || len(keyID) > 256 {
		return false
	}
	for _, r := range keyID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == '/' || r == ':' {
			continue
		}
		return false
	}
	return !strings.Contains(keyID, "::")
}

// String returns the stable textual representation persisted by callers.
func (e Envelope) String() string {
	switch e.Version {
	case EnvelopeVersionTink:
		if e.Format != EnvelopeFormatTink {
			return ""
		}
		return TinkPrefix + e.KeyID + ":" + base64.RawURLEncoding.EncodeToString(e.Ciphertext)
	case EnvelopeVersionLegacy:
		if e.Format != EnvelopeFormatLegacy {
			return ""
		}
		return LegacyPrefix + e.KeyID + ":" + base64.RawURLEncoding.EncodeToString(e.Nonce) + ":" + base64.RawURLEncoding.EncodeToString(e.Ciphertext)
	default:
		return ""
	}
}

// MarshalBinary implements the stable envelope serialization.
func (e Envelope) MarshalBinary() ([]byte, error) {
	text := e.String()
	if text == "" {
		return nil, ErrInvalidEnvelope
	}
	return []byte(text), nil
}

// ParseEnvelope parses both legacy v1 and Tink v2 envelopes. It rejects
// malformed or unsupported envelopes without echoing their contents.
func ParseEnvelope(raw []byte) (Envelope, error) {
	text := string(bytes.TrimSpace(raw))
	if strings.HasPrefix(text, TinkPrefix) {
		// mc-enc:v2:<keyID>:<ciphertext> — key IDs may themselves contain single
		// colons, so split off the fixed prefix and last separator.
		rest := strings.TrimPrefix(text, TinkPrefix)
		idx := strings.LastIndex(rest, ":")
		if idx <= 0 || idx == len(rest)-1 {
			return Envelope{}, ErrInvalidEnvelope
		}
		keyID := rest[:idx]
		if !validEnvelopeKeyID(keyID) {
			return Envelope{}, ErrInvalidEnvelope
		}
		ct, err := base64.RawURLEncoding.DecodeString(rest[idx+1:])
		if err != nil || len(ct) == 0 {
			return Envelope{}, ErrInvalidEnvelope
		}
		return Envelope{Version: EnvelopeVersionTink, Format: EnvelopeFormatTink, KeyID: keyID, Ciphertext: ct}, nil
	}
	if strings.HasPrefix(text, LegacyPrefix) {
		rest := strings.TrimPrefix(text, LegacyPrefix)
		parts := strings.Split(rest, ":")
		if len(parts) < 3 {
			return Envelope{}, ErrInvalidEnvelope
		}
		keyID := strings.Join(parts[:len(parts)-2], ":")
		if !validEnvelopeKeyID(keyID) {
			return Envelope{}, ErrInvalidEnvelope
		}
		nonce, err := base64.RawURLEncoding.DecodeString(parts[len(parts)-2])
		if err != nil || len(nonce) == 0 {
			return Envelope{}, ErrInvalidEnvelope
		}
		ct, err := base64.RawURLEncoding.DecodeString(parts[len(parts)-1])
		if err != nil || len(ct) == 0 {
			return Envelope{}, ErrInvalidEnvelope
		}
		return Envelope{Version: EnvelopeVersionLegacy, Format: EnvelopeFormatLegacy, KeyID: keyID, Nonce: nonce, Ciphertext: ct}, nil
	}
	return Envelope{}, ErrInvalidEnvelope
}

// IsEnvelope reports whether raw starts with a recognized cryptox prefix.
func IsEnvelope(raw []byte) bool {
	text := strings.TrimSpace(string(raw))
	return strings.HasPrefix(text, TinkPrefix) || strings.HasPrefix(text, LegacyPrefix)
}
