package replica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

type mutation struct {
	Key      map[string]any   `json:"key"`
	Set      map[string]any   `json:"set"`
	Versions map[string]int64 `json:"columns"`
	Version  *int64           `json:"version"`
	Count    *int64           `json:"count"`
	Where    any              `json:"where"`
}

func (t *table) mutate(ctx context.Context, kind string, raw json.RawMessage) error {
	var m mutation
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if m.Count == nil || *m.Count < 0 || *m.Count > chord.MaxSafeInteger {
		return errors.New("invalid write count")
	}
	var assignments map[string]expression
	if strings.HasPrefix(kind, "update") {
		var err error
		assignments, err = t.compileSet(&m)
		if err != nil {
			return err
		}
	}
	var count int64
	apply := func(key string, row Row) error {
		count++
		if assignments == nil {
			delete(t.rows, key)
			return nil
		}
		updated, err := t.updated(row, &m, assignments)
		if err != nil {
			return err
		}
		t.rows[key] = updated
		return nil
	}
	if strings.HasSuffix(kind, "Where") {
		check, err := t.where(m.Where, 0)
		if err != nil {
			return err
		}
		for id, row := range t.rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if check(row) == yes {
				if err := apply(id, row); err != nil {
					return err
				}
			}
		}
	} else {
		if len(m.Key) != len(t.Key) {
			return errors.New("invalid key size")
		}
		key, err := t.key(m.Key)
		if err != nil {
			return err
		}
		if row, ok := t.rows[key]; ok {
			if err := apply(key, row); err != nil {
				return err
			}
		}
	}
	if count != *m.Count {
		return fmt.Errorf("%s changed %d rows, expected %d", kind, count, *m.Count)
	}
	return nil
}

func (t *table) compileSet(m *mutation) (map[string]expression, error) {
	if len(m.Set) == 0 || m.Versions == nil || m.Version != nil && !positive(*m.Version) {
		return nil, errExpression
	}
	expressions := make(map[string]expression, len(m.Set))
	for name, raw := range m.Set {
		column, ok := t.Columns[name]
		if !ok || slices.Contains(t.Key, name) {
			return nil, fmt.Errorf("cannot update column %q", name)
		}
		if v, specified := m.Versions[name]; specified && (!positive(v) || v > column.Version) {
			return nil, errExpression
		}
		expr, err := t.expression(raw, column, 0)
		if err != nil {
			return nil, err
		}
		if expr.nullable && !column.Optional {
			return nil, errExpression
		}
		expressions[name] = expr.eval
	}
	return expressions, nil
}

func (t *table) updated(before Row, m *mutation, set map[string]expression) (Row, error) {
	row := Row{Values: maps.Clone(before.Values), Versions: maps.Clone(before.Versions), Version: before.Version}
	for name, expr := range set {
		value, err := expr(before)
		if err != nil {
			return Row{}, err
		}
		c := t.Columns[name]
		if value == nil {
			if !c.Optional {
				return Row{}, fmt.Errorf("cannot clear required column %q", name)
			}
			delete(row.Values, name)
			delete(row.Versions, name)
			continue
		}
		if c.Type == "json" {
			cell, ok := value.(jsonCell)
			if !ok {
				return Row{}, errExpression
			}
			value = cell.value
			version := m.Versions[name]
			if version == 0 {
				version = c.Version
			}
			row.Versions[name] = version
		} else if !c.accepts(value) {
			return Row{}, fmt.Errorf("invalid update value for %q", name)
		}
		row.Values[name] = value
	}
	if m.Version != nil {
		row.Version = *m.Version
	}
	return row, nil
}
