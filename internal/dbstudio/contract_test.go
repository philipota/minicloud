package dbstudio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/dbstudio/contract"
)

func TestContractFilesPinned(t *testing.T) {
	checks := []struct {
		name string
		data []byte
		want string
	}{
		{name: "GOVERNANCE.md", data: contract.Governance(), want: contract.GovernanceSHA256},
		{name: "contract-v1.json", data: contract.ContractV1(), want: contract.ContractV1SHA256},
		{name: "lsb1-vectors.json", data: contract.LSB1Vectors(), want: contract.LSB1VectorsSHA256},
	}
	for _, check := range checks {
		if len(check.data) == 0 {
			t.Fatalf("%s embedded file is empty", check.name)
		}
		sum := sha256.Sum256(check.data)
		if got := hex.EncodeToString(sum[:]); got != check.want {
			t.Fatalf("%s sha256 = %s, want %s", check.name, got, check.want)
		}
	}
	versionNote := string(contract.VersionNote())
	if strings.TrimSpace(versionNote) == "" {
		t.Fatal("VERSION provenance note is empty")
	}
	for _, want := range []string{
		contract.LibreDBVersion,
		contract.LibreDBCommit,
		contract.LibreDBSourceURL,
		contract.GovernanceSHA256,
		contract.ContractV1SHA256,
		contract.LSB1VectorsSHA256,
	} {
		if !strings.Contains(versionNote, want) {
			t.Fatalf("VERSION provenance note does not contain %q", want)
		}
	}
}

func TestContractManifestV1(t *testing.T) {
	var manifest struct {
		ContractVersion  int      `json:"contractVersion"`
		Supported        []int    `json:"supportedContractVersions"`
		Schema           string   `json:"schema"`
		ConformanceFiles []string `json:"conformanceFiles"`
		Objects          []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"objects"`
		Notification struct {
			Channel string `json:"channel"`
		} `json:"notification"`
		Plaintext struct {
			Keys     []string `json:"keys"`
			MaxBytes int      `json:"maxBytes"`
		} `json:"plaintext"`
		Codes struct {
			Envelope []string `json:"envelope"`
		} `json:"codes"`
	}
	if err := json.Unmarshal(contract.ContractV1(), &manifest); err != nil {
		t.Fatalf("parse embedded contract-v1.json: %v", err)
	}
	if manifest.ContractVersion != 1 || contract.ContractVersion != 1 {
		t.Fatalf("contractVersion = %d / const %d, want 1", manifest.ContractVersion, contract.ContractVersion)
	}
	if manifest.Schema != "bridge" || contract.Schema != "bridge" {
		t.Fatalf("schema = %q / const %q, want bridge", manifest.Schema, contract.Schema)
	}
	if len(manifest.Supported) != 1 || manifest.Supported[0] != 1 {
		t.Fatalf("supportedContractVersions = %v, want [1]", manifest.Supported)
	}
	if manifest.Notification.Channel != "libredb_bridge" {
		t.Fatalf("notification channel = %q, want libredb_bridge", manifest.Notification.Channel)
	}

	wantObjects := map[string]bool{
		"contract":               false,
		"connections_v1":         false,
		"grants_v1":              false,
		"settings_v1":            false,
		"session_revocations_v1": false,
		"seal_canary_v1":         false,
		"query_event":            false,
		"query_events_v1":        false,
		"studio_instance":        false,
		"studio_instances_v1":    false,
		"trim_query_events":      false,
	}
	if len(manifest.Objects) != len(wantObjects) {
		t.Fatalf("contract has %d objects, want %d", len(manifest.Objects), len(wantObjects))
	}
	for _, object := range manifest.Objects {
		if object.Name == "" || object.Kind == "" {
			t.Fatalf("object has empty name or kind: %+v", object)
		}
		seen, known := wantObjects[object.Name]
		if !known {
			t.Fatalf("unexpected contract object %q", object.Name)
		}
		if seen {
			t.Fatalf("duplicate contract object %q", object.Name)
		}
		wantObjects[object.Name] = true
	}
	for name, seen := range wantObjects {
		if !seen {
			t.Fatalf("contract object %q is missing", name)
		}
	}

	if manifest.Plaintext.MaxBytes != 65536 || len(manifest.Plaintext.Keys) != 9 {
		t.Fatalf("unexpected plaintext policy: maxBytes=%d keys=%v", manifest.Plaintext.MaxBytes, manifest.Plaintext.Keys)
	}
	wantCodes := map[string]bool{
		LSBCodeFormat:           false,
		LSBCodeUnknownKID:       false,
		LSBCodeAuthFailed:       false,
		LSBCodeLowOrderPoint:    false,
		LSBCodePlaintextInvalid: false,
	}
	for _, code := range manifest.Codes.Envelope {
		seen, known := wantCodes[code]
		if !known {
			t.Fatalf("unexpected envelope code %q in contract", code)
		}
		if seen {
			t.Fatalf("duplicate envelope code %q in contract", code)
		}
		wantCodes[code] = true
	}
	for code, seen := range wantCodes {
		if !seen {
			t.Fatalf("contract envelope codes missing %q", code)
		}
	}
}

func TestLSB1VectorsFileFormat(t *testing.T) {
	var fixture struct {
		Format string `json:"format"`
		HPKE   struct {
			Mode   int    `json:"mode"`
			KEMID  int    `json:"kemId"`
			KDFID  int    `json:"kdfId"`
			AEADID int    `json:"aeadId"`
			Info   string `json:"info"`
		} `json:"hpke"`
		Vectors []struct {
			ID       string `json:"id"`
			Expected string `json:"expected"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(contract.LSB1Vectors(), &fixture); err != nil {
		t.Fatalf("parse embedded lsb1-vectors.json: %v", err)
	}
	if fixture.Format != "lsb1" {
		t.Fatalf("vector format = %q, want lsb1", fixture.Format)
	}
	if fixture.HPKE.Mode != 0 || fixture.HPKE.KEMID != 32 || fixture.HPKE.KDFID != 1 ||
		fixture.HPKE.AEADID != 2 || fixture.HPKE.Info != "libredb/bridge/secret/v1" {
		t.Fatalf("unexpected vector HPKE suite: %+v", fixture.HPKE)
	}
	if len(fixture.Vectors) != 23 {
		t.Fatalf("lsb1 vectors = %d, want 23", len(fixture.Vectors))
	}
	allowed := map[string]bool{
		"ok":                    true,
		LSBCodeFormat:           true,
		LSBCodeUnknownKID:       true,
		LSBCodeAuthFailed:       true,
		LSBCodeLowOrderPoint:    true,
		LSBCodePlaintextInvalid: true,
	}
	seen := map[string]int{}
	for _, vector := range fixture.Vectors {
		if vector.ID == "" {
			t.Fatal("lsb1 vector has empty id")
		}
		if !allowed[vector.Expected] {
			t.Fatalf("vector %q has unexpected expected code %q", vector.ID, vector.Expected)
		}
		seen[vector.Expected]++
	}
	for code := range allowed {
		if seen[code] == 0 {
			t.Fatalf("lsb1 vectors do not cover %q", code)
		}
	}
}
