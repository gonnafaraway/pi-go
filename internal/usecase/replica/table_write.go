package replica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type tableEdit struct {
	Kind   string `json:"kind"`
	From   string `json:"from"`
	To     string `json:"to"`
	Name   string `json:"name"`
	Column Column `json:"column"`
}

func (ts tableSet) apply(ctx context.Context, previous tableSet, kind string, raw json.RawMessage) error {
	var w struct {
		Table       string    `json:"table"`
		Fingerprint *string   `json:"fingerprint"`
		Name        string    `json:"name"`
		Version     int64     `json:"version"`
		Edit        tableEdit `json:"edit"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	t := ts[w.Table]
	if t != nil && t == previous[w.Table] {
		t = t.clone()
		ts[w.Table] = t
	}
	if kind == "table" {
		if w.Fingerprint == nil {
			return errors.New("missing table fingerprint")
		}
		var def Schema
		if err := json.Unmarshal(raw, &def); err != nil {
			return err
		}
		if err := def.validate(); err != nil {
			return err
		}
		if t == nil {
			t = &table{rows: make(map[string]Row)}
			ts[w.Table] = t
		} else if !slices.Equal(t.Key, def.Key) || def.Version < t.Version {
			return errors.New("incompatible table definition")
		}
		def.Indexes = t.Indexes
		if def.Indexes == nil {
			def.Indexes = make(map[string][]string)
		}
		for _, fields := range def.Indexes {
			if !def.validKeys(fields, true) {
				return errors.New("table definition invalidates an index")
			}
		}
		t.Schema = def
		for _, row := range t.rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := t.validateRow(row); err != nil {
				return err
			}
		}
		return nil
	}
	if t == nil {
		return fmt.Errorf("unknown table %q", w.Table)
	}
	switch kind {
	case "put":
		var row Row
		if err := json.Unmarshal(raw, &row); err != nil {
			return err
		}
		if err := t.validateRow(row); err != nil {
			return err
		}
		key, err := t.key(row.Values)
		if err != nil {
			return err
		}
		t.rows[key] = row
	case "index":
		var index struct{ Columns []string }
		if err := json.Unmarshal(raw, &index); err != nil {
			return err
		}
		if !indexName.MatchString(w.Name) || t.Indexes[w.Name] != nil || !t.validKeys(index.Columns, true) {
			return errors.New("invalid or duplicate index")
		}
		t.Indexes[w.Name] = index.Columns
	case "dropIndex":
		if t.Indexes[w.Name] == nil {
			return errors.New("unknown index")
		}
		delete(t.Indexes, w.Name)
	case "update", "delete", "updateWhere", "deleteWhere":
		return t.mutate(ctx, kind, raw)
	case "alter":
		return t.alter(ctx, w.Version, w.Edit)
	default:
		return fmt.Errorf("unsupported store write %q", kind)
	}
	return nil
}

func (t *table) fresh(name string) bool {
	if !columnName.MatchString(name) {
		return false
	}
	for old := range t.Columns {
		if strings.EqualFold(name, old) {
			return false
		}
	}
	return true
}

func (t *table) indexed(name string) bool {
	for _, fields := range t.Indexes {
		if slices.Contains(fields, name) {
			return true
		}
	}
	return slices.Contains(t.Key, name)
}

func renameField(fields []string, from, to string) []string {
	if i := slices.Index(fields, from); i >= 0 {
		fields = slices.Clone(fields)
		fields[i] = to
	}
	return fields
}

func (t *table) alter(ctx context.Context, version int64, edit tableEdit) error {
	if version != t.Version && version != t.Version+1 {
		return errors.New("invalid migration version")
	}
	_, exists := t.Columns[edit.Name]
	switch edit.Kind {
	case "rename":
		c, found := t.Columns[edit.From]
		if !found || !t.fresh(edit.To) {
			return errors.New("invalid column rename")
		}
		delete(t.Columns, edit.From)
		t.Columns[edit.To] = c
		t.Key = renameField(t.Key, edit.From, edit.To)
		for name, fields := range t.Indexes {
			t.Indexes[name] = renameField(fields, edit.From, edit.To)
		}
	case "drop":
		if !exists || t.indexed(edit.Name) {
			return errors.New("cannot drop missing or indexed column")
		}
		delete(t.Columns, edit.Name)
	case "add":
		if !t.fresh(edit.Name) || !edit.Column.Optional && edit.Column.Default == nil {
			return errors.New("new column needs a default or optional flag")
		}
		t.Columns[edit.Name] = edit.Column
	case "json":
		if t.Columns[edit.Name].Type != "json" || edit.Column.Type != "json" {
			return errors.New("expected JSON column")
		}
		t.Columns[edit.Name] = edit.Column
		return t.validate()
	default:
		return errors.New("unknown table migration")
	}
	if err := t.validate(); err != nil {
		return err
	}
	for id, row := range t.rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		row.Values = maps.Clone(row.Values)
		row.Versions = maps.Clone(row.Versions)
		switch edit.Kind {
		case "rename":
			if v, ok := row.Values[edit.From]; ok {
				row.Values[edit.To] = v
				delete(row.Values, edit.From)
			}
			if v, ok := row.Versions[edit.From]; ok {
				row.Versions[edit.To] = v
				delete(row.Versions, edit.From)
			}
		case "drop":
			delete(row.Values, edit.Name)
			delete(row.Versions, edit.Name)
		case "add":
			if edit.Column.Default != nil {
				row.Values[edit.Name] = edit.Column.Default
			}
		}
		t.rows[id] = row
	}
	return nil
}
