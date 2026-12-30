package keyvault

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/philipota/minicloud/internal/store"
)

// keyMaterialRef addresses a key's private/symmetric material in the central
// secrets table. Material is sealed by secrets.Service so it never appears in
// metadata rows or logs.
func keyMaterialRef(vaultUID, name, version string) string {
	return "key://" + vaultUID + "/" + name + "@" + version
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
		Key: KeyData{
			Kid:    base + "/keys/" + m.Name + "/" + m.Version,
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
		Kid: keyBaseURL(baseURL) + "/keys/" + m.Name + "/" + m.Version,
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
	meta, err := r.st.GetKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapKeyNotFound(err)
	}
	return keyBundleFromMeta(baseURL, meta), nil
}

// PutKeyVersion generates a new key version, seals its material in the central
// secrets table and persists its metadata atomically. Symmetric oct keys are
// generated in-process; RSA/EC keys are refused explicitly in v1 (no silent
// success for unsupported key types).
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

	var material []byte
	switch kty {
	case "oct":
		nbytes := keySize / 8
		if nbytes != 16 && nbytes != 24 && nbytes != 32 {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "key_size is invalid")
		}
		material = make([]byte, nbytes)
		if _, err := rand.Read(material); err != nil {
			return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "key generation failed")
		}
	default:
		// RSA/EC key material is not implemented in v1; refuse explicitly rather
		// than returning a key that silently cannot sign or verify.
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "the requested key type is not supported")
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
		if err := r.sec.Delete(ctx, tenantUID, keyMaterialRef(vaultUID, name, meta.Version)); err != nil {
			return nil, mapKeyBackendError(err)
		}
		if err := r.st.DeleteKeyVaultKeyVersion(ctx, tenantUID, vaultUID, name, version); err != nil {
			return nil, mapKeyBackendError(err)
		}
	}
	now := r.nowUnix()
	out := keyBundleFromMeta(baseURL, meta)
	out.RecoveryID = keyBaseURL(baseURL) + "/deletedkeys/" + name + "/" + meta.Version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

func (r *DBRepository) deleteKeyValues(ctx context.Context, tenantUID, vaultUID, name string) error {
	rows, err := r.st.ListKeyVaultKeyVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.sec.Delete(ctx, tenantUID, keyMaterialRef(vaultUID, name, row.Version)); err != nil {
			return err
		}
	}
	return nil
}

// DeleteVaultKeys removes all key metadata and key material for a vault.
func (r *DBRepository) DeleteVaultKeys(ctx context.Context, tenantUID, vaultUID string) error {
	if err := r.st.DeleteKeyVaultKeysForVault(ctx, tenantUID, vaultUID); err != nil {
		return err
	}
	prefix := "key://" + vaultUID + "/"
	rows, err := r.st.ListSecrets(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.TenantUID == tenantUID && strings.HasPrefix(row.Ref, prefix) {
			_ = r.sec.Delete(ctx, tenantUID, row.Ref)
		}
	}
	return nil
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
		ID:          keyBaseURL(baseURL) + "/certificates/" + m.Name + "/" + m.Version,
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
		ID: keyBaseURL(baseURL) + "/certificates/" + m.Name + "/" + m.Version,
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
	meta, err := r.st.GetKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapCertNotFound(err)
	}
	if err := r.st.DeleteKeyVaultCertificateVersion(ctx, tenantUID, vaultUID, name, version); err != nil {
		return nil, mapCertificateBackendError(err)
	}
	now := r.nowUnix()
	out := certificateBundleFromMeta(baseURL, meta, false)
	out.RecoveryID = keyBaseURL(baseURL) + "/deletedcertificates/" + name + "/" + meta.Version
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

// NewKeyBackend returns a KeyBackend bound to a tenant+vault that reads key
// material persisted by the repository.
func (r *DBRepository) NewKeyBackend(tenantUID, vaultUID string) *RepositoryKeyBackend {
	return &RepositoryKeyBackend{repo: r, tenantUID: tenantUID, vaultUID: vaultUID}
}

func (b *RepositoryKeyBackend) material(ctx context.Context, ref KeyRef) ([]byte, error) {
	if b == nil || b.repo == nil || b.repo.sec == nil {
		return nil, errors.New("key backend unavailable")
	}
	plain, err := b.repo.sec.Reveal(ctx, b.tenantUID, keyMaterialRef(b.vaultUID, ref.Name, ref.Version))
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
