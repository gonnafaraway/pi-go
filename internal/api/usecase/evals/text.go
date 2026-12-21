package evals

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Text renders the uncolored comparison report without a trailing newline.
func (r Report) Text() string {
	if len(r.Comparisons) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("Documentation Eval Comparisons\n")
	for _, c := range r.Comparisons {
		fmt.Fprintf(&out, "  %s\n         Pairs  %d/%d eligible\n", c.EvalSet, c.EligiblePairs, c.TotalPairs)
		out.WriteString("     Pass rate  ")
		switch {
		case c.Lift != nil:
			fmt.Fprintf(
				&out,
				"%s pp (with %s, without %s)\n",
				signed(*c.Lift*100, false),
				percentage(c.TreatmentPassRate),
				percentage(c.ControlPassRate),
			)
		case c.BlockedPairs > 0:
			out.WriteString("withheld because pairs are blocked\n")
		default:
			out.WriteString("unavailable\n")
		}
		if len(c.Flags) > 0 {
			fmt.Fprintf(&out, "         Flags  %s\n", strings.Join(c.Flags, ", "))
		}
		writeMetric(&out, "Tokens", c.TotalTokens, "")
		writeMetric(&out, "Tools", c.ToolCalls, "")
		writeMetric(&out, "Latency", c.TotalMS, "ms")
		writeMetric(&out, "Est. cost", c.EstimatedCostUSD, "$")
	}
	out.WriteString("  Operational totals\n")
	for _, total := range r.OperationalTotals {
		fmt.Fprintf(&out, "    %s: %d runs, %s, %s, %s, %s\n", total.Variant, total.Runs,
			formatTotal(total.TotalTokens, total.Runs, "tokens"),
			formatTotal(total.ToolCalls, total.Runs, "tools"),
			formatTotal(total.TotalMS, total.Runs, "seconds"),
			formatTotal(total.EstimatedCostUSD, total.Runs, "cost"))
	}
	if len(r.BlockedPairs) > 0 {
		out.WriteString("  Blocked pairs\n")
	}
	for _, b := range r.BlockedPairs {
		fmt.Fprintf(
			&out,
			"    %s/%s/%s/run-%d: %s\n",
			b.EvalSet,
			b.CaseID,
			b.Model,
			b.RunNumber,
			strings.Join(b.Reasons, "; "),
		)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func writeMetric(out *strings.Builder, label string, m Summary, unit string) {
	fmt.Fprintf(out, "    %10s  ", label)
	if m.MeanDelta == nil || m.ControlMean == nil || m.TreatmentMean == nil {
		out.WriteString("unavailable\n")
		return
	}
	delta := signed(*m.MeanDelta, unit == "$")
	mean := func(v float64) string {
		if unit == "$" {
			return "$" + fixed(v, 4)
		}
		return fixed(v, 1) + unit
	}
	if unit != "$" {
		delta += unit
	}
	fmt.Fprintf(
		out,
		"%s (with %s, without %s, %d pairs)\n",
		delta,
		mean(*m.TreatmentMean),
		mean(*m.ControlMean),
		m.EligiblePairs,
	)
}

func formatTotal(m Total, runs int, unit string) string {
	if m.Total == nil {
		return fmt.Sprintf("unavailable (0/%d measured)", runs)
	}
	value := *m.Total
	var result string
	switch unit {
	case "cost":
		result = "$" + fixed(value, 4) + " cost"
	case "seconds":
		result = fixed(value/1000, 2) + "s"
	default:
		result = strconv.FormatFloat(value, 'f', -1, 64) + " " + unit
	}
	if m.AvailableRuns != runs {
		result += fmt.Sprintf(" (%d/%d measured)", m.AvailableRuns, runs)
	}
	return result
}

// JavaScript's toFixed rounds exact halfway cases away from zero. Formatting
// the exact binary value as a rational preserves that rule at decimal ties.
func fixed(value float64, digits int) string {
	if exact := new(big.Rat).SetFloat64(value); exact != nil {
		return exact.FloatString(digits)
	}
	return strconv.FormatFloat(value, 'f', digits, 64)
}

func percentage(value *float64) string {
	if value == nil {
		return "unavailable"
	}
	return fixed(*value*100, 1) + "%"
}

func signed(value float64, cost bool) string {
	sign := "+"
	if value < 0 {
		sign = "-"
	}
	if cost {
		return sign + "$" + fixed(math.Abs(value), 4)
	}
	return sign + fixed(math.Abs(value), 1)
}
