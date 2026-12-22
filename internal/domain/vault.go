package domain

import "time"

type VaultSet struct {
	UID            string    `json:"uid"`
	TenantUID      string    `json:"tenantUid,omitempty"`
	Name           string    `json:"name"`
	EntryCount     int       `json:"entryCount"`
	KeyVersion     int       `json:"keyVersion"`
	KeyFingerprint string    `json:"keyFingerprint"`
	Version        int       `json:"version"`
	ETag           string    `json:"etag,omitempty"`
	Ciphertext     []byte    `json:"-"`
	Nonce          []byte    `json:"-"`
	CreatedBy      string    `json:"createdBy,omitempty"`
	UpdatedBy      string    `json:"updatedBy,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type VaultSetWithEntries struct {
	VaultSet
	Entries map[string]string `json:"entries"`
}

type VaultSetVersion struct {
	UID            string    `json:"uid"`
	SetUID         string    `json:"setUid"`
	TenantUID      string    `json:"-"`
	Version        int       `json:"version"`
	Reason         string    `json:"reason"`
	Name           string    `json:"name"`
	KeyVersion     int       `json:"keyVersion"`
	KeyFingerprint string    `json:"keyFingerprint"`
	EntryCount     int       `json:"entryCount"`
	Ciphertext     []byte    `json:"-"`
	Nonce          []byte    `json:"-"`
	CreatedBy      string    `json:"createdBy,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}
