package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type decisionResponse struct {
	ID, ResponseID, State string
	Answers, Usage        json.RawMessage
	Result                *decisionResponse
	Success               *bool
	Errors                []providerFailure
	Error                 providerFailure
}

func (c Client) decision(ctx context.Context, m catalog.Model, req decisionRequest) (decisionResponse, error) {
	for attempt := 1; ; attempt++ {
		var resp decisionResponse
		err := c.postJSON(ctx, m, req.path, req.body, req.headers, &resp)
		if err == nil {
			return resp, resp.Error.err()
		}
		var status *statusError
		if m.API == decisionsAPI && errors.As(err, &status) && status.status == http.StatusGatewayTimeout {
			return resp, errors.New(
				"decisions error (504): gateway timeout, very large inputs may exceed the time limit",
			)
		}
		delay, ok := c.providerDelay(err, attempt)
		if !ok || ctx.Err() != nil {
			return resp, err
		}
		if err = c.Retry.wait(ctx, delay); err != nil {
			return resp, err
		}
	}
}

func (r decisionResponse) unwrap() (decisionResponse, error) {
	if r.Success != nil && !*r.Success {
		var messages []string
		for _, failure := range r.Errors {
			if err := failure.err(); err != nil {
				messages = append(messages, err.Error())
			}
		}
		if len(messages) == 0 {
			return r, errors.New("cloudflare request failed")
		}
		return r, fmt.Errorf("cloudflare: %s", strings.Join(messages, "; "))
	}
	if r.Result == nil {
		return r, errors.New("missing cloudflare result")
	}
	if r.Result.Answers != nil {
		return *r.Result, nil
	}
	if r.Result.State != "Completed" || r.Result.Result == nil {
		return r, fmt.Errorf("cloudflare run did not complete (state %q)", r.Result.State)
	}
	return *r.Result.Result, nil
}

type wireAnswer struct {
	Name, Type                           string
	Choice                               *string
	Probability, Confidence, Score, Noul *float64
	Probabilities                        json.RawMessage
}

func (r decisionResponse) parse(
	api string,
	questions map[string]ClassifierQuestion,
) (map[string]ClassifierAnswer, error) {
	wire := map[string]wireAnswer{}
	if api == decisionsAPI {
		var list []wireAnswer
		if err := json.Unmarshal(r.Answers, &list); err != nil {
			return nil, err
		}
		for _, a := range list {
			wire[a.Name] = a
		}
	} else if err := json.Unmarshal(r.Answers, &wire); err != nil {
		return nil, err
	}
	answers := make(map[string]ClassifierAnswer, len(questions))
	for id, q := range questions {
		a, ok := wire[id]
		if !ok {
			return nil, fmt.Errorf("missing answer for %q", id)
		}
		answer, err := a.parse(api, q)
		if err != nil {
			return nil, fmt.Errorf("answer %q: %w", id, err)
		}
		answers[id] = answer
	}
	return answers, nil
}

func (a wireAnswer) parse(api string, q ClassifierQuestion) (ClassifierAnswer, error) {
	out := ClassifierAnswer{Type: q.Type}
	if a.Type == "refusal" {
		return out, errors.New("provider refused to answer")
	}
	strict := api == piDecisionAPI
	valid := func(p *float64) bool { return p != nil && (!strict || *p >= 0 && *p <= 1) }
	if q.Type == "bool" {
		kind := "bool"
		out.Probability = a.Probability
		switch api {
		case decisionsAPI:
			kind = "predicate"
		case systemOneAPI, cloudflareAPI:
			kind = "noul"
			out.Probability = a.Noul
		}
		if a.Type != kind || !valid(out.Probability) {
			return out, errors.New("invalid bool answer")
		}
		return out, nil
	}
	if a.Type != q.Type || !valid(a.Confidence) {
		return out, errors.New("invalid answer type or confidence")
	}
	out.Confidence = a.Confidence
	if q.Type == "score" {
		if a.Score == nil || strict && (*a.Score < 0 || *a.Score > float64(len(q.Levels)-1)) {
			return out, errors.New("invalid score")
		}
		out.Score = a.Score
		return out, nil
	}
	if a.Choice == nil {
		return out, errors.New("missing choice")
	}
	if _, ok := q.Criteria[*a.Choice]; strict && !ok {
		return out, fmt.Errorf("unknown choice %q", *a.Choice)
	}
	out.Choice = a.Choice
	probs := map[string]*float64{}
	if api == decisionsAPI {
		var items []struct {
			Value       *string
			Probability *float64
		}
		if err := json.Unmarshal(a.Probabilities, &items); err != nil || items == nil {
			return out, errors.New("invalid probabilities array")
		}
		for _, p := range items {
			if p.Value == nil {
				return out, errors.New("missing probability value")
			}
			probs[*p.Value] = p.Probability
		}
	} else if err := json.Unmarshal(a.Probabilities, &probs); err != nil || probs == nil {
		return out, errors.New("invalid probabilities")
	}
	out.Probabilities = map[string]float64{}
	for key, p := range probs {
		if _, ok := q.Criteria[key]; !valid(p) || strict && !ok {
			return out, fmt.Errorf("invalid probability for %q", key)
		}
		out.Probabilities[key] = *p
	}
	return out, nil
}

func classifierUsage(raw json.RawMessage, m catalog.Model) *agent.Usage {
	if m.API == piDecisionAPI {
		return piUsage(raw, m)
	}
	var wire struct {
		Input   *int    `json:"input_tokens"`
		Output  *int    `json:"output_tokens"`
		Details details `json:"input_tokens_details"`
	}
	if json.Unmarshal(raw, &wire) != nil || wire.Input == nil && wire.Output == nil {
		return nil
	}
	u := &agent.Usage{}
	if wire.Input != nil {
		u.Input = max(0, *wire.Input)
	}
	if wire.Output != nil {
		u.Output = max(0, *wire.Output)
	}
	u.TotalTokens = u.Input + u.Output
	u.CacheRead = min(u.Input, max(0, wire.Details.Cached))
	u.Input -= u.CacheRead
	u.CacheWrite = min(u.Input, max(0, wire.Details.Written))
	u.Input -= u.CacheWrite
	cost := m.Estimate(*u)
	if m.Provider == "openrouter" || strings.Contains(m.BaseURL, "openrouter.ai") {
		var reported routerUsage
		if json.Unmarshal(raw, &reported) == nil {
			if total, ok := reported.billed(false); ok {
				cost.Total = total
				cost.TotalFromProvider = true
			}
		}
	}
	u.Cost = &cost
	return u
}
