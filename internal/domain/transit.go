package domain

import "time"

type TransitKey struct {
	UID                  string    `json:"uid"`
	TenantUID            string    `json:"-"`
	Name                 string    `json:"name"`
	Type                 string    `json:"type"`
	Derived              bool      `json:"derived"`
	Convergent           bool      `json:"convergent"`
	LatestVersion        int       `json:"latestVersion"`
	MinEncryptionVersion int       `json:"minEncryptionVersion"`
	CreatedBy            string    `json:"createdBy,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

type TransitKeyVersion struct {
	TenantUID      string    `json:"-"`
	KeyUID         string    `json:"-"`
	Version        int       `json:"version"`
	KeyFingerprint string    `json:"keyFingerprint"`
	Ciphertext     []byte    `json:"-"`
	Nonce          []byte    `json:"-"`
	CreatedAt      time.Time `json:"createdAt"`
}

type TransitKeyDetail struct {
	TransitKey
	Versions []TransitKeyVersion `json:"versions"`
}
