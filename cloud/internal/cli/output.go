package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

type Table struct {
	Columns []string
	Rows    [][]string
}

func WriteOutput(w io.Writer, format string, value any, table *Table) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(value)
	case "table":
		if table == nil {
			return fmt.Errorf("sortie table indisponible")
		}
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		if _, err := fmt.Fprintln(tw, strings.Join(table.Columns, "\t")); err != nil {
			return err
		}
		for _, row := range table.Rows {
			if _, err := fmt.Fprintln(tw, strings.Join(row, "\t")); err != nil {
				return err
			}
		}
		return tw.Flush()
	case "tsv":
		if table == nil {
			return fmt.Errorf("sortie tsv indisponible")
		}
		if _, err := fmt.Fprintln(w, strings.Join(table.Columns, "\t")); err != nil {
			return err
		}
		for _, row := range table.Rows {
			if _, err := fmt.Fprintln(w, strings.Join(row, "\t")); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("format de sortie inconnu: %s", format)
	}
}
