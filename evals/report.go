package evals

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
)

type Result struct {
	Outcome          string   `json:"outcome"`
	Score            *float64 `json:"score,omitempty"`
	InputTokens      *float64 `json:"inputTokens,omitempty"`
	OutputTokens     *float64 `json:"outputTokens,omitempty"`
	CacheReadTokens  *float64 `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens *float64 `json:"cacheWriteTokens,omitempty"`
	TotalTokens      *float64 `json:"totalTokens,omitempty"`
	ToolCalls        *float64 `json:"toolCalls,omitempty"`
	TotalMS          *float64 `json:"totalMs,omitempty"`
	EstimatedCostUSD *float64 `json:"estimatedCostUsd,omitempty"`
}

func (r Result) validate() error {
	switch r.Outcome {
	case "scored":
		if r.Score == nil || *r.Score > 1 {
			return errors.New("expected score between zero and one")
		}
	case "errored", "skipped", "pending", "unscored":
	default:
		return errors.New("unknown outcome")
	}
	for _, v := range []*float64{
		r.Score, r.InputTokens,
		r.OutputTokens,
		r.CacheReadTokens,
		r.CacheWriteTokens,
		r.TotalTokens,
		r.ToolCalls,
		r.TotalMS,
		r.EstimatedCostUSD,
	} {
		if v != nil && (*v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return errors.New("invalid score or metric")
		}
	}
	return nil
}

type Observation struct {
	Run
	Result
}
type Summary struct {
	EligiblePairs int      `json:"eligiblePairs"`
	ControlMean   *float64 `json:"controlMean"`
	TreatmentMean *float64 `json:"treatmentMean"`
	MeanDelta     *float64 `json:"meanDelta"`
}
type Comparison struct {
	EvalSet           string   `json:"evalSet"`
	TotalPairs        int      `json:"totalPairs"`
	EligiblePairs     int      `json:"eligiblePairs"`
	BlockedPairs      int      `json:"blockedPairs"`
	ControlPassRate   *float64 `json:"controlPassRate"`
	TreatmentPassRate *float64 `json:"treatmentPassRate"`
	Lift              *float64 `json:"lift"`
	Flags             []string `json:"flags"`
	TotalTokens       Summary  `json:"totalTokens"`
	ToolCalls         Summary  `json:"toolCalls"`
	TotalMS           Summary  `json:"totalMs"`
	EstimatedCostUSD  Summary  `json:"estimatedCostUsd"`
}
type Total struct {
	AvailableRuns int      `json:"availableRuns"`
	Total         *float64 `json:"total"`
}

func (t *Total) add(v *float64) {
	if v == nil {
		return
	}
	if t.Total == nil {
		t.Total = new(float64)
	}
	*t.Total += *v
	t.AvailableRuns++
}

type Totals struct {
	Variant          string `json:"variant"`
	Runs             int    `json:"runs"`
	InputTokens      Total  `json:"inputTokens"`
	OutputTokens     Total  `json:"outputTokens"`
	CacheReadTokens  Total  `json:"cacheReadTokens"`
	CacheWriteTokens Total  `json:"cacheWriteTokens"`
	TotalTokens      Total  `json:"totalTokens"`
	ToolCalls        Total  `json:"toolCalls"`
	TotalMS          Total  `json:"totalMs"`
	EstimatedCostUSD Total  `json:"estimatedCostUsd"`
}
type Blocked struct {
	Identity
	Reasons []string `json:"reasons"`
}
type Report struct {
	SchemaVersion     int          `json:"schemaVersion"`
	ProtocolDigest    string       `json:"protocolDigest"`
	Control           string       `json:"control"`
	Treatment         string       `json:"treatment"`
	Comparisons       []Comparison `json:"comparisons"`
	BlockedPairs      []Blocked    `json:"blockedPairs"`
	OperationalTotals [2]Totals    `json:"operationalTotals"`
}

type pair [2]Result

func difference(t, c float64) *float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(t-c, 'g', 15, 64), 64)
	return &v
}

func metric(pairs []pair, get func(Result) *float64) Summary {
	var n int
	var a, b float64
	for _, p := range pairs {
		x, y := get(p[0]), get(p[1])
		if x != nil && y != nil {
			a += *x
			b += *y
			n++
		}
	}
	if n == 0 {
		return Summary{}
	}
	a /= float64(n)
	b /= float64(n)
	return Summary{n, &a, &b, difference(b, a)}
}

func compare(name string, total int, pairs []pair, flaky bool) Comparison {
	c := Comparison{
		EvalSet:       name,
		TotalPairs:    total,
		EligiblePairs: len(pairs),
		BlockedPairs:  total - len(pairs),
		Flags:         []string{},
	}
	if total == len(pairs) && total > 0 {
		var pass [2]float64
		for _, p := range pairs {
			for i, r := range p {
				if *r.Score >= 1 {
					pass[i]++
				}
			}
		}
		a, b := pass[0]/float64(total), pass[1]/float64(total)
		c.ControlPassRate = &a
		c.TreatmentPassRate = &b
		c.Lift = difference(b, a)
		if a == b {
			c.Flags = append(c.Flags, "no-lift")
		}
		if b < a {
			c.Flags = append(c.Flags, "negative-delta")
		}
		if a == 1 {
			c.Flags = append(c.Flags, "control-saturated")
		}
		if b == 1 {
			c.Flags = append(c.Flags, "treatment-saturated")
		}
	}
	if flaky {
		c.Flags = append(c.Flags, "flaky")
	}
	c.TotalTokens = metric(pairs, func(r Result) *float64 { return r.TotalTokens })
	c.ToolCalls = metric(pairs, func(r Result) *float64 { return r.ToolCalls })
	c.TotalMS = metric(pairs, func(r Result) *float64 { return r.TotalMS })
	c.EstimatedCostUSD = metric(pairs, func(r Result) *float64 { return r.EstimatedCostUSD })
	return c
}

func Summarize(digest string, tasks []Task, observations []Observation) (Report, error) {
	report := Report{
		SchemaVersion:     3,
		ProtocolDigest:    digest,
		Control:           Control,
		Treatment:         Treatment,
		Comparisons:       []Comparison{},
		BlockedPairs:      []Blocked{},
		OperationalTotals: [2]Totals{{Variant: Control}, {Variant: Treatment}},
	}
	ids := map[Identity]bool{}
	expected := map[Run]int{}
	actual := map[Run][]Result{}
	variants := []string{Control, Treatment}
	for _, t := range tasks {
		if !slices.Contains(variants, t.Variant) {
			return Report{}, errors.New("invalid planned variant")
		}
		expected[t.Run]++
		ids[t.Identity] = true
	}
	for _, o := range observations {
		i := slices.Index(variants, o.Variant)
		if i < 0 {
			return Report{}, errors.New("invalid observed variant")
		}
		if err := o.validate(); err != nil {
			return Report{}, err
		}
		actual[o.Run] = append(actual[o.Run], o.Result)
		ids[o.Identity] = true
		t := &report.OperationalTotals[i]
		t.Runs++
		t.InputTokens.add(o.InputTokens)
		t.OutputTokens.add(o.OutputTokens)
		t.CacheReadTokens.add(o.CacheReadTokens)
		t.CacheWriteTokens.add(o.CacheWriteTokens)
		t.TotalTokens.add(o.TotalTokens)
		t.ToolCalls.add(o.ToolCalls)
		t.TotalMS.add(o.TotalMS)
		t.EstimatedCostUSD.add(o.EstimatedCostUSD)
	}
	ordered := slices.SortedFunc(maps.Keys(ids), func(a, b Identity) int {
		return cmp.Or(
			cmp.Compare(a.EvalSet, b.EvalSet),
			cmp.Compare(a.CaseID, b.CaseID),
			cmp.Compare(a.Model, b.Model),
			cmp.Compare(a.RunNumber, b.RunNumber),
		)
	})
	for len(ordered) > 0 {
		name := ordered[0].EvalSet
		count := 0
		var pairs []pair
		flaky := false
		seen := map[[2]string]bool{}
		for len(ordered) > 0 && ordered[0].EvalSet == name {
			id := ordered[0]
			ordered = ordered[1:]
			count++
			var p pair
			var reasons []string
			for i, v := range variants {
				key := Run{id, v}
				n, rows := expected[key], actual[key]
				if n != 1 {
					reasons = append(reasons, fmt.Sprintf("%s: design expected 1 run, found %d", v, n))
				}
				if len(rows) != n {
					noun := "observations"
					if n == 1 {
						noun = "observation"
					}
					reasons = append(reasons, fmt.Sprintf("%s: expected %d %s, found %d", v, n, noun, len(rows)))
				}
				if n == 1 && len(rows) == 1 {
					p[i] = rows[0]
					if p[i].Outcome != "scored" {
						reasons = append(reasons, v+": "+p[i].Outcome)
					}
				}
			}
			if len(reasons) > 0 {
				report.BlockedPairs = append(report.BlockedPairs, Blocked{id, reasons})
				continue
			}
			pairs = append(pairs, p)
			for i, r := range p {
				key := [2]string{id.CaseID, variants[i]}
				pass := *r.Score >= 1
				if prior, ok := seen[key]; ok && prior != pass {
					flaky = true
				}
				seen[key] = pass
			}
		}
		report.Comparisons = append(report.Comparisons, compare(name, count, pairs, flaky))
	}
	return report, nil
}
