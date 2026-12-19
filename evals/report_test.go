package evals

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"testing"
)

func TestUpstreamComparison(t *testing.T) {
	// Generated using plan.ts and report.ts from earendil-works/pi b26feb7.
	data, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Discovered    json.RawMessage
		Tasks, Report any
		Observations  []Observation
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	cases, err := Discover(fixture.Discovered)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := Plan(cases, "local/test", 2)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Summarize("sample", tasks, fixture.Observations)
	if err != nil {
		t.Fatal(err)
	}
	check := func(actual, expected any) {
		t.Helper()
		data, err := json.Marshal(actual)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err = json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(decoded, expected) {
			t.Fatalf("unexpected result %s", data)
		}
	}
	check(tasks, fixture.Tasks)
	check(report, fixture.Report)
}

func TestFailureAndCancellation(t *testing.T) {
	tasks, err := Plan([]Case{{EvalSet: "demo", CaseID: "one"}}, "test/demo", 2)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	i := 0
	rows, err := Execute(ctx, tasks, func(context.Context, Task) (Result, error) {
		i++
		switch i {
		case 1:
			return Result{}, errors.New("runner unavailable")
		case 2:
			return Result{Outcome: "scored", Score: new(math.NaN())}, nil
		default:
			cancel()
			return Result{Outcome: "scored", Score: new(1.0)}, nil
		}
	})
	if !errors.Is(err, context.Canceled) || len(rows) != 3 || rows[0].Outcome != "errored" ||
		rows[1].Outcome != "errored" {
		t.Fatal(rows, err)
	}
	report, err := Summarize("", tasks, rows)
	if err != nil || len(report.BlockedPairs) != 2 || report.Comparisons[0].Lift != nil {
		t.Fatal(report, err)
	}
}

func TestInvalidDiscovery(t *testing.T) {
	for _, s := range []string{"null", "{}", `[{"name":"x","file":"a"}]`, `[{"name":"a > b","file":"a"},{"name":"a > b","file":"b"}]`} {
		if _, err := Discover([]byte(s)); err == nil {
			t.Fatal(s)
		}
	}
	if _, err := Plan(nil, "local", 2); err == nil {
		t.Fatal("missing provider")
	}
	if _, err := Plan(nil, "test/demo", 0); err == nil {
		t.Fatal("invalid repetition count")
	}
}
