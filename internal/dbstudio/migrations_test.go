package dbstudio

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/dbstudio/contract"
)

type manifestV1 struct {
	ContractVersion int              `json:"contractVersion"`
	Schema          string           `json:"schema"`
	ViewOptions     map[string]bool  `json:"viewOptions"`
	Notification    manifestNotifyV1 `json:"notification"`
	Objects         []manifestObjV1  `json:"objects"`
}

type manifestNotifyV1 struct {
	Channel        string   `json:"channel"`
	PayloadVersion int      `json:"payloadVersion"`
	Kinds          []string `json:"kinds"`
}

type manifestObjV1 struct {
	Name        string               `json:"name"`
	Kind        string               `json:"kind"`
	CheckOption *string              `json:"checkOption"`
	Where       *string              `json:"where"`
	PrimaryKey  []string             `json:"primaryKey"`
	Columns     []manifestColumnV1   `json:"columns"`
	Constraints []manifestConstraint `json:"constraints"`
	Grants      map[string][]string  `json:"grants"`
}

type manifestColumnV1 struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable"`
	Default  *string `json:"default"`
	Check    *struct {
		SQL string `json:"sql"`
	} `json:"check"`
}

type manifestConstraint struct {
	Name  string `json:"name"`
	Check string `json:"check"`
}

func loadManifestV1(t *testing.T) manifestV1 {
	t.Helper()
	var manifest manifestV1
	if err := json.Unmarshal(contract.ContractV1(), &manifest); err != nil {
		t.Fatalf("parse embedded contract-v1.json: %v", err)
	}
	return manifest
}

func TestMigrationSQLContractV1(t *testing.T) {
	sql, err := MigrationSQL("bridge")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"CREATE SCHEMA IF NOT EXISTS \"bridge\"",
		"\"bridge\".connections_v1",
		"\"bridge\".grants_v1",
		"\"bridge\".settings_v1",
		"\"bridge\".session_revocations_v1",
		"\"bridge\".seal_canary_v1",
		"\"bridge\".query_events_v1",
		"\"bridge\".studio_instances_v1",
		"\"bridge\".trim_query_events",
		"CREATE TRIGGER connection_notify",
		"CREATE TRIGGER grant_notify",
		"SECURITY DEFINER",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration SQL missing %q", want)
		}
	}
	if _, err := MigrationSQL("Bad-Schema"); err == nil {
		t.Fatal("expected invalid schema rejection")
	}
}

func TestMigrationSQLConformsToManifest(t *testing.T) {
	manifest := loadManifestV1(t)
	sql, err := MigrationSQL(manifest.Schema)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("objects and columns", func(t *testing.T) {
		for _, object := range manifest.Objects {
			if !hasQualifiedObject(sql, manifest.Schema, object.Name) {
				t.Errorf("migration SQL missing object %q.%q", manifest.Schema, object.Name)
			}
			if object.Kind != "view" && object.Kind != "table" {
				continue
			}
			definition := objectDefinition(t, sql, manifest.Schema, object.Name, object.Kind)
			for _, column := range object.Columns {
				if !hasIdentifier(definition, column.Name) {
					t.Errorf("%s %q definition missing column %q", object.Kind, object.Name, column.Name)
				}
			}
			if object.Kind == "view" && object.CheckOption != nil {
				if got := normalizeSQL(definition); !strings.Contains(got, "check_option = "+*object.CheckOption) {
					t.Errorf("view %q definition missing check_option = %s", object.Name, *object.CheckOption)
				}
			}
		}
	})

	t.Run("view defaults", func(t *testing.T) {
		want := map[string]string{}
		for _, object := range manifest.Objects {
			if object.Kind != "view" {
				continue
			}
			for _, column := range object.Columns {
				if column.Default != nil {
					want[object.Name+"."+column.Name] = strings.TrimSpace(*column.Default)
				}
			}
		}
		got := parseViewDefaults(t, sql, manifest.Schema)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("view defaults = %v, want %v", got, want)
		}
	})

	t.Run("table checks and constraints", func(t *testing.T) {
		for _, object := range manifest.Objects {
			if object.Kind != "table" {
				continue
			}
			definition := objectDefinition(t, sql, manifest.Schema, object.Name, object.Kind)
			normalized := normalizeSQL(definition)
			for _, column := range object.Columns {
				if column.Check == nil || strings.TrimSpace(column.Check.SQL) == "" {
					continue
				}
				check := normalizeSQL(column.Check.SQL)
				if !strings.Contains(normalized, check) {
					t.Errorf("table %q column %q missing check %q", object.Name, column.Name, column.Check.SQL)
				}
			}
			for _, constraint := range object.Constraints {
				if !hasIdentifier(definition, constraint.Name) {
					t.Errorf("table %q missing constraint %q", object.Name, constraint.Name)
				}
				if !strings.Contains(normalized, normalizeSQL(constraint.Check)) {
					t.Errorf("table %q constraint %q missing check %q", object.Name, constraint.Name, constraint.Check)
				}
			}
		}
	})

	t.Run("grants", func(t *testing.T) {
		actual := parseGrants(t, sql, manifest.Schema)
		for _, object := range manifest.Objects {
			want := map[string]map[string]bool{}
			for role, privileges := range object.Grants {
				set := map[string]bool{}
				for _, privilege := range privileges {
					privilege = strings.ToUpper(strings.TrimSpace(privilege))
					if privilege != "" {
						set[privilege] = true
					}
				}
				if len(set) > 0 {
					want[role] = set
				}
			}
			got := actual[object.Name]
			if !reflect.DeepEqual(got, want) {
				t.Errorf("grants on %q = %v, want %v", object.Name, got, want)
			}
		}
	})

	t.Run("notifications", func(t *testing.T) {
		channel := manifest.Notification.Channel
		if channel == "" {
			t.Fatal("manifest notification channel is empty")
		}
		notifyFunction := regexp.MustCompile(
			`CREATE\s+OR\s+REPLACE\s+FUNCTION\s+"` + regexp.QuoteMeta(manifest.Schema) +
				`"\.notify_bridge\(\)[\s\S]*?\$\$[\s\S]*?\$\$`,
		).FindString(sql)
		if notifyFunction == "" {
			t.Fatal("migration SQL missing notify_bridge trigger function")
		}
		pgNotify := regexp.MustCompile(`pg_notify\s*\(\s*'` + regexp.QuoteMeta(channel) + `'`)
		if !pgNotify.MatchString(notifyFunction) {
			t.Errorf("notify_bridge does not call pg_notify('%s', ...)", channel)
		}

		used := map[string]bool{}
		triggerRE := regexp.MustCompile(
			`CREATE\s+TRIGGER\b[^;]*?notify_bridge\('([A-Za-z0-9_]+)'\)`,
		)
		for _, match := range triggerRE.FindAllStringSubmatch(sql, -1) {
			used[match[1]] = true
		}
		want := map[string]bool{}
		for _, kind := range manifest.Notification.Kinds {
			want[kind] = true
			trigger := regexp.MustCompile(
				`CREATE\s+TRIGGER\b[^;]*?EXECUTE\s+FUNCTION\s+"` + regexp.QuoteMeta(manifest.Schema) +
					`"\.notify_bridge\('` + regexp.QuoteMeta(kind) + `'\)\s*;`,
			)
			if !trigger.MatchString(sql) {
				t.Errorf("migration SQL missing notify trigger for kind %q", kind)
			}
		}
		if !reflect.DeepEqual(used, want) {
			t.Errorf("notify trigger kinds = %v, want %v", used, want)
		}
	})
}

func hasIdentifier(text, identifier string) bool {
	pattern := `(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(identifier) + `([^A-Za-z0-9_]|$)`
	return regexp.MustCompile(pattern).MatchString(text)
}

func hasQualifiedObject(sql, schema, name string) bool {
	pattern := `"` + regexp.QuoteMeta(schema) + `"\.` + regexp.QuoteMeta(name) + `([^A-Za-z0-9_]|$)`
	return regexp.MustCompile(pattern).MatchString(sql)
}

func objectDefinition(t *testing.T, sql, schema, name, kind string) string {
	t.Helper()
	qualified := `"` + regexp.QuoteMeta(schema) + `"\.` + regexp.QuoteMeta(name)
	var pattern string
	switch kind {
	case "table":
		pattern = `CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+` + qualified + `\s*\(`
	case "view":
		pattern = `CREATE\s+OR\s+REPLACE\s+VIEW\s+` + qualified + `\b`
	default:
		t.Fatalf("unsupported manifest object kind %q", kind)
	}
	location := regexp.MustCompile(pattern).FindStringIndex(sql)
	if location == nil {
		t.Fatalf("migration SQL missing %s definition for %q", kind, name)
	}
	rest := sql[location[0]:]
	end := strings.IndexByte(rest, ';')
	if end < 0 {
		t.Fatalf("unterminated %s definition for %q", kind, name)
	}
	return rest[:end]
}

func normalizeSQL(sql string) string {
	return strings.Join(strings.Fields(sql), " ")
}

func parseViewDefaults(t *testing.T, sql, schema string) map[string]string {
	t.Helper()
	pattern := regexp.MustCompile(
		`ALTER\s+VIEW\s+"` + regexp.QuoteMeta(schema) +
			`"\.([A-Za-z_][A-Za-z0-9_]*)\s+ALTER\s+COLUMN\s+([A-Za-z_][A-Za-z0-9_]*)\s+SET\s+DEFAULT\s+([^;]+);`,
	)
	defaults := map[string]string{}
	for _, match := range pattern.FindAllStringSubmatch(sql, -1) {
		defaults[match[1]+"."+match[2]] = strings.TrimSpace(match[3])
	}
	return defaults
}

func parseGrants(t *testing.T, sql, schema string) map[string]map[string]map[string]bool {
	t.Helper()
	grantRE := regexp.MustCompile(`(?m)^\s*GRANT\s+([A-Z, ]+?)\s+ON\s+([^\n;]+?)\s+TO\s+([^\n;]+);\s*$`)
	functionArgsRE := regexp.MustCompile(`\s*\([^)]*\)\s*$`)
	grants := map[string]map[string]map[string]bool{}
	matches := grantRE.FindAllStringSubmatch(sql, -1)
	if len(matches) == 0 {
		t.Fatal("migration SQL has no GRANT statements")
	}
	for _, match := range matches {
		target := strings.TrimSpace(match[2])
		if strings.HasPrefix(target, "SCHEMA ") {
			continue
		}
		target = strings.TrimPrefix(target, "FUNCTION ")
		target = functionArgsRE.ReplaceAllString(target, "")

		privileges := splitCSV(match[1])
		roles := splitCSV(match[3])
		for i := range privileges {
			privileges[i] = strings.ToUpper(privileges[i])
		}
		for _, rawObject := range strings.Split(target, ",") {
			object := strings.TrimSpace(rawObject)
			object = strings.TrimPrefix(object, `"`+schema+`".`)
			if object == "" {
				continue
			}
			if grants[object] == nil {
				grants[object] = map[string]map[string]bool{}
			}
			for _, role := range roles {
				if grants[object][role] == nil {
					grants[object][role] = map[string]bool{}
				}
				for _, privilege := range privileges {
					grants[object][role][privilege] = true
				}
			}
		}
	}
	return grants
}

func splitCSV(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
