package configcrypt

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"filippo.io/age"
)

const (
	MetadataKey = "_minicloud_config"
	FormatName  = "minicloud-config"
	FormatVer   = 1
	CipherName  = "aes-256-gcm"
	markerStart = "ENC[MC1,"
	markerEnd   = "]"
	headerLine  = "# minicloud-config: "
)

type metadata struct {
	Format  string `json:"format"`
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	Cipher  string `json:"cipher"`
	Key     string `json:"key"`
}

var (
	dotenvAssign = regexp.MustCompile(`^(\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*)(.*)$`)
	yamlKV       = regexp.MustCompile(`^(\s*(?:-\s+)?([A-Za-z0-9_.-]+)\s*:\s*)(.*)$`)
	yamlListItem = regexp.MustCompile(`^(\s*-\s+)(.+)$`)
)

func encryptDataKey(passphrase string) (string, error) {
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return "", err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	var sealed bytes.Buffer
	w, err := age.Encrypt(&sealed, recipient)
	if err != nil {
		return "", err
	}
	if _, err := w.Write(key); err != nil {
		_ = w.Close()
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	clear(key)
	return base64.RawStdEncoding.EncodeToString(sealed.Bytes()), nil
}

func decryptDataKey(passphrase, encoded string) ([]byte, error) {
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("clé de configuration invalide")
	}
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	decrypted, err := age.Decrypt(bytes.NewReader(raw), identity)
	if err != nil {
		return nil, errors.New("mot de passe de configuration invalide")
	}
	key, err := io.ReadAll(io.LimitReader(decrypted, 64))
	if err != nil || len(key) != 32 {
		return nil, errors.New("clé de configuration invalide")
	}
	return key, nil
}

func fieldAAD(pathValue string) []byte {
	return []byte("minicloud-config:v1|" + pathValue)
}

func sealField(key []byte, plaintext []byte, pathValue string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := append(nonce, gcm.Seal(nil, nonce, plaintext, fieldAAD(pathValue))...)
	return markerStart + base64.RawStdEncoding.EncodeToString(sealed) + markerEnd, nil
}

func openField(key []byte, marker, pathValue string) ([]byte, error) {
	if !strings.HasPrefix(marker, markerStart) || !strings.HasSuffix(marker, markerEnd) {
		return nil, fmt.Errorf("valeur chiffrée invalide pour %s", pathValue)
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(marker, markerStart), markerEnd))
	if err != nil {
		return nil, fmt.Errorf("valeur chiffrée invalide pour %s", pathValue)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return nil, fmt.Errorf("valeur chiffrée invalide pour %s", pathValue)
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], fieldAAD(pathValue))
	if err != nil {
		return nil, fmt.Errorf("authentification échouée pour %s", pathValue)
	}
	return plain, nil
}

func isMarker(s string) bool {
	return strings.HasPrefix(s, markerStart) && strings.HasSuffix(s, markerEnd)
}

func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

func encryptJSONValue(value any, key []byte, pathValue string) (any, int, error) {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		fields := 0
		for k, child := range v {
			enc, n, err := encryptJSONValue(child, key, pathValue+"/"+escapePointer(k))
			if err != nil {
				return nil, 0, err
			}
			out[k] = enc
			fields += n
		}
		return out, fields, nil
	case []any:
		out := make([]any, len(v))
		fields := 0
		for i, child := range v {
			enc, n, err := encryptJSONValue(child, key, fmt.Sprintf("%s/%d", pathValue, i))
			if err != nil {
				return nil, 0, err
			}
			out[i] = enc
			fields += n
		}
		return out, fields, nil
	case nil:
		return nil, 0, nil
	default:
		payload, err := json.Marshal(v)
		if err != nil {
			return nil, 0, err
		}
		marker, err := sealField(key, payload, pathValue)
		if err != nil {
			return nil, 0, err
		}
		return marker, 1, nil
	}
}

func decryptJSONValue(value any, key []byte, pathValue string) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, child := range v {
			dec, err := decryptJSONValue(child, key, pathValue+"/"+escapePointer(k))
			if err != nil {
				return nil, err
			}
			out[k] = dec
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			dec, err := decryptJSONValue(child, key, fmt.Sprintf("%s/%d", pathValue, i))
			if err != nil {
				return nil, err
			}
			out[i] = dec
		}
		return out, nil
	case nil:
		return nil, nil
	case string:
		if !isMarker(v) {
			return nil, fmt.Errorf("valeur non chiffrée à %s", pathValue)
		}
		plain, err := openField(key, v, pathValue)
		if err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(plain))
		decoder.UseNumber()
		var out any
		if err := decoder.Decode(&out); err != nil {
			return nil, err
		}
		return out, nil
	default:
		return nil, fmt.Errorf("valeur non chiffrée à %s", pathValue)
	}
}

func metadataEnvelope(passphrase, kind string) (metadata, error) {
	key, err := encryptDataKey(passphrase)
	if err != nil {
		return metadata{}, err
	}
	return metadata{Format: FormatName, Kind: kind, Version: FormatVer, Cipher: CipherName, Key: key}, nil
}

func validateMetadata(meta metadata) error {
	if meta.Format != FormatName || meta.Version != FormatVer || meta.Cipher != CipherName || meta.Key == "" {
		return errors.New("métadonnées de configuration invalides")
	}
	return nil
}

func encodeMetaLine(meta metadata) (string, error) {
	raw, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	return headerLine + base64.RawStdEncoding.EncodeToString(raw), nil
}

func decodeMetaLine(line string) (metadata, bool, error) {
	if !strings.HasPrefix(line, headerLine) {
		return metadata{}, false, nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(line, headerLine)))
	if err != nil {
		return metadata{}, true, errors.New("en-tête de configuration invalide")
	}
	var meta metadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return metadata{}, true, errors.New("en-tête de configuration invalide")
	}
	if err := validateMetadata(meta); err != nil {
		return metadata{}, true, err
	}
	return meta, true, nil
}

func encryptJSON(data []byte, passphrase string) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil || doc == nil {
		return nil, errors.New("objet JSON requis")
	}
	if _, exists := doc[MetadataKey]; exists {
		return nil, errors.New("configuration déjà chiffrée")
	}
	meta, err := metadataEnvelope(passphrase, "json")
	if err != nil {
		return nil, err
	}
	key, err := decryptDataKey(passphrase, meta.Key)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	encrypted, _, err := encryptJSONValue(doc, key, "")
	if err != nil {
		return nil, err
	}
	root := encrypted.(map[string]any)
	root[MetadataKey] = meta
	raw, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func decryptJSON(data []byte, passphrase string) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil || doc == nil {
		return nil, errors.New("objet JSON requis")
	}
	metaRaw, ok := doc[MetadataKey]
	if !ok {
		return nil, errors.New("métadonnées de configuration absentes")
	}
	rawMeta, err := json.Marshal(metaRaw)
	if err != nil {
		return nil, err
	}
	var meta metadata
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return nil, errors.New("métadonnées de configuration invalides")
	}
	if err := validateMetadata(meta); err != nil {
		return nil, err
	}
	delete(doc, MetadataKey)
	key, err := decryptDataKey(passphrase, meta.Key)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	decrypted, err := decryptJSONValue(doc, key, "")
	if err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(decrypted, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func splitLines(data []byte) ([]string, bool) {
	s := string(data)
	if strings.HasSuffix(s, "\n") {
		return strings.Split(strings.TrimSuffix(s, "\n"), "\n"), true
	}
	return strings.Split(s, "\n"), false
}

func joinLines(lines []string, trailingNewline bool) []byte {
	out := strings.Join(lines, "\n")
	if trailingNewline {
		out += "\n"
	}
	return []byte(out)
}

func encryptDotenv(data []byte, passphrase string) ([]byte, error) {
	meta, err := metadataEnvelope(passphrase, "dotenv")
	if err != nil {
		return nil, err
	}
	header, err := encodeMetaLine(meta)
	if err != nil {
		return nil, err
	}
	key, err := decryptDataKey(passphrase, meta.Key)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	lines, trailing := splitLines(data)
	out := []string{header}
	for _, line := range lines {
		if strings.HasPrefix(line, headerLine) {
			return nil, errors.New("configuration déjà chiffrée")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		match := dotenvAssign.FindStringSubmatch(line)
		if match == nil {
			return nil, fmt.Errorf("ligne dotenv non supportée: %s", line)
		}
		marker, err := sealField(key, []byte(match[3]), "dotenv:"+match[2])
		if err != nil {
			return nil, err
		}
		out = append(out, match[1]+marker)
	}
	return joinLines(out, trailing), nil
}

func decryptDotenv(data []byte, passphrase string) ([]byte, error) {
	lines, trailing := splitLines(data)
	var meta metadata
	foundHeader := false
	body := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, headerLine) {
			if foundHeader {
				return nil, errors.New("en-tête de configuration dupliqué")
			}
			parsed, ok, err := decodeMetaLine(line)
			if err != nil || !ok {
				return nil, errors.New("en-tête de configuration invalide")
			}
			meta = parsed
			foundHeader = true
			continue
		}
		body = append(body, line)
	}
	if !foundHeader {
		return nil, errors.New("en-tête de configuration absent")
	}
	key, err := decryptDataKey(passphrase, meta.Key)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	out := make([]string, 0, len(body))
	for _, line := range body {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		match := dotenvAssign.FindStringSubmatch(line)
		if match == nil {
			return nil, fmt.Errorf("ligne dotenv non supportée: %s", line)
		}
		if !isMarker(match[3]) {
			return nil, fmt.Errorf("valeur non chiffrée pour %s", match[2])
		}
		plain, err := openField(key, match[3], "dotenv:"+match[2])
		if err != nil {
			return nil, err
		}
		out = append(out, match[1]+string(plain))
	}
	return joinLines(out, trailing), nil
}

func yamlValueSupported(value string) bool {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, ">") ||
		strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") ||
		strings.HasPrefix(trimmed, "&") || strings.HasPrefix(trimmed, "*") ||
		strings.HasPrefix(trimmed, "!") {
		return false
	}
	return true
}

func encryptYAML(data []byte, passphrase string) ([]byte, error) {
	meta, err := metadataEnvelope(passphrase, "yaml")
	if err != nil {
		return nil, err
	}
	header, err := encodeMetaLine(meta)
	if err != nil {
		return nil, err
	}
	key, err := decryptDataKey(passphrase, meta.Key)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	lines, trailing := splitLines(data)
	out := []string{header}
	for _, line := range lines {
		if strings.HasPrefix(line, headerLine) {
			return nil, errors.New("configuration déjà chiffrée")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			out = append(out, line)
			continue
		}
		if match := yamlKV.FindStringSubmatch(line); match != nil {
			value := match[3]
			if strings.TrimSpace(value) == "" {
				out = append(out, line)
				continue
			}
			if !yamlValueSupported(value) {
				return nil, fmt.Errorf("valeur YAML non supportée pour %s", match[2])
			}
			marker, err := sealField(key, []byte(value), "yaml:"+strings.TrimSpace(match[1]))
			if err != nil {
				return nil, err
			}
			out = append(out, match[1]+marker)
			continue
		}
		if match := yamlListItem.FindStringSubmatch(line); match != nil {
			if !yamlValueSupported(match[2]) {
				return nil, errors.New("valeur YAML non supportée")
			}
			marker, err := sealField(key, []byte(match[2]), "yaml:list:"+strings.TrimSpace(match[1]))
			if err != nil {
				return nil, err
			}
			out = append(out, match[1]+marker)
			continue
		}
		return nil, fmt.Errorf("ligne YAML non supportée: %s", line)
	}
	return joinLines(out, trailing), nil
}

func decryptYAML(data []byte, passphrase string) ([]byte, error) {
	lines, trailing := splitLines(data)
	var meta metadata
	foundHeader := false
	body := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, headerLine) {
			if foundHeader {
				return nil, errors.New("en-tête de configuration dupliqué")
			}
			parsed, ok, err := decodeMetaLine(line)
			if err != nil || !ok {
				return nil, errors.New("en-tête de configuration invalide")
			}
			meta = parsed
			foundHeader = true
			continue
		}
		body = append(body, line)
	}
	if !foundHeader {
		return nil, errors.New("en-tête de configuration absent")
	}
	key, err := decryptDataKey(passphrase, meta.Key)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	out := make([]string, 0, len(body))
	for _, line := range body {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			out = append(out, line)
			continue
		}
		if match := yamlKV.FindStringSubmatch(line); match != nil {
			value := match[3]
			if strings.TrimSpace(value) == "" {
				out = append(out, line)
				continue
			}
			if !isMarker(value) {
				return nil, fmt.Errorf("valeur non chiffrée pour %s", match[2])
			}
			plain, err := openField(key, value, "yaml:"+strings.TrimSpace(match[1]))
			if err != nil {
				return nil, err
			}
			out = append(out, match[1]+string(plain))
			continue
		}
		if match := yamlListItem.FindStringSubmatch(line); match != nil {
			if !isMarker(match[2]) {
				return nil, errors.New("valeur YAML non chiffrée")
			}
			plain, err := openField(key, match[2], "yaml:list:"+strings.TrimSpace(match[1]))
			if err != nil {
				return nil, err
			}
			out = append(out, match[1]+string(plain))
			continue
		}
		return nil, fmt.Errorf("ligne YAML non supportée: %s", line)
	}
	return joinLines(out, trailing), nil
}

func detectPlainFormat(data []byte) (string, error) {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "{") {
		return "json", nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || t == "---" || t == "..." {
			continue
		}
		if dotenvAssign.MatchString(line) {
			return "dotenv", nil
		}
		if yamlKV.MatchString(line) || yamlListItem.MatchString(line) {
			return "yaml", nil
		}
		return "", fmt.Errorf("format de configuration non détecté: %s", line)
	}
	return "", errors.New("configuration vide")
}

func detectEncryptedFormat(data []byte) (string, error) {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "{") {
		return "json", nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, headerLine) {
			meta, ok, err := decodeMetaLine(line)
			if err != nil || !ok {
				return "", errors.New("en-tête de configuration invalide")
			}
			switch meta.Kind {
			case "dotenv", "yaml", "json":
				return meta.Kind, nil
			default:
				return "", errors.New("format de configuration chiffrée non détecté")
			}
		}
	}
	return "", errors.New("format de configuration chiffrée non détecté")
}

func normalizeFormat(format string) string {
	f := strings.ToLower(strings.TrimSpace(format))
	switch f {
	case "", "auto":
		return ""
	case "env", "dotenv":
		return "dotenv"
	case "yml", "yaml":
		return "yaml"
	default:
		return f
	}
}

func Encrypt(data []byte, passphrase, format string) ([]byte, error) {
	if len(strings.TrimSpace(passphrase)) < 8 {
		return nil, errors.New("mot de passe trop court (min 8 caractères)")
	}
	f := normalizeFormat(format)
	if f == "" {
		var err error
		f, err = detectPlainFormat(data)
		if err != nil {
			return nil, err
		}
	}
	switch f {
	case "json":
		return encryptJSON(data, passphrase)
	case "dotenv":
		return encryptDotenv(data, passphrase)
	case "yaml":
		return encryptYAML(data, passphrase)
	default:
		return nil, fmt.Errorf("format non supporté: %s", f)
	}
}

func Decrypt(data []byte, passphrase, format string) ([]byte, error) {
	f := normalizeFormat(format)
	if f == "" {
		var err error
		f, err = detectEncryptedFormat(data)
		if err != nil {
			return nil, err
		}
	}
	switch f {
	case "json":
		return decryptJSON(data, passphrase)
	case "dotenv":
		return decryptDotenv(data, passphrase)
	case "yaml":
		return decryptYAML(data, passphrase)
	default:
		return nil, fmt.Errorf("format non supporté: %s", f)
	}
}

func Rotate(data []byte, oldPassphrase, newPassphrase string) ([]byte, error) {
	if len(strings.TrimSpace(newPassphrase)) < 8 {
		return nil, errors.New("nouveau mot de passe trop court (min 8 caractères)")
	}
	f, err := detectEncryptedFormat(data)
	if err != nil {
		return nil, err
	}
	plain, err := Decrypt(data, oldPassphrase, f)
	if err != nil {
		return nil, err
	}
	return Encrypt(plain, newPassphrase, f)
}
