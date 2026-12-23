// Package contract vendors the pinned LibreDB Studio governance contract v1
// files and exposes them to MiniCloud's dbstudio implementation and tests.
//
// The files are copied verbatim from the pinned upstream commit recorded in
// VERSION. Do not edit them in place: upgrade by changing the pinned commit,
// copying the three conformance files again, and updating the SHA-256
// constants below.
package contract

import (
	"bytes"
	_ "embed"
)

const (
	// LibreDBVersion is the upstream package.json version of the pinned snapshot.
	LibreDBVersion = "2.5.0"
	// LibreDBCommit is the full upstream Git commit of the pinned snapshot.
	LibreDBCommit = "3e24648f7bd1073799903fa4413a1c1960027549"
	// LibreDBSourceURL is the upstream repository URL.
	LibreDBSourceURL = "https://github.com/libredb/libredb-studio"
	// PinnedDate is the date the snapshot was pinned.
	PinnedDate = "2026-12-23"

	// ContractVersion is the governance contract version vendored here.
	ContractVersion = 1
	// Schema is the contract's PostgreSQL schema name.
	Schema = "bridge"

	// GovernanceSHA256 is the SHA-256 of GOVERNANCE.md.
	GovernanceSHA256 = "16389f86c283c912d5039c806980d4d4a2a1019d0c1645679852f747c9b7e0e7"
	// ContractV1SHA256 is the SHA-256 of contract-v1.json.
	ContractV1SHA256 = "b202db9be877b28cf3463af57990f39ac7463e9e5f112e662a7483de8c889510"
	// LSB1VectorsSHA256 is the SHA-256 of lsb1-vectors.json.
	LSB1VectorsSHA256 = "38cf82acc668753a42ce57e1720c5acc5c20a23fce176020c03f1d9baca0f6f7"
)

var (
	//go:embed GOVERNANCE.md
	governanceMD []byte

	//go:embed contract-v1.json
	contractV1JSON []byte

	//go:embed lsb1-vectors.json
	lsb1VectorsJSON []byte

	//go:embed VERSION
	versionNote []byte
)

// Governance returns a copy of the pinned GOVERNANCE.md file.
func Governance() []byte { return bytes.Clone(governanceMD) }

// ContractV1 returns a copy of the pinned contract-v1.json manifest.
func ContractV1() []byte { return bytes.Clone(contractV1JSON) }

// LSB1Vectors returns a copy of the pinned lsb1-vectors.json test vectors.
func LSB1Vectors() []byte { return bytes.Clone(lsb1VectorsJSON) }

// VersionNote returns a copy of the VERSION provenance note.
func VersionNote() []byte { return bytes.Clone(versionNote) }
