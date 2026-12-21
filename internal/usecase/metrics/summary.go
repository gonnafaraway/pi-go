package metrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type Summary struct {
	Tasks          int      `json:"runs"`
	Verified       int      `json:"verifiedRuns"`
	Passed         int      `json:"passed"`
	SuccessRate    *float64 `json:"taskSuccessRate"`
	CostPerSuccess *float64 `json:"costPerSuccessfulTaskUsd"`
	Accuracy       *float64 `json:"toolCallAccuracy"`
	RecoveryRate   *float64 `json:"recoveryRate"`
	K              int      `json:"k"`
	Groups         int      `json:"eligibleGroups"`
	PassK          *float64 `json:"passPowerK"`
}

// Summarize estimates the probability that all k runs succeed, sampling
// without replacement. Each eligible task ID has equal weight.
func Summarize(in io.Reader, k int) (Summary, error) {
	if k <= 0 {
		return Summary{}, errors.New("k must be positive")
	}
	s := Summary{K: k}
	type counts struct{ total, passed int }
	groups := map[string]counts{}
	var cost float64
	var priced, matched, compared, recovered, interrupted int
	dec := json.NewDecoder(in)
	for {
		var r Report
		err := dec.Decode(&r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Summary{}, fmt.Errorf("read metric %d: %w", s.Tasks+1, err)
		}
		s.Tasks++
		matched += r.Matched
		compared += r.Compared
		recovered += r.Recoveries
		interrupted += r.Interruptions
		if r.Verified == nil {
			continue
		}
		s.Verified++
		if r.Cost != nil {
			priced++
			cost += *r.Cost
		}
		g := groups[r.TaskID]
		g.total++
		if *r.Verified && r.Completed {
			s.Passed++
			g.passed++
		}
		if r.TaskID != "" {
			groups[r.TaskID] = g
		}
	}
	s.Accuracy = ratio(matched, compared)
	s.RecoveryRate = ratio(recovered, interrupted)
	s.SuccessRate = ratio(s.Passed, s.Verified)
	if s.Passed > 0 && priced == s.Verified {
		s.CostPerSuccess = new(cost / float64(s.Passed))
	}
	var sum float64
	for _, g := range groups {
		if g.total < k {
			continue
		}
		s.Groups++
		if g.passed < k {
			continue
		}
		p := 1.0
		for i := range k {
			p *= float64(g.passed-i) / float64(g.total-i)
		}
		sum += p
	}
	if s.Groups > 0 {
		s.PassK = new(sum / float64(s.Groups))
	}
	return s, nil
}
