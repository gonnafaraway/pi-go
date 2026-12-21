package replica

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

type Column struct {
	Type        string  `json:"type"`
	Optional    bool    `json:"optional,omitempty"`
	Default     any     `json:"default,omitempty"`
	Version     int64   `json:"version,omitempty"`
	Fingerprint *string `json:"fingerprint,omitempty"`
	Host        string  `json:"host,omitempty"`
}

type Schema struct {
	Table       string              `json:"table"`
	Version     int64               `json:"version"`
	State       string              `json:"state"`
	Key         []string            `json:"key"`
	Columns     map[string]Column   `json:"columns"`
	Fingerprint string              `json:"fingerprint"`
	Indexes     map[string][]string `json:"indexes,omitempty"`
}

// Row stores the recorded schema version of the row and of each JSON cell.
// A missing field is distinct from a JSON cell containing null.
type Row struct {
	Values   map[string]any   `json:"row"`
	Version  int64            `json:"version"`
	Versions map[string]int64 `json:"columns"`
}

type table struct {
	Schema
	rows map[string]Row
}

type tableSet map[string]*table

var (
	tableName  = regexp.MustCompile(`^[a-z0-9@/._-]+:[a-z0-9@/._-]+$`)
	indexName  = regexp.MustCompile(`^[a-z0-9_]+$`)
	columnName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	hostName   = regexp.MustCompile(`^[a-z0-9@/._-]+$`)
)

func detached[T any](value T) T {
	var copyValue T
	data, _ := json.Marshal(value)
	_ = json.Unmarshal(data, &copyValue)
	return copyValue
}

// Schema and Row return detached copies of the latest published state.
func (r *Replica) Schema(name string) (Schema, bool) {
	s := r.read()
	if s == nil || s.tables[name] == nil {
		return Schema{}, false
	}
	return detached(s.tables[name].Schema), true
}

func (r *Replica) Row(name string, key ...any) (Row, bool) {
	s := r.read()
	if s == nil || s.tables[name] == nil {
		return Row{}, false
	}
	data, err := json.Marshal(key)
	if err != nil {
		return Row{}, false
	}
	row, ok := s.tables[name].rows[string(data)]
	if !ok {
		return Row{}, false
	}
	return detached(row), true
}

func (c Column) accepts(v any) bool {
	switch c.Type {
	case "str":
		_, ok := v.(string)
		return ok
	case "bool":
		_, ok := v.(bool)
		return ok
	case "num", "int":
		n, ok := v.(float64)
		return ok && !math.IsNaN(n) && !math.IsInf(n, 0) &&
			(c.Type == "num" || n == math.Trunc(n) && math.Abs(n) <= chord.MaxSafeInteger)
	case "json":
		return true
	}
	return false
}

func (c Column) valid() bool {
	if c.Host != "" && (!hostName.MatchString(c.Host) || c.Type != "str" || c.Optional || c.Default != nil) {
		return false
	}
	if c.Type == "json" {
		return positive(c.Version) && c.Fingerprint != nil && c.Default == nil
	}
	if c.Version != 0 || c.Fingerprint != nil {
		return false
	}
	switch c.Type {
	case "str", "int", "num", "bool":
		return c.Default == nil || !c.Optional && c.accepts(c.Default)
	}
	return false
}

func (s Schema) validKeys(names []string, index bool) bool {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		col := s.Columns[name]
		allowed := col.Type == "int" || col.Type == "str" || index && col.Type == "bool"
		if seen[name] || col.Optional || !allowed {
			return false
		}
		seen[name] = true
	}
	return len(names) > 0
}

func (s Schema) validate() error {
	if !tableName.MatchString(s.Table) || !positive(s.Version) || s.State != "ready" && s.State != "migrating" ||
		!s.validKeys(s.Key, false) {
		return errors.New("invalid Chord table or primary key")
	}
	folded := map[string]bool{}
	host := false
	for name, c := range s.Columns {
		key := strings.ToLower(name)
		if folded[key] || !columnName.MatchString(name) || !c.valid() || c.Host != "" && host {
			return fmt.Errorf("invalid column %q", name)
		}
		folded[key] = true
		host = host || c.Host != ""
	}
	return nil
}

func (t *table) clone() *table {
	c := *t
	c.rows = maps.Clone(t.rows)
	c.Columns = maps.Clone(t.Columns)
	c.Key = slices.Clone(t.Key)
	c.Indexes = maps.Clone(t.Indexes)
	return &c
}

func (t *table) key(values map[string]any) (string, error) {
	parts := make([]any, len(t.Key))
	for i, name := range t.Key {
		value := values[name]
		if !t.Columns[name].accepts(value) {
			return "", fmt.Errorf("invalid key column %q", name)
		}
		if n, ok := value.(float64); ok && n == 0 {
			value = float64(0)
		}
		parts[i] = value
	}
	encoded, err := json.Marshal(parts)
	return string(encoded), err
}

func (t *table) validateRow(row Row) error {
	if !positive(row.Version) || row.Version > t.Version || row.Versions == nil {
		return errors.New("invalid table row version")
	}
	for name := range row.Values {
		if _, ok := t.Columns[name]; !ok {
			return fmt.Errorf("unknown column %q", name)
		}
	}
	for name, v := range row.Versions {
		_, present := row.Values[name]
		c := t.Columns[name]
		if !present || c.Type != "json" || !positive(v) || v > c.Version {
			return fmt.Errorf("invalid JSON cell version for %q", name)
		}
	}
	for name, c := range t.Columns {
		v, present := row.Values[name]
		if !present && !c.Optional || present && (!c.accepts(v) || c.Type == "json" && row.Versions[name] == 0) {
			return fmt.Errorf("invalid or missing column %q", name)
		}
	}
	return nil
}
