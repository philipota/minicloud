package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestOutputJSONTableTSV(t *testing.T) {
	value := map[string]any{"uid": "u1", "name": "Alice"}
	table := &Table{Columns: []string{"UID", "NAME"}, Rows: [][]string{{"u1", "Alice"}}}

	var jsonBuf bytes.Buffer
	if err := WriteOutput(&jsonBuf, "json", value, table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jsonBuf.String(), "\"uid\": \"u1\"") {
		t.Fatalf("json=%s", jsonBuf.String())
	}

	var tableBuf bytes.Buffer
	if err := WriteOutput(&tableBuf, "table", value, table); err != nil {
		t.Fatal(err)
	}
	out := tableBuf.String()
	if !strings.Contains(out, "UID") || !strings.Contains(out, "NAME") || !strings.Contains(out, "u1") || !strings.Contains(out, "Alice") {
		t.Fatalf("table=%s", out)
	}

	var tsvBuf bytes.Buffer
	if err := WriteOutput(&tsvBuf, "tsv", value, table); err != nil {
		t.Fatal(err)
	}
	if tsvBuf.String() != "UID\tNAME\nu1\tAlice\n" {
		t.Fatalf("tsv=%q", tsvBuf.String())
	}
	if err := WriteOutput(&bytes.Buffer{}, "yaml", value, table); err == nil {
		t.Fatal("expected unsupported output error")
	}
}
