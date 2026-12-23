package dbstudio

import (
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/dbstudio/contract"
)

type lsb1KeyringFixture struct {
	Version int      `json:"version"`
	Keys    []string `json:"keys"`
}

type lsb1VectorFixture struct {
	ID                  string         `json:"id"`
	Description         string         `json:"description"`
	RecipientPublicKey  string         `json:"recipientPublicKey"`
	KID                 string         `json:"kid"`
	Binding             SealBinding    `json:"binding"`
	DefinitionJCS       string         `json:"definitionJcs"`
	AADHex              string         `json:"aadHex"`
	EphemeralPrivateKey string         `json:"ephemeralPrivateKey"`
	Plaintext           map[string]any `json:"plaintext"`
	Envelope            string         `json:"envelope"`
	Opening             struct {
		Envelope string      `json:"envelope"`
		Binding  SealBinding `json:"binding"`
	} `json:"opening"`
	Expected string `json:"expected"`
}

type lsb1VectorFileFixture struct {
	Format string `json:"format"`
	HPKE   struct {
		Mode   int    `json:"mode"`
		KEMID  int    `json:"kemId"`
		KDFID  int    `json:"kdfId"`
		AEADID int    `json:"aeadId"`
		Info   string `json:"info"`
	} `json:"hpke"`
	TestKeys map[string]string   `json:"testKeys"`
	Keyring  lsb1KeyringFixture  `json:"keyring"`
	Vectors  []lsb1VectorFixture `json:"vectors"`
}

func loadLSB1VectorFixture(t *testing.T) lsb1VectorFileFixture {
	t.Helper()
	var fixture lsb1VectorFileFixture
	if err := json.Unmarshal(contract.LSB1Vectors(), &fixture); err != nil {
		t.Fatalf("parse embedded lsb1 vectors: %v", err)
	}
	return fixture
}

func lsb1TestKeyFromLabel(t *testing.T, label string) (privateKey, publicKey []byte) {
	t.Helper()
	sum := sha256.Sum256([]byte(label))
	privateKey = sum[:]
	key, err := ecdh.X25519().NewPrivateKey(privateKey)
	if err != nil {
		t.Fatalf("derive test key: %v", err)
	}
	return privateKey, key.PublicKey().Bytes()
}

func lsb1FixturePlaintext(t *testing.T, raw map[string]any) map[string]string {
	t.Helper()
	plaintext := make(map[string]string, len(raw))
	for key, value := range raw {
		text, ok := value.(string)
		if !ok {
			t.Fatalf("positive vector plaintext %q is not a string: %T", key, value)
		}
		plaintext[key] = text
	}
	return plaintext
}

func decodeLSB1TestBase64(t *testing.T, encoded string) []byte {
	t.Helper()
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode base64url %q: %v", encoded, err)
	}
	return decoded
}

func TestLSB1Vectors(t *testing.T) {
	fixture := loadLSB1VectorFixture(t)
	if fixture.Format != "lsb1" {
		t.Fatalf("format = %q, want lsb1", fixture.Format)
	}
	if fixture.HPKE.Mode != 0 || fixture.HPKE.KEMID != 32 || fixture.HPKE.KDFID != 1 || fixture.HPKE.AEADID != 2 {
		t.Fatalf("unexpected hpke parameters: %+v", fixture.HPKE)
	}
	if fixture.HPKE.Info != "libredb/bridge/secret/v1" {
		t.Fatalf("unexpected hpke info %q", fixture.HPKE.Info)
	}
	if len(fixture.Vectors) != 23 {
		t.Fatalf("got %d vectors, want 23", len(fixture.Vectors))
	}

	recipientPrivate, recipientPublic := lsb1TestKeyFromLabel(t, fixture.TestKeys["recipient"])
	if got := KIDFromPublicKey(recipientPublic); got != "caea4ffac78f6e7c" {
		t.Fatalf("test recipient kid = %q, want caea4ffac78f6e7c", got)
	}
	if got := base64.RawURLEncoding.EncodeToString(recipientPublic); got != "b6-f045B6re3Ue7V8Cr5jO9ApZzyOxGk659gM3tn5wE" {
		t.Fatalf("test recipient public key = %q", got)
	}
	if len(fixture.Keyring.Keys) != 1 ||
		fixture.Keyring.Keys[0] != base64.RawURLEncoding.EncodeToString(recipientPrivate) {
		t.Fatalf("vector keyring does not hold the published test recipient key")
	}

	keyringJSON, err := json.Marshal(fixture.Keyring)
	if err != nil {
		t.Fatalf("marshal vector keyring: %v", err)
	}
	keyringPath := filepath.Join(t.TempDir(), "keyring.json")
	if err := os.WriteFile(keyringPath, keyringJSON, 0o600); err != nil {
		t.Fatalf("write vector keyring: %v", err)
	}
	keyring, err := LoadKeyring(keyringPath)
	if err != nil {
		t.Fatalf("load vector keyring: %v", err)
	}
	if keyring.Version() != 1 || !reflect.DeepEqual(keyring.Kids(), []string{"caea4ffac78f6e7c"}) {
		t.Fatalf("unexpected vector keyring metadata: version=%d kids=%v", keyring.Version(), keyring.Kids())
	}

	var sawCodes = map[string]bool{"ok": false}
	for _, vector := range fixture.Vectors {
		vector := vector
		t.Run(vector.ID, func(t *testing.T) {
			definitionJCS, err := CanonicalDefinitionJCS(vector.Binding.Definition)
			if err != nil {
				t.Fatalf("canonical definition: %v", err)
			}
			if string(definitionJCS) != vector.DefinitionJCS {
				t.Fatalf("definition JCS mismatch:\n got %s\nwant %s", definitionJCS, vector.DefinitionJCS)
			}
			aad, err := BindingAAD(vector.Binding, vector.KID)
			if err != nil {
				t.Fatalf("binding AAD: %v", err)
			}
			if got := hex.EncodeToString(aad); got != vector.AADHex {
				t.Fatalf("AAD mismatch:\n got %s\nwant %s", got, vector.AADHex)
			}
			recipientPublicKey := decodeLSB1TestBase64(t, vector.RecipientPublicKey)
			if got := KIDFromPublicKey(recipientPublicKey); got != vector.KID {
				t.Fatalf("derived kid = %q, vector kid = %q", got, vector.KID)
			}

			if vector.Expected == "ok" {
				ephemeralPrivate, err := base64.RawURLEncoding.DecodeString(vector.EphemeralPrivateKey)
				if err != nil {
					t.Fatalf("decode ephemeral key: %v", err)
				}
				envelope, err := sealWithEphemeral(recipientPublicKey, ephemeralPrivate, vector.Binding,
					lsb1FixturePlaintext(t, vector.Plaintext))
				if err != nil {
					t.Fatalf("deterministic seal: %v", err)
				}
				if envelope != vector.Envelope {
					t.Fatalf("envelope mismatch:\n got %s\nwant %s", envelope, vector.Envelope)
				}
			}

			sawCodes[vector.Expected] = true
			fromKeyring, keyringErr := keyring.Open(vector.Opening.Binding, vector.Opening.Envelope)
			fromPrivate, privateErr := OpenCredential(recipientPrivate, vector.Opening.Binding, vector.Opening.Envelope)
			if vector.Expected == "ok" {
				if keyringErr != nil {
					t.Fatalf("keyring open failed: %v", keyringErr)
				}
				if privateErr != nil {
					t.Fatalf("OpenCredential failed: %v", privateErr)
				}
				want := lsb1FixturePlaintext(t, vector.Plaintext)
				if !reflect.DeepEqual(fromKeyring, want) {
					t.Fatalf("keyring open plaintext = %v, want %v", fromKeyring, want)
				}
				if !reflect.DeepEqual(fromPrivate, want) {
					t.Fatalf("OpenCredential plaintext = %v, want %v", fromPrivate, want)
				}
				return
			}
			for name, err := range map[string]error{"keyring": keyringErr, "OpenCredential": privateErr} {
				if err == nil {
					t.Fatalf("%s open succeeded, want %s", name, vector.Expected)
				}
				if err.Error() != vector.Expected {
					t.Fatalf("%s error = %q, want %q", name, err.Error(), vector.Expected)
				}
				var envelopeErr *EnvelopeError
				if !errors.As(err, &envelopeErr) || envelopeErr.Code != vector.Expected {
					t.Fatalf("%s error type/code = %#v, want EnvelopeError{%q}", name, err, vector.Expected)
				}
			}
		})
	}
	for _, code := range []string{"ok", LSBCodeFormat, LSBCodeUnknownKID, LSBCodeAuthFailed, LSBCodeLowOrderPoint, LSBCodePlaintextInvalid} {
		if !sawCodes[code] {
			t.Fatalf("embedded vectors do not cover expected code %q", code)
		}
	}
}

func TestLSB1SealOpenAndBinding(t *testing.T) {
	kid, publicKey, privateKey, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	if len(kid) != 16 {
		t.Fatalf("kid length = %d, want 16", len(kid))
	}
	if len(publicKey) != 32 || len(privateKey) != 32 {
		t.Fatalf("key lengths public=%d private=%d, want 32/32", len(publicKey), len(privateKey))
	}
	if got := KIDFromPublicKey(publicKey); got != kid {
		t.Fatalf("kid = %q, want %q", got, kid)
	}

	binding := SealBinding{
		ConnectionID: "mc-0123456789abcdef",
		Level:        "read",
		Engine:       "postgres",
		Definition: map[string]any{
			"host":     "pg.internal",
			"port":     5432,
			"database": "app",
			"ssl":      map[string]any{"mode": "verify-full"},
		},
	}
	credential := map[string]string{"user": "mc_ro_1234", "password": "test-fixture-credential"}
	envelope, err := SealCredential(publicKey, binding, credential)
	if err != nil {
		t.Fatalf("SealCredential: %v", err)
	}
	if !strings.HasPrefix(envelope, "lsb1."+kid+".") {
		t.Fatalf("envelope has unexpected prefix: %q", envelope)
	}
	opened, err := OpenCredential(privateKey, binding, envelope)
	if err != nil {
		t.Fatalf("OpenCredential: %v", err)
	}
	if !reflect.DeepEqual(opened, credential) {
		t.Fatalf("opened credential = %v, want %v", opened, credential)
	}

	otherBinding := binding
	otherBinding.ConnectionID = "mc-ffffffffffffffff"
	_, err = OpenCredential(privateKey, otherBinding, envelope)
	if err == nil || err.Error() != LSBCodeAuthFailed {
		t.Fatalf("wrong-binding open error = %v, want %s", err, LSBCodeAuthFailed)
	}
	_, err = OpenCredential(privateKey, binding, envelope+"!")
	if err == nil || err.Error() != LSBCodeFormat {
		t.Fatalf("bad-format open error = %v, want %s", err, LSBCodeFormat)
	}

	_, err = SealCredential(publicKey, binding, map[string]string{"sentinelPassword": "not-for-postgres"})
	if err == nil || err.Error() != LSBCodePlaintextInvalid {
		t.Fatalf("invalid credential key seal error = %v, want %s", err, LSBCodePlaintextInvalid)
	}
	_, err = SealCredential(publicKey, binding, map[string]string{"password": strings.Repeat("x", 65537)})
	if err == nil || err.Error() != LSBCodePlaintextInvalid {
		t.Fatalf("oversized credential seal error = %v, want %s", err, LSBCodePlaintextInvalid)
	}
}

func TestJCS(t *testing.T) {
	cases := []struct {
		name  string
		value map[string]any
		want  string
	}{
		{
			name:  "empty",
			value: map[string]any{},
			want:  `{}`,
		},
		{
			name:  "sorted keys",
			value: map[string]any{"b": 1, "a": "x"},
			want:  `{"a":"x","b":1}`,
		},
		{
			name: "nested",
			value: map[string]any{
				"z": []any{true, false, nil, 5432},
				"a": map[string]any{"y": "1", "x": "2"},
			},
			want: `{"a":{"x":"2","y":"1"},"z":[true,false,null,5432]}`,
		},
		{
			name:  "escapes",
			value: map[string]any{"v": "quote \" slash / backslash \\ tab\t ctrl\u0001\u001f <>& \b\f\r\n"},
			want:  `{"v":"quote \" slash / backslash \\ tab\t ctrl\u0001\u001f <>& \b\f\r\n"}`,
		},
		{
			name:  "unicode",
			value: map[string]any{"v": "müşteri 𠮷"},
			want:  `{"v":"müşteri 𠮷"}`,
		},
		{
			name: "numbers",
			value: map[string]any{
				"a": float64(0),
				"b": math.Copysign(0, -1),
				"c": 1.5,
				"d": float64(1000000),
				"e": 0.000001,
				"f": 1e-7,
				"g": int64(9007199254740992),
				"h": uint(42),
				"i": json.Number("123456789"),
			},
			want: `{"a":0,"b":0,"c":1.5,"d":1000000,"e":0.000001,"f":1e-7,"g":9007199254740992,"h":42,"i":123456789}`,
		},
		{
			name: "utf16 key order",
			value: map[string]any{
				"\ue000":     1,
				"\U0001F600": 2,
				"a":          3,
			},
			want: "{\"a\":3,\"\U0001F600\":2,\"\ue000\":1}",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CanonicalDefinitionJCS(tc.value)
			if err != nil {
				t.Fatalf("CanonicalDefinitionJCS: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("JCS mismatch:\n got %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestJCSRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name  string
		value map[string]any
	}{
		{"nan", map[string]any{"n": math.NaN()}},
		{"infinity", map[string]any{"n": math.Inf(1)}},
		{"integer out of range", map[string]any{"n": int64(9007199254740993)}},
		{"float out of range", map[string]any{"n": 1e300}},
		{"invalid utf8 string", map[string]any{"s": string([]byte{0xff})}},
		{"invalid utf8 key", map[string]any{string([]byte{0xff}): 1}},
		{"unsupported type", map[string]any{"c": make(chan int)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := CanonicalDefinitionJCS(tc.value); err == nil {
				t.Fatalf("CanonicalDefinitionJCS succeeded with %s: %s", tc.name, got)
			}
		})
	}
}

func TestKeyringGenerateLoadAndOpen(t *testing.T) {
	kid1, pub1, priv1, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair 1: %v", err)
	}
	kid2, pub2, priv2, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair 2: %v", err)
	}
	kid3, pub3, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair 3: %v", err)
	}
	if kid1 == kid2 || kid1 == kid3 || kid2 == kid3 {
		t.Fatalf("generated duplicate kids: %s %s %s", kid1, kid2, kid3)
	}

	keyringJSON, err := json.Marshal(map[string]any{
		"version": 1,
		"keys": []string{
			base64.RawURLEncoding.EncodeToString(priv2),
			base64.RawURLEncoding.EncodeToString(priv1),
		},
	})
	if err != nil {
		t.Fatalf("marshal keyring: %v", err)
	}
	path := filepath.Join(t.TempDir(), "keyring.json")
	if err := os.WriteFile(path, keyringJSON, 0o600); err != nil {
		t.Fatalf("write keyring: %v", err)
	}
	keyring, err := LoadKeyring(path)
	if err != nil {
		t.Fatalf("LoadKeyring: %v", err)
	}
	if keyring.Version() != 1 {
		t.Fatalf("version = %d, want 1", keyring.Version())
	}
	if !reflect.DeepEqual(keyring.Kids(), []string{kid2, kid1}) {
		t.Fatalf("kids = %v, want %v", keyring.Kids(), []string{kid2, kid1})
	}
	gotPriv, ok := keyring.PrivateKey(kid1)
	if !ok || !reflect.DeepEqual(gotPriv, priv1) {
		t.Fatal("PrivateKey did not return the stored private key")
	}
	gotPriv[0] ^= 0xff
	again, _ := keyring.PrivateKey(kid1)
	if !reflect.DeepEqual(again, priv1) {
		t.Fatal("PrivateKey returned an aliased slice")
	}
	if _, ok := keyring.PrivateKey(kid3); ok {
		t.Fatal("PrivateKey returned a key not in the keyring")
	}

	binding := SealBinding{ConnectionID: "mc-keyring", Level: "read", Engine: "postgres", Definition: map[string]any{"host": "pg.internal"}}
	creds := map[string]string{"user": "reader", "password": "test-fixture-credential"}
	env1, err := SealCredential(pub1, binding, creds)
	if err != nil {
		t.Fatalf("SealCredential 1: %v", err)
	}
	env2, err := SealCredential(pub2, binding, creds)
	if err != nil {
		t.Fatalf("SealCredential 2: %v", err)
	}
	env3, err := SealCredential(pub3, binding, creds)
	if err != nil {
		t.Fatalf("SealCredential 3: %v", err)
	}
	for name, envelope := range map[string]string{"key1": env1, "key2": env2} {
		opened, err := keyring.Open(binding, envelope)
		if err != nil {
			t.Fatalf("%s open: %v", name, err)
		}
		if !reflect.DeepEqual(opened, creds) {
			t.Fatalf("%s opened = %v, want %v", name, opened, creds)
		}
	}
	if _, err := keyring.Open(binding, env3); err == nil || err.Error() != LSBCodeUnknownKID {
		t.Fatalf("unknown kid error = %v, want %s", err, LSBCodeUnknownKID)
	}
}

func TestKeyringRejectsInvalid(t *testing.T) {
	_, _, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	valid := base64.RawURLEncoding.EncodeToString(priv)
	validJSON := func(keys ...string) string {
		data, err := json.Marshal(map[string]any{"version": 1, "keys": keys})
		if err != nil {
			t.Fatalf("marshal keyring fixture: %v", err)
		}
		return string(data)
	}
	manyKeys := make([]string, 0, 17)
	for i := 0; i < 17; i++ {
		_, _, key, err := GenerateKeyPair()
		if err != nil {
			t.Fatalf("GenerateKeyPair %d: %v", i, err)
		}
		manyKeys = append(manyKeys, base64.RawURLEncoding.EncodeToString(key))
	}
	shortKey := base64.RawURLEncoding.EncodeToString(make([]byte, 31))
	longKey := base64.RawURLEncoding.EncodeToString(make([]byte, 33))
	nonCanonical := strings.Repeat("A", 42) + "B"

	cases := []struct {
		name    string
		content string
		secret  string
	}{
		{"invalid json", "{", ""},
		{"top-level array", "[]", ""},
		{"top-level null", "null", ""},
		{"trailing garbage", validJSON(valid) + " extra", valid},
		{"missing version", `{"keys":["` + valid + `"]}`, valid},
		{"wrong version", `{"version":2,"keys":["` + valid + `"]}`, valid},
		{"no keys", `{"version":1,"keys":[]}`, ""},
		{"missing keys", `{"version":1}`, ""},
		{"too many keys", validJSON(manyKeys...), manyKeys[0]},
		{"padded key", `{"version":1,"keys":["` + base64.URLEncoding.EncodeToString(priv) + `"]}`, base64.URLEncoding.EncodeToString(priv)},
		{"short key", validJSON(shortKey), shortKey},
		{"long key", validJSON(longKey), longKey},
		{"non-canonical key", validJSON(nonCanonical), nonCanonical},
		{"empty key", validJSON(""), ""},
		{"invalid key characters", validJSON(strings.Repeat("+", 43)), strings.Repeat("+", 43)},
		{"non-string key", `{"version":1,"keys":[123]}`, ""},
		{"duplicate kid", validJSON(valid, valid), valid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "keyring.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write keyring fixture: %v", err)
			}
			keyring, err := LoadKeyring(path)
			if err == nil {
				t.Fatalf("LoadKeyring succeeded, got %+v", keyring)
			}
			if tc.secret != "" && strings.Contains(err.Error(), tc.secret) {
				t.Fatal("keyring error leaked key material")
			}
		})
	}
	if _, err := LoadKeyring(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("LoadKeyring succeeded for a missing file")
	}
}
