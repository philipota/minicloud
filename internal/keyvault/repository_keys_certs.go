package keyvault

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/philipota/minicloud/internal/store"
)

// keyMaterialRef addresses a key's private/symmetric material in the central
// secrets table. Material is sealed by secrets.Service so it never appears in
// metadata rows or logs.
func keyMaterialRef(vaultUID, name, version string) string {
	return "key://" + vaultUID + "/" + name + "@" + version
}

// TransitBackend is the subset of the MiniCloud transit service used by the Key
// Vault data plane for symmetric key operations. Implementations must not log
// or include plaintext, ciphertext or key material in returned errors.
type TransitBackend interface {
	CreateKey(ctx context.Context, tenantUID, name string, keySize int) error
	DeleteKey(ctx context.Context, tenantUID, name string) error
	Encrypt(ctx context.Context, tenantUID, name string, plaintext []byte) ([]byte, error)
	Decrypt(ctx context.Context, tenantUID, name string, ciphertext []byte) ([]byte, error)
}

// transitKeyName derives a deterministic, transit-safe key name for a persisted
// Key Vault key version, so the transit backend can resolve the same material
// across instances and restarts.
func transitKeyName(vaultUID, name, version string) string {
	sum := sha256.Sum256([]byte(vaultUID + "\x00" + name + "\x00" + version))
	return "kvk-" + hex.EncodeToString(sum[:16])
}

func keyBaseURL(baseURL string) string {
	return strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

// versionOf returns the trailing path segment of a key/certificate/secret ID,
// which is the version.
func versionOf(id string) string {
	idx := strings.LastIndex(id, "/")
	if idx < 0 || idx+1 >= len(id) {
		return ""
	}
	return id[idx+1:]
}

func keyBundleFromMeta(baseURL string, m store.KeyVaultKeyVersion) *KeyBundle {
	base := keyBaseURL(baseURL)
	crv := m.PublicCrv
	if crv == "" {
		crv = m.Curve
	}
	return &KeyBundle{
		Name: m.Name,
		Key: KeyData{
			Kid:    base + "/keys/" + url.PathEscape(m.Name) + "/" + m.Version,
			Kty:    m.Kty,
			KeyOps: cloneStringSlice(m.KeyOps),
			N:      m.PublicN,
			E:      m.PublicE,
			Crv:    crv,
			X:      m.PublicX,
			Y:      m.PublicY,
		},
		Attributes: KeyAttributes{
			Enabled:       m.Enabled,
			Created:       m.Created,
			Updated:       m.Updated,
			Nbf:           clonePtr(m.Nbf),
			Exp:           clonePtr(m.Exp),
			RecoveryLevel: "Purgeable",
			Exportable:    m.Exportable,
		},
		Tags: cloneTags(m.Tags),
	}
}

func keyItemFromMeta(baseURL string, m store.KeyVaultKeyVersion) KeyItem {
	return KeyItem{
		Name: m.Name,
		Kid:  keyBaseURL(baseURL) + "/keys/" + url.PathEscape(m.Name) + "/" + m.Version,
		Attributes: KeyAttributes{
			Enabled:       m.Enabled,
			Created:       m.Created,
			Updated:       m.Updated,
			Nbf:           clonePtr(m.Nbf),
			Exp:           clonePtr(m.Exp),
			RecoveryLevel: "Purgeable",
			Exportable:    m.Exportable,
		},
		Tags: cloneTags(m.Tags),
	}
}

func mapKeyNotFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key was not found")
	}
	return err
}

func mapCertNotFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate was not found")
	}
	return err
}

// ListKeys returns metadata for the latest version of every key in a vault.
func (r *DBRepository) ListKeys(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]KeyItem, error) {
	rows, err := r.st.ListKeyVaultKeys(ctx, tenantUID, vaultUID)
	if err != nil {
		return nil, mapKeyBackendError(err)
	}
	items := make([]KeyItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, keyItemFromMeta(baseURL, row))
	}
	return items, nil
}

// ListKeyVersions returns metadata for every version of a key.
func (r *DBRepository) ListKeyVersions(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string) ([]KeyItem, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	rows, err := r.st.ListKeyVaultKeyVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return nil, mapKeyBackendError(err)
	}
	if len(rows) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key was not found")
	}
	items := make([]KeyItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, keyItemFromMeta(baseURL, row))
	}
	return items, nil
}

// GetKeyVersion returns a key version (latest when version is empty).
func (r *DBRepository) GetKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapKeyNotFound(err)
	}
	return keyBundleFromMeta(baseURL, meta), nil
}

// PutKeyVersion generates a new key version and persists its metadata. Symmetric
// oct keys are generated in-process; RSA/EC keys are refused explicitly in v1
// (no silent success for unsupported key types). When a transit backend is
// configured, the symmetric material is owned by transit and no key material is
// sealed in the central secrets table.
func (r *DBRepository) PutKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params KeyCreateParameters) (*KeyBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	kty := normalizeKeyType(params.Kty)
	if kty == "" {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "kty is required")
	}
	if params.KeySize < 0 {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "key_size is invalid")
	}
	keySize := params.KeySize
	if keySize == 0 {
		switch kty {
		case "oct":
			keySize = 256
		case "RSA":
			keySize = 2048
		case "EC":
			keySize = 256
		}
	}
	curve := strings.TrimSpace(params.Crv)
	if curve == "" {
		curve = strings.TrimSpace(params.Curve)
	}
	if kty == "EC" && curve == "" {
		curve = "P-256"
	}
	ops := cloneStringSlice(params.KeyOps)
	if len(ops) == 0 {
		ops = defaultKeyOps(kty)
	}
	enabled := true
	exportable := false
	var nbf, exp *int64
	if err := applyKeyAttributes(&enabled, &exportable, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}

	switch kty {
	case "oct":
		nbytes := keySize / 8
		if nbytes != 16 && nbytes != 24 && nbytes != 32 {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "key_size is invalid")
		}
	default:
		// RSA/EC key material is not implemented in v1; refuse explicitly rather
		// than returning a key that silently cannot sign or verify.
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "the requested key type is not supported")
	}
	if err := r.ensureVaultForWrite(ctx, tenantUID, vaultUID, vaultName, baseURL); err != nil {
		return nil, mapKeyBackendError(err)
	}

	version := randomVersion()
	now := r.nowUnix()
	meta := store.KeyVaultKeyVersion{
		UID:        randomHex(16),
		TenantUID:  tenantUID,
		VaultUID:   vaultUID,
		Name:       name,
		Version:    version,
		Kty:        kty,
		KeySize:    keySize,
		Curve:      curve,
		KeyOps:     ops,
		Enabled:    enabled,
		Exportable: exportable,
		Created:    now,
		Updated:    now,
		Nbf:        nbf,
		Exp:        exp,
		Tags:       cloneTags(params.Tags),
	}

	if r.transit != nil {
		if keySize != 128 && keySize != 256 {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "key_size is not supported by the transit backend")
		}
		if err := r.transit.CreateKey(ctx, tenantUID, transitKeyName(vaultUID, name, version), keySize); err != nil {
			return nil, mapKeyBackendError(err)
		}
		if err := r.st.CreateKeyVaultKeyVersion(ctx, meta); err != nil {
			return nil, mapKeyBackendError(err)
		}
		return keyBundleFromMeta(baseURL, meta), nil
	}

	material := make([]byte, keySize/8)
	if _, err := rand.Read(material); err != nil {
		return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "key generation failed")
	}
	materialSecret, err := r.sec.SealSecret(ctx, tenantUID, vaultUID, keyMaterialRef(vaultUID, name, version), material)
	if err != nil {
		return nil, mapKeyBackendError(err)
	}
	if err := r.st.PutKeyVaultKeyAtomic(ctx, materialSecret, meta); err != nil {
		return nil, mapKeyBackendError(err)
	}
	return keyBundleFromMeta(baseURL, meta), nil
}

// UpdateKeyVersion updates key metadata and attributes.
func (r *DBRepository) UpdateKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params KeyUpdateParameters) (*KeyBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapKeyNotFound(err)
	}
	if cerr := checkIfMatch(params.IfMatch, meta.Version); cerr != nil {
		return nil, cerr
	}
	enabled := meta.Enabled
	exportable := meta.Exportable
	nbf := clonePtr(meta.Nbf)
	exp := clonePtr(meta.Exp)
	if err := applyKeyAttributes(&enabled, &exportable, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	keyOps := meta.KeyOps
	if params.KeyOps != nil {
		keyOps = cloneStringSlice(*params.KeyOps)
	}
	tags := meta.Tags
	if params.Tags != nil {
		tags = cloneTags(*params.Tags)
	}
	updated := r.nowUnix()
	if err := r.st.UpdateKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, meta.Version, keyOps, tags, enabled, exportable, updated, nbf, exp); err != nil {
		return nil, mapKeyNotFound(err)
	}
	meta.KeyOps = keyOps
	meta.Tags = tags
	meta.Enabled = enabled
	meta.Exportable = exportable
	meta.Updated = updated
	meta.Nbf = nbf
	meta.Exp = exp
	return keyBundleFromMeta(baseURL, meta), nil
}

// DeleteKeyVersion deletes a key version, or all versions when version is empty.
func (r *DBRepository) DeleteKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapKeyNotFound(err)
	}
	if version == "" {
		if err := r.deleteKeyValues(ctx, tenantUID, vaultUID, name); err != nil {
			return nil, mapKeyBackendError(err)
		}
		if err := r.st.DeleteKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, ""); err != nil {
			return nil, mapKeyBackendError(err)
		}
	} else {
		if err := r.deleteKeyValue(ctx, tenantUID, vaultUID, name, meta.Version); err != nil {
			return nil, mapKeyBackendError(err)
		}
		if err := r.st.DeleteKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, version); err != nil {
			return nil, mapKeyBackendError(err)
		}
	}
	now := r.nowUnix()
	out := keyBundleFromMeta(baseURL, meta)
	out.RecoveryID = keyBaseURL(baseURL) + "/deletedkeys/" + url.PathEscape(name) + "/" + meta.Version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

func (r *DBRepository) deleteKeyValue(ctx context.Context, tenantUID, vaultUID, name, version string) error {
	if r.transit != nil {
		return r.transit.DeleteKey(ctx, tenantUID, transitKeyName(vaultUID, name, version))
	}
	return r.sec.DeleteDirect(ctx, tenantUID, keyMaterialRef(vaultUID, name, version))
}

func (r *DBRepository) deleteKeyValues(ctx context.Context, tenantUID, vaultUID, name string) error {
	rows, err := r.st.ListKeyVaultKeyVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.deleteKeyValue(ctx, tenantUID, vaultUID, name, row.Version); err != nil {
			return err
		}
	}
	return nil
}

// DeleteVaultKeys removes all key metadata and key material for a vault.
func (r *DBRepository) DeleteVaultKeys(ctx context.Context, tenantUID, vaultUID string) error {
	if r.transit != nil {
		keys, err := r.st.ListKeyVaultKeys(ctx, tenantUID, vaultUID)
		if err != nil {
			return err
		}
		for _, key := range keys {
			versions, err := r.st.ListKeyVaultKeyVersions(ctx, tenantUID, vaultUID, key.Name)
			if err != nil {
				continue
			}
			for _, v := range versions {
				_ = r.transit.DeleteKey(ctx, tenantUID, transitKeyName(vaultUID, key.Name, v.Version))
			}
		}
	} else {
		prefix := "key://" + vaultUID + "/"
		rows, err := r.st.ListSecrets(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.TenantUID == tenantUID && strings.HasPrefix(row.Ref, prefix) {
				_ = r.sec.DeleteDirect(ctx, tenantUID, row.Ref)
			}
		}
	}
	return r.st.DeleteKeyVaultKeysForVault(ctx, tenantUID, vaultUID)
}

// ---------------------------------------------------------------------------
// Certificates

func certificateBundleFromMeta(baseURL string, m store.KeyVaultCertificateVersion, includeCer bool) *CertificateBundle {
	var policy *CertificatePolicy
	if len(m.Policy) > 0 {
		var p CertificatePolicy
		if err := json.Unmarshal(m.Policy, &p); err == nil {
			policy = &p
		}
	}
	b := &CertificateBundle{
		ID:          keyBaseURL(baseURL) + "/certificates/" + url.PathEscape(m.Name) + "/" + m.Version,
		Name:        m.Name,
		Kid:         m.Kid,
		Sid:         m.Sid,
		ContentType: m.ContentType,
		Attributes: CertificateAttributes{
			Enabled:       m.Enabled,
			Created:       m.Created,
			Updated:       m.Updated,
			Nbf:           clonePtr(m.Nbf),
			Exp:           clonePtr(m.Exp),
			RecoveryLevel: "Purgeable",
		},
		Tags:   cloneTags(m.Tags),
		Policy: policy,
	}
	if includeCer && len(m.Cer) > 0 {
		b.Cer = base64.StdEncoding.EncodeToString(m.Cer)
	}
	return b
}

func certificateItemFromMeta(baseURL string, m store.KeyVaultCertificateVersion) CertificateItem {
	return CertificateItem{
		Name: m.Name,
		ID:   keyBaseURL(baseURL) + "/certificates/" + url.PathEscape(m.Name) + "/" + m.Version,
		Attributes: CertificateAttributes{
			Enabled:       m.Enabled,
			Created:       m.Created,
			Updated:       m.Updated,
			Nbf:           clonePtr(m.Nbf),
			Exp:           clonePtr(m.Exp),
			RecoveryLevel: "Purgeable",
		},
		Tags: cloneTags(m.Tags),
	}
}

func (r *DBRepository) issueCertificate(ctx context.Context, name, vaultURL string, params CertificateCreateParameters) (CertificateMaterial, error) {
	backend := r.certBackend
	if backend == nil {
		backend = NewDefaultCertificateBackend()
	}
	if value := strings.TrimSpace(params.Value); value != "" {
		data, derr := decodeCertificateBase64(value)
		if derr != nil {
			return CertificateMaterial{}, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "certificate value must be base64 encoded")
		}
		return backend.ImportCertificate(ctx, CertificateImportRequest{
			Name:        name,
			Data:        data,
			Password:    params.Password,
			ContentType: params.ContentType,
			Policy:      cloneCertificatePolicy(params.Policy),
			VaultURL:    vaultURL,
		})
	}
	if params.Policy == nil {
		return CertificateMaterial{}, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "policy or certificate value is required")
	}
	return backend.IssueCertificate(ctx, CertificateIssueRequest{
		Name:     name,
		Policy:   *cloneCertificatePolicy(params.Policy),
		VaultURL: vaultURL,
	})
}

// ListCertificates returns metadata for the latest version of every certificate.
func (r *DBRepository) ListCertificates(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]CertificateItem, error) {
	rows, err := r.st.ListKeyVaultCertificates(ctx, tenantUID, vaultUID)
	if err != nil {
		return nil, mapCertificateBackendError(err)
	}
	items := make([]CertificateItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, certificateItemFromMeta(baseURL, row))
	}
	return items, nil
}

// ListCertificateVersions returns metadata for every version of a certificate.
func (r *DBRepository) ListCertificateVersions(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string) ([]CertificateItem, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	rows, err := r.st.ListKeyVaultCertificateVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return nil, mapCertificateBackendError(err)
	}
	if len(rows) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate was not found")
	}
	items := make([]CertificateItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, certificateItemFromMeta(baseURL, row))
	}
	return items, nil
}

// GetCertificateVersion returns a certificate version (latest when version is
// empty). The bundle contains only the public certificate.
func (r *DBRepository) GetCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapCertNotFound(err)
	}
	return certificateBundleFromMeta(baseURL, meta, true), nil
}

// PutCertificateVersion issues or imports a new certificate version and persists
// only its public material and metadata.
func (r *DBRepository) PutCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params CertificateCreateParameters) (*CertificateBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	enabled := true
	var nbf, exp *int64
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	material, err := r.issueCertificate(ctx, name, keyBaseURL(baseURL), params)
	if err != nil {
		return nil, mapCertificateBackendError(err)
	}
	if len(material.CertificateDER) == 0 || len(material.CertificateDER) > maxCertificate {
		return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "certificate operation failed")
	}
	parsed, perr := x509.ParseCertificate(material.CertificateDER)
	if perr != nil {
		return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "certificate operation failed")
	}
	notBefore := material.NotBefore
	if notBefore.IsZero() {
		notBefore = parsed.NotBefore
	}
	notAfter := material.NotAfter
	if notAfter.IsZero() {
		notAfter = parsed.NotAfter
	}
	if nbf == nil && !notBefore.IsZero() {
		v := notBefore.UTC().Unix()
		nbf = &v
	}
	if exp == nil && !notAfter.IsZero() {
		v := notAfter.UTC().Unix()
		exp = &v
	}
	if werr := validateWindow(nbf, exp); werr != nil {
		return nil, werr
	}
	contentType := strings.TrimSpace(params.ContentType)
	if contentType == "" && params.Policy != nil && params.Policy.SecretProperties != nil {
		contentType = strings.TrimSpace(params.Policy.SecretProperties.ContentType)
	}
	if contentType == "" {
		contentType = "application/x-x509-ca-cert"
	}
	if err := r.ensureVaultForWrite(ctx, tenantUID, vaultUID, vaultName, baseURL); err != nil {
		return nil, mapCertificateBackendError(err)
	}
	version := randomVersion()
	now := r.nowUnix()
	var policyJSON []byte
	if params.Policy != nil {
		policyJSON, _ = json.Marshal(cloneCertificatePolicy(params.Policy))
	}
	meta := store.KeyVaultCertificateVersion{
		UID:         randomHex(16),
		TenantUID:   tenantUID,
		VaultUID:    vaultUID,
		Name:        name,
		Version:     version,
		Cer:         append([]byte(nil), parsed.Raw...),
		ContentType: contentType,
		Kid:         material.KeyID,
		Sid:         material.SecretID,
		Enabled:     enabled,
		Created:     now,
		Updated:     now,
		Nbf:         nbf,
		Exp:         exp,
		Tags:        cloneTags(params.Tags),
		Policy:      policyJSON,
	}
	if err := r.st.CreateKeyVaultCertificateVersion(ctx, meta); err != nil {
		return nil, mapCertificateBackendError(err)
	}
	return certificateBundleFromMeta(baseURL, meta, true), nil
}

// UpdateCertificateVersion updates certificate metadata and attributes.
func (r *DBRepository) UpdateCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params CertificateUpdateParameters) (*CertificateBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapCertNotFound(err)
	}
	if cerr := checkIfMatch(params.IfMatch, meta.Version); cerr != nil {
		return nil, cerr
	}
	enabled := meta.Enabled
	nbf := clonePtr(meta.Nbf)
	exp := clonePtr(meta.Exp)
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	tags := meta.Tags
	if params.Tags != nil {
		tags = cloneTags(*params.Tags)
	}
	updated := r.nowUnix()
	if err := r.st.UpdateKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, meta.Version, tags, enabled, updated, nbf, exp); err != nil {
		return nil, mapCertNotFound(err)
	}
	meta.Tags = tags
	meta.Enabled = enabled
	meta.Updated = updated
	meta.Nbf = nbf
	meta.Exp = exp
	return certificateBundleFromMeta(baseURL, meta, true), nil
}

// DeleteCertificateVersion deletes a certificate version, or all versions when
// version is empty.
func (r *DBRepository) DeleteCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error) {
	if err := validateName(name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapCertNotFound(err)
	}
	if err := r.st.DeleteKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, version); err != nil {
		return nil, mapCertificateBackendError(err)
	}
	now := r.nowUnix()
	out := certificateBundleFromMeta(baseURL, meta, false)
	out.RecoveryID = keyBaseURL(baseURL) + "/deletedcertificates/" + url.PathEscape(name) + "/" + meta.Version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

// DeleteVaultCertificates removes all certificate metadata for a vault.
func (r *DBRepository) DeleteVaultCertificates(ctx context.Context, tenantUID, vaultUID string) error {
	return r.st.DeleteKeyVaultCertificatesForVault(ctx, tenantUID, vaultUID)
}

// ---------------------------------------------------------------------------
// Repository-backed key backend

// RepositoryKeyBackend implements KeyBackend by reading sealed key material from
// the canonical repository. Key creation is performed by PutKeyVersion (which
// seals the material); this backend only serves key operations on persisted
// keys. Symmetric operations use AES-GCM in-process; RSA/EC sign/verify are
// refused explicitly.
type RepositoryKeyBackend struct {
	repo      *DBRepository
	tenantUID string
	vaultUID  string
}

// NewKeyBackend returns a KeyBackend bound to a tenant+vault that performs key
// operations on persisted keys. When a transit backend is configured it
// delegates symmetric/wrap operations to transit; otherwise it reads sealed key
// material from the canonical repository and uses AES-GCM in-process.
func (r *DBRepository) NewKeyBackend(tenantUID, vaultUID string) KeyBackend {
	if r.transit != nil {
		return &TransitKeyBackend{transit: r.transit, st: r.st, tenantUID: tenantUID, vaultUID: vaultUID}
	}
	return &RepositoryKeyBackend{repo: r, tenantUID: tenantUID, vaultUID: vaultUID}
}

func (b *RepositoryKeyBackend) material(ctx context.Context, ref KeyRef) ([]byte, error) {
	if b == nil || b.repo == nil || b.repo.sec == nil {
		return nil, errors.New("key backend unavailable")
	}
	plain, err := b.repo.sec.RevealDirect(ctx, b.tenantUID, keyMaterialRef(b.vaultUID, ref.Name, ref.Version))
	if err != nil {
		return nil, errors.New("key material not found")
	}
	return plain, nil
}

func (b *RepositoryKeyBackend) CreateKey(context.Context, KeyCreateRequest) (KeyPublicMaterial, error) {
	return KeyPublicMaterial{}, ErrUnsupportedAlgorithm
}

func (b *RepositoryKeyBackend) Encrypt(ctx context.Context, ref KeyRef, alg string, plaintext []byte) ([]byte, error) {
	material, err := b.material(ctx, ref)
	if err != nil {
		return nil, err
	}
	return sealAESGCM(material, alg, plaintext)
}

func (b *RepositoryKeyBackend) Decrypt(ctx context.Context, ref KeyRef, alg string, ciphertext []byte) ([]byte, error) {
	material, err := b.material(ctx, ref)
	if err != nil {
		return nil, err
	}
	return openAESGCM(material, alg, ciphertext)
}

func (b *RepositoryKeyBackend) Sign(context.Context, KeyRef, string, []byte) ([]byte, error) {
	return nil, ErrUnsupportedAlgorithm
}

func (b *RepositoryKeyBackend) Verify(context.Context, KeyRef, string, []byte, []byte) (bool, error) {
	return false, ErrUnsupportedAlgorithm
}

func (b *RepositoryKeyBackend) WrapKey(ctx context.Context, ref KeyRef, alg string, keyMaterial []byte) ([]byte, error) {
	material, err := b.material(ctx, ref)
	if err != nil {
		return nil, err
	}
	return sealAESGCM(material, alg, keyMaterial)
}

func (b *RepositoryKeyBackend) UnwrapKey(ctx context.Context, ref KeyRef, alg string, wrapped []byte) ([]byte, error) {
	material, err := b.material(ctx, ref)
	if err != nil {
		return nil, err
	}
	return openAESGCM(material, alg, wrapped)
}

// TransitKeyBackend implements KeyBackend by delegating symmetric key
// operations (encrypt/decrypt/wrapKey/unwrapKey) to the configured transit
// backend. Key material is owned by transit; RSA/EC sign/verify are refused
// explicitly. The requested algorithm is validated against the persisted key
// size (AES-128/256 GCM only) so a mismatched or unsupported algorithm fails
// explicitly instead of silently running the transit key's own cipher.
type TransitKeyBackend struct {
	transit   TransitBackend
	st        *store.Store
	tenantUID string
	vaultUID  string
}

func (b *TransitKeyBackend) name(ref KeyRef) string {
	return transitKeyName(b.vaultUID, ref.Name, ref.Version)
}

func (b *TransitKeyBackend) CreateKey(context.Context, KeyCreateRequest) (KeyPublicMaterial, error) {
	return KeyPublicMaterial{}, ErrUnsupportedAlgorithm
}

// transitAlgKeySize returns the key size (in bits) a symmetric Key Vault
// algorithm maps to, and whether the transit backend supports it. Transit owns
// AES-128-GCM and AES-256-GCM keys only (mirroring the PutKeyVersion transit
// path); AES-192-GCM and every non-GCM algorithm are unsupported.
func transitAlgKeySize(alg string) (int, bool) {
	switch strings.ToUpper(strings.TrimSpace(alg)) {
	case "A128GCM":
		return 128, true
	case "A256GCM":
		return 256, true
	default:
		return 0, false
	}
}

// validateAlg confirms the requested algorithm matches the persisted key size.
// It returns ErrUnsupportedAlgorithm for an unsupported algorithm and
// ErrBadParameter when the algorithm's key size does not match the key.
func (b *TransitKeyBackend) validateAlg(ctx context.Context, ref KeyRef, alg string) error {
	size, ok := transitAlgKeySize(alg)
	if !ok {
		return ErrUnsupportedAlgorithm
	}
	if b == nil || b.st == nil {
		return errors.New("key backend unavailable")
	}
	meta, err := b.st.GetKeyVaultKeyVersion(ctx, b.tenantUID, b.vaultUID, ref.Name, ref.Version)
	if err != nil {
		return errors.New("key material not found")
	}
	if meta.KeySize != size {
		return ErrBadParameter
	}
	return nil
}

func (b *TransitKeyBackend) Encrypt(ctx context.Context, ref KeyRef, alg string, plaintext []byte) ([]byte, error) {
	if b == nil || b.transit == nil {
		return nil, errors.New("key backend unavailable")
	}
	if err := b.validateAlg(ctx, ref, alg); err != nil {
		return nil, err
	}
	return b.transit.Encrypt(ctx, b.tenantUID, b.name(ref), plaintext)
}

func (b *TransitKeyBackend) Decrypt(ctx context.Context, ref KeyRef, alg string, ciphertext []byte) ([]byte, error) {
	if b == nil || b.transit == nil {
		return nil, errors.New("key backend unavailable")
	}
	if err := b.validateAlg(ctx, ref, alg); err != nil {
		return nil, err
	}
	return b.transit.Decrypt(ctx, b.tenantUID, b.name(ref), ciphertext)
}

func (b *TransitKeyBackend) Sign(context.Context, KeyRef, string, []byte) ([]byte, error) {
	return nil, ErrUnsupportedAlgorithm
}

func (b *TransitKeyBackend) Verify(context.Context, KeyRef, string, []byte, []byte) (bool, error) {
	return false, ErrUnsupportedAlgorithm
}

func (b *TransitKeyBackend) WrapKey(ctx context.Context, ref KeyRef, alg string, keyMaterial []byte) ([]byte, error) {
	if b == nil || b.transit == nil {
		return nil, errors.New("key backend unavailable")
	}
	if err := b.validateAlg(ctx, ref, alg); err != nil {
		return nil, err
	}
	return b.transit.Encrypt(ctx, b.tenantUID, b.name(ref), keyMaterial)
}

func (b *TransitKeyBackend) UnwrapKey(ctx context.Context, ref KeyRef, alg string, wrapped []byte) ([]byte, error) {
	if b == nil || b.transit == nil {
		return nil, errors.New("key backend unavailable")
	}
	if err := b.validateAlg(ctx, ref, alg); err != nil {
		return nil, err
	}
	return b.transit.Decrypt(ctx, b.tenantUID, b.name(ref), wrapped)
}
