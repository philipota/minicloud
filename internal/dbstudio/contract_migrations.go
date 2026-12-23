package dbstudio

import "github.com/philipota/minicloud/internal/dbstudio/contract"

var bridgeSchemaRE = contract.BridgeSchemaRE

// MigrationSQL returns the PostgreSQL DDL for the LibreDB governance contract
// v1 in schema. The schema name is restricted to a safe lowercase identifier.
func MigrationSQL(schema string) (string, error) {
	return contract.MigrationSQL(schema)
}
