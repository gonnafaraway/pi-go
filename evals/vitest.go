package evals

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type assertion struct {
	FullName string `json:"fullName"`
	Status   string `json:"status"`
	Meta     struct {
		Eval struct {
			Score json.RawMessage `json:"avgScore"`
		} `json:"eval"`
		Harness struct {
			Run *runDetails `json:"run"`
		} `json:"harness"`
	} `json:"meta"`
}

type runDetails struct {
	Usage struct {
		Provider, Model                                   string
		InputTokens, OutputTokens, TotalTokens, ToolCalls *float64
		Metadata                                          struct {
			CacheReadTokens, CacheWriteTokens, EstimatedCostUSD *float64
		}
	}
	Timings   struct{ TotalMS *float64 }
	Artifacts map[string]json.RawMessage
	Errors    []json.RawMessage
}

// taskID is shared by the upstream task directory and saved session paths.
func taskID(t Task) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([]any{t.EvalSet, t.CaseID, t.Variant, t.Model, t.RunNumber})
	hash := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return hex.EncodeToString(hash[:])
}

func (r runDetails) metrics() Result {
	u := r.Usage
	return Result{
		Outcome: "errored", InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, TotalTokens: u.TotalTokens,
		ToolCalls: u.ToolCalls, TotalMS: r.Timings.TotalMS, CacheReadTokens: u.Metadata.CacheReadTokens,
		CacheWriteTokens: u.Metadata.CacheWriteTokens, EstimatedCostUSD: u.Metadata.EstimatedCostUSD,
	}
}

// ReadVitest checks that exactly one assertion belongs to the task. Test
// failures retain their measured cost. Missing or ambiguous reports are errors.
func ReadVitest(task Task, input io.Reader, artifacts string) (Result, error) {
	if task.Variant != Control && task.Variant != Treatment {
		return Result{}, errors.New("invalid evaluation variant")
	}
	var report struct {
		TestResults []struct{ AssertionResults []assertion }
	}
	dec := json.NewDecoder(input)
	if err := dec.Decode(&report); err != nil {
		return Result{}, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return Result{}, errors.New("trailing data after Vitest report")
	}
	var match *assertion
	for _, suite := range report.TestResults {
		for _, a := range suite.AssertionResults {
			if a.FullName != task.EvalSet+" "+task.CaseID {
				continue
			}
			if match != nil {
				return Result{}, errors.New("duplicate Vitest assertion")
			}
			match = &a
		}
	}
	if match == nil {
		return Result{}, errors.New("no matching Vitest assertion")
	}
	switch match.Status {
	case "skipped", "todo", "disabled":
		return Result{Outcome: "skipped"}, nil
	case "pending":
		return Result{Outcome: "pending"}, nil
	case "failed", "passed":
	default:
		return Result{}, errors.New("unknown Vitest assertion status")
	}
	run := match.Meta.Harness.Run
	if run == nil || run.Usage.Provider+"/"+run.Usage.Model != task.Model {
		return Result{Outcome: "errored"}, nil
	}
	if raw, ok := run.Artifacts["piSessionJsonl"]; ok && artifacts != "" {
		var session string
		if json.Unmarshal(raw, &session) == nil && string(raw) != "null" {
			dir := filepath.Join(artifacts, task.Variant, "sessions", taskID(task))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return Result{}, err
			}
			if err := os.WriteFile(filepath.Join(dir, "session.jsonl"), []byte(session), 0o600); err != nil {
				return Result{}, err
			}
		}
	}
	result := run.metrics()
	if err := result.validate(); err != nil {
		return Result{Outcome: "errored"}, err
	}
	if match.Status == "failed" || len(run.Errors) > 0 {
		return result, nil
	}
	raw := match.Meta.Eval.Score
	if len(raw) == 0 || string(raw) == "null" {
		result.Outcome = "unscored"
		return result, nil
	}
	var score float64
	valid := json.Unmarshal(raw, &score) == nil && score >= 0 && score <= 1
	if !valid {
		return result, nil
	}
	result.Outcome = "scored"
	result.Score = &score
	return result, nil
}
