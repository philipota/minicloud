package configcrypt

import (
	"encoding/json"
	"strings"
	"testing"
)

const testPassphrase = "correct horse battery staple"

func TestJSONFieldEncryptionRoundtripTypesAADAndRotation(t *testing.T) {
	input := []byte(`{
  "database": {"host": "db.internal", "port": 5432, "tls": true},
  "tokens": ["alpha", "beta"],
  "nested": {"count": 3, "ratio": 1.5, "nothing": null}
}`)
	enc, err := Encrypt(input, testPassphrase, "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), "db.internal") || strings.Contains(string(enc), "alpha") || strings.Contains(string(enc), "5432") {
		t.Fatalf("encrypted config leaks plaintext: %s", enc)
	}
	if !strings.Contains(string(enc), "ENC[MC1,") || !strings.Contains(string(enc), "_minicloud_config") {
		t.Fatalf("missing encryption markers: %s", enc)
	}
	dec, err := Decrypt(enc, testPassphrase, "json")
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(dec, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(input, &want); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(got, want) {
		t.Fatalf("roundtrip mismatch:\n got=%s\nwant=%s", dec, input)
	}
	if _, err := Decrypt(enc, "wrong password", "json"); err == nil {
		t.Fatal("wrong passphrase decrypted config")
	}
	// Swap two encrypted values: AAD path binding must reject it.
	var doc map[string]any
	if err := json.Unmarshal(enc, &doc); err != nil {
		t.Fatal(err)
	}
	tokens := doc["tokens"].([]any)
	tokens[0], tokens[1] = tokens[1], tokens[0]
	swapped, _ := json.Marshal(doc)
	if _, err := Decrypt(swapped, testPassphrase, "json"); err == nil {
		t.Fatal("swapped encrypted values accepted")
	}
	// Tamper ciphertext: GCM must fail.
	raw := string(enc)
	idx := strings.Index(raw, "ENC[MC1,") + len("ENC[MC1,")
	if idx <= len("ENC[MC1,") {
		t.Fatal("marker missing")
	}
	tampered := raw[:idx] + flipChar(raw[idx]) + raw[idx+1:]
	if _, err := Decrypt([]byte(tampered), testPassphrase, "json"); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	// Rotation: old pass fails, new pass works and plaintext is preserved.
	newPass := "new correct horse battery staple"
	rotated, err := Rotate(enc, testPassphrase, newPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decrypt(rotated, testPassphrase, "json"); err == nil {
		t.Fatal("old passphrase decrypted rotated config")
	}
	decRot, err := Decrypt(rotated, newPass, "json")
	if err != nil {
		t.Fatal(err)
	}
	var gotRot any
	_ = json.Unmarshal(decRot, &gotRot)
	if !jsonEqual(gotRot, want) {
		t.Fatalf("rotation changed values: %s", decRot)
	}
}

func TestDotenvAndYAMLEncryption(t *testing.T) {
	env := []byte("# comment\nexport DB_HOST=db.internal\nAPI_KEY=\"quoted value # keep\"\nEMPTY=\n")
	encEnv, err := Encrypt(env, testPassphrase, "dotenv")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encEnv), "db.internal") || strings.Contains(string(encEnv), "quoted value") || !strings.Contains(string(encEnv), "# comment") {
		t.Fatalf("dotenv encrypted output=%s", encEnv)
	}
	decEnv, err := Decrypt(encEnv, testPassphrase, "dotenv")
	if err != nil || string(decEnv) != string(env) {
		t.Fatalf("dotenv roundtrip=%q err=%v", decEnv, err)
	}
	if _, err := Decrypt(encEnv, "wrong password", "dotenv"); err == nil {
		t.Fatal("wrong passphrase decrypted dotenv")
	}
	// Swapping values between keys must fail due to key-bound AAD.
	lines := strings.Split(string(encEnv), "\n")
	var firstIdx, secondIdx int = -1, -1
	var firstVal, secondVal string
	for i, line := range lines {
		if strings.Contains(line, "DB_HOST=") {
			firstIdx = i
			firstVal = strings.SplitN(line, "=", 2)[1]
		}
		if strings.Contains(line, "API_KEY=") {
			secondIdx = i
			secondVal = strings.SplitN(line, "=", 2)[1]
		}
	}
	if firstIdx < 0 || secondIdx < 0 {
		t.Fatalf("markers missing: %s", encEnv)
	}
	lines[firstIdx] = "export DB_HOST=" + secondVal
	lines[secondIdx] = "API_KEY=" + firstVal
	if _, err := Decrypt([]byte(strings.Join(lines, "\n")), testPassphrase, "dotenv"); err == nil {
		t.Fatal("swapped dotenv values accepted")
	}

	yaml := []byte("server:\n  host: db.internal\n  port: 5432\n  tls: true\n  tags:\n    - primary\n    - \"quoted\"\n# keep comment\n")
	encYAML, err := Encrypt(yaml, testPassphrase, "yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encYAML), "db.internal") || strings.Contains(string(encYAML), "primary") || !strings.Contains(string(encYAML), "# keep comment") {
		t.Fatalf("yaml encrypted output=%s", encYAML)
	}
	decYAML, err := Decrypt(encYAML, testPassphrase, "yaml")
	if err != nil || string(decYAML) != string(yaml) {
		t.Fatalf("yaml roundtrip=%q err=%v", decYAML, err)
	}
	if _, err := Encrypt([]byte("server:\n  note: |\n    multi line\n"), testPassphrase, "yaml"); err == nil {
		t.Fatal("yaml block scalar accepted")
	}
}

func flipChar(b byte) string {
	if b == 'A' {
		return "B"
	}
	return "A"
}

func jsonEqual(a, b any) bool {
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	return string(ra) == string(rb)
}

func TestYAMLAndDotenvAADPathBindingRejectsSwaps(t *testing.T) {
	yaml := []byte("services:\n  api:\n    password: first\n  worker:\n    password: second\n")
	enc, err := Encrypt(yaml, testPassphrase, "yaml")
	if err != nil {
		t.Fatal(err)
	}
	dec, err := Decrypt(enc, testPassphrase, "yaml")
	if err != nil || string(dec) != string(yaml) {
		t.Fatalf("yaml roundtrip=%q err=%v", dec, err)
	}
	lines := strings.Split(string(enc), "\n")
	var first, second int = -1, -1
	for i, line := range lines {
		if strings.Contains(line, "password: ENC[MC1,") {
			if first < 0 {
				first = i
			} else {
				second = i
			}
		}
	}
	if first < 0 || second < 0 {
		t.Fatalf("yaml markers missing: %s", enc)
	}
	lines[first], lines[second] = lines[second], lines[first]
	if _, err := Decrypt([]byte(strings.Join(lines, "\n")), testPassphrase, "yaml"); err == nil {
		t.Fatal("swapped nested YAML password fields accepted")
	}
	// List item positions are part of the AAD path.
	listYAML := []byte("items:\n  - value: one\n  - value: two\n")
	encList, err := Encrypt(listYAML, testPassphrase, "yaml")
	if err != nil {
		t.Fatal(err)
	}
	listLines := strings.Split(string(encList), "\n")
	var l1, l2 int = -1, -1
	for i, line := range listLines {
		if strings.Contains(line, "- value: ENC[MC1,") {
			if l1 < 0 {
				l1 = i
			} else {
				l2 = i
			}
		}
	}
	if l1 < 0 || l2 < 0 {
		t.Fatalf("yaml list markers missing: %s", encList)
	}
	listLines[l1], listLines[l2] = listLines[l2], listLines[l1]
	if _, err := Decrypt([]byte(strings.Join(listLines, "\n")), testPassphrase, "yaml"); err == nil {
		t.Fatal("swapped YAML list values accepted")
	}
	// Duplicate dotenv keys are disambiguated by occurrence.
	dupEnv := []byte("TOKEN=one\nTOKEN=two\n")
	encEnv, err := Encrypt(dupEnv, testPassphrase, "dotenv")
	if err != nil {
		t.Fatal(err)
	}
	envLines := strings.Split(string(encEnv), "\n")
	var e1, e2 int = -1, -1
	for i, line := range envLines {
		if strings.HasPrefix(line, "TOKEN=ENC[MC1,") {
			if e1 < 0 {
				e1 = i
			} else {
				e2 = i
			}
		}
	}
	if e1 < 0 || e2 < 0 {
		t.Fatalf("dotenv duplicate markers missing: %s", encEnv)
	}
	envLines[e1], envLines[e2] = envLines[e2], envLines[e1]
	if _, err := Decrypt([]byte(strings.Join(envLines, "\n")), testPassphrase, "dotenv"); err == nil {
		t.Fatal("swapped duplicate dotenv values accepted")
	}
}

func TestLegacyV1YAMLStillDecryptsWithOldAADPaths(t *testing.T) {
	meta := metadata{Format: FormatName, Kind: "yaml", Version: LegacyFormatVer, Cipher: CipherName}
	encodedKey, err := encryptDataKey(testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	meta.Key = encodedKey
	key, err := decryptDataKey(testPassphrase, meta.Key)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	header, err := encodeMetaLine(meta)
	if err != nil {
		t.Fatal(err)
	}
	marker, err := sealField(key, []byte("legacy-value"), "yaml:host:")
	if err != nil {
		t.Fatal(err)
	}
	input := []byte(header + "\nserver:\n  host: " + marker + "\n")
	plain, err := Decrypt(input, testPassphrase, "yaml")
	if err != nil || string(plain) != "server:\n  host: legacy-value\n" {
		t.Fatalf("legacy decrypt=%q err=%v", plain, err)
	}
}
