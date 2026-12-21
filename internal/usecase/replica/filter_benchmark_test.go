package replica

import "testing"

// Include compiling the operand list once per scan, as in updateWhere.
func BenchmarkInArrayScan(b *testing.B) {
	s := Schema{Columns: map[string]Column{"n": {Type: "int"}}}
	keys := make([]any, 512)
	for i := range keys {
		keys[i] = float64(i * 4)
	}
	condition := map[string]any{"inArray": []any{"n", keys}}
	rows := make([]Row, 4096)
	for i := range rows {
		rows[i] = Row{Values: map[string]any{"n": float64(i)}}
	}
	b.ReportAllocs()
	for b.Loop() {
		match, err := s.where(condition, 0)
		if err != nil {
			b.Fatal(err)
		}
		count := 0
		for _, row := range rows {
			if match(row) == yes {
				count++
			}
		}
		if count != len(keys) {
			b.Fatal(count)
		}
	}
}
