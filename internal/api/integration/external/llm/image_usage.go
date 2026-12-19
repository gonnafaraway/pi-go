package llm

import (
	"encoding/json"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type routerUsage struct {
	Prompt            int     `json:"prompt_tokens"`
	Completion        int     `json:"completion_tokens"`
	Total             int     `json:"total_tokens"`
	PromptDetails     details `json:"prompt_tokens_details"`
	CompletionDetails struct {
		Images    *int `json:"image_tokens"`
		Reasoning int  `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
	Cost        *float64 `json:"cost"`
	BYOK        *bool    `json:"is_byok"`
	CostDetails struct {
		Upstream   json.RawMessage `json:"upstream_inference_cost"`
		Prompt     *float64        `json:"upstream_inference_prompt_cost"`
		Completion *float64        `json:"upstream_inference_completions_cost"`
	} `json:"cost_details"`
}

func (r routerUsage) billed(direct bool) (float64, bool) {
	if r.Cost == nil || *r.Cost < 0 {
		return 0, false
	}
	if r.BYOK == nil {
		return *r.Cost, direct
	}
	if !*r.BYOK {
		return *r.Cost, true
	}
	d := r.CostDetails
	var extra float64
	if string(d.Upstream) == "null" {
		if d.Prompt == nil || d.Completion == nil || *d.Prompt < 0 || *d.Completion < 0 {
			return 0, false
		}
		extra = *d.Prompt + *d.Completion
	} else if json.Unmarshal(d.Upstream, &extra) != nil || extra < 0 {
		return 0, false
	}
	return *r.Cost + extra, true
}

func imageUsage(raw json.RawMessage, m catalog.Model) *agent.Usage {
	if m.API == "pi-image" {
		return piUsage(raw, m)
	}
	var r *routerUsage
	if json.Unmarshal(raw, &r) != nil || r == nil {
		return nil
	}
	write := max(0, r.PromptDetails.Written)
	read := max(0, r.PromptDetails.Cached-write)
	u := &agent.Usage{
		Input:      max(0, r.Prompt-read-write),
		Output:     max(0, r.Completion),
		CacheRead:  read,
		CacheWrite: write,
		Reasoning:  max(0, r.CompletionDetails.Reasoning),
	}
	if images := r.CompletionDetails.Images; images != nil && *images >= 0 {
		u.ImageOutput = images
	}
	u.TotalTokens = max(r.Total, u.Input+u.Output+read+write)
	cost := m.Estimate(*u)
	if total, ok := r.billed(m.API == "openrouter-images"); ok {
		cost.Total = total
		cost.TotalFromProvider = true
	}
	u.Cost = &cost
	return u
}
