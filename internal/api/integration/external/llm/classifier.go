package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// ClassifierQuestion uses Criteria for choice and bool, and ordered Levels for score.
type ClassifierQuestion struct {
	Type         string
	Instructions string
	Criteria     map[string]string
	Levels       []string
}

func (q ClassifierQuestion) MarshalJSON() ([]byte, error) {
	var criteria any = q.Criteria
	if q.Type == "score" {
		criteria = q.Levels
	}
	return json.Marshal(object{"type": q.Type, "instructions": q.Instructions, "criteria": criteria})
}

func (q *ClassifierQuestion) UnmarshalJSON(data []byte) error {
	var wire struct {
		Type, Instructions string
		Criteria           json.RawMessage
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	item := ClassifierQuestion{Type: wire.Type, Instructions: wire.Instructions}
	var target any = &item.Criteria
	if wire.Type == "score" {
		target = &item.Levels
	}
	if err := json.Unmarshal(wire.Criteria, target); err != nil {
		return err
	}
	*q = item
	return nil
}

type ClassifierContext struct {
	State     map[string]any                `json:"state"`
	Images    []agent.Block                 `json:"images,omitempty"`
	Questions map[string]ClassifierQuestion `json:"questions"`
}
type ClassifierOptions struct {
	SessionID string `json:"sessionId,omitempty"`
}
type ClassifierResult struct {
	ProviderResult
	Answers map[string]ClassifierAnswer `json:"answers"`
}
type ClassifierAnswer struct {
	Type          string             `json:"type"`
	Choice        *string            `json:"choice,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Probability   *float64           `json:"probability,omitempty"`
	Score         *float64           `json:"score,omitempty"`
}

const (
	decisionsAPI  = "openai-decisions"
	piDecisionAPI = "pi-decision"
	cloudflareAPI = "cloudflare-workers-ai-system-one"
	systemOneAPI  = "typesafe-system-one"
)

// Classify answers all requested questions or returns an empty answer map and an error.
func (c Client) Classify(
	ctx context.Context,
	input ClassifierContext,
	opts ClassifierOptions,
) (ClassifierResult, error) {
	m, base := c.resolveModel("classifier")
	result := ClassifierResult{ProviderResult: base, Answers: map[string]ClassifierAnswer{}}
	req, err := classifierRequest(m, input, opts)
	var resp decisionResponse
	if err == nil {
		resp, err = c.decision(ctx, m, req)
	}
	if err == nil && m.API == cloudflareAPI {
		resp, err = resp.unwrap()
	}
	if err == nil {
		result.ResponseID = resp.ID
		if m.API == piDecisionAPI {
			result.ResponseID = resp.ResponseID
		}
		result.Usage = classifierUsage(resp.Usage, m)
		var answers map[string]ClassifierAnswer
		answers, err = resp.parse(m.API, input.Questions)
		if err == nil {
			result.Answers = answers
		}
	}
	if err != nil {
		result.fail(ctx, err)
	}
	return result, err
}

type decisionRequest struct {
	path    string
	body    object
	headers map[string]string
}

func classifierRequest(m catalog.Model, input ClassifierContext, opts ClassifierOptions) (decisionRequest, error) {
	req := decisionRequest{body: object{"model": m.ID}, headers: map[string]string{}}
	if input.State == nil || len(input.Questions) == 0 {
		return req, errors.New("state and questions required")
	}
	for id, q := range input.Questions {
		switch q.Type {
		case "score":
			if len(q.Levels) == 0 {
				return req, fmt.Errorf("missing levels for %s", id)
			}
		case "bool", "choice":
			if q.Criteria == nil {
				return req, fmt.Errorf("missing criteria for %s", id)
			}
		default:
			return req, fmt.Errorf("unknown question type %q", q.Type)
		}
	}
	if n := len(input.Images); n > 0 {
		if len(m.Input) > 0 && !slices.Contains(m.Input, "image") {
			return req, fmt.Errorf("%s does not support image input", m.ID)
		}
		if limit := m.InputLimits.Images.MaxPerRequest; limit > 0 && n > limit {
			return req, fmt.Errorf("%s accepts at most %d images", m.ID, limit)
		}
		for _, img := range input.Images {
			if img.Type != "image" || img.MIMEType == "" || img.Data == "" {
				return req, errors.New("invalid classifier image")
			}
		}
	}
	switch m.API {
	case piDecisionAPI:
		req.path = "/decision"
		req.body["context"] = input
		if opts.SessionID != "" {
			req.body["options"] = opts
		}
	case decisionsAPI:
		req.path = "/decisions"
		if len(input.Images) > 128 {
			return req, errors.New("decisions accepts at most 128 images")
		}
		data, err := json.Marshal(input.State)
		if err != nil {
			return req, err
		}
		req.body["input"] = string(data)
		if len(input.Images) > 0 {
			parts := []object{{"type": "input_text", "text": string(data)}}
			for _, img := range input.Images {
				parts = append(parts, object{"type": "input_image", "image_url": classifierURL(img)})
			}
			req.body["input"] = []object{{"role": "user", "content": parts}}
		}
		var questions []object
		for _, id := range slices.Sorted(maps.Keys(input.Questions)) {
			questions = append(questions, decisionQuestion(id, input.Questions[id]))
		}
		req.body["questions"] = questions
	case cloudflareAPI, systemOneAPI:
		req.path = "/systemone"
		questions := maps.Clone(input.Questions)
		for id, q := range questions {
			if q.Type == "bool" {
				q.Type = "noul"
				questions[id] = q
			}
		}
		wire := object{"questions": questions, "state": input.State}
		if len(input.Images) > 0 {
			if err := addClassifierImages(m, input.Images, wire, req.headers); err != nil {
				return req, err
			}
		}
		if m.API == cloudflareAPI {
			if strings.Contains(m.BaseURL, "{CLOUDFLARE_ACCOUNT_ID}") {
				return req, errors.New("set BaseURL with your Cloudflare account ID")
			}
			req.path = "/run"
			req.body["input"] = wire
		} else {
			maps.Copy(req.body, wire)
		}
	default:
		return req, fmt.Errorf("unsupported classifier API %q", m.API)
	}
	return req, nil
}

func decisionQuestion(id string, q ClassifierQuestion) object {
	result := object{"type": q.Type, "instructions": q.Instructions, "name": id}
	switch q.Type {
	case "bool":
		result["type"] = "predicate"
		var hints []string
		for _, key := range []string{"true", "false"} {
			if desc := q.Criteria[key]; desc != "" {
				hints = append(hints, strings.ToUpper(key[:1])+key[1:]+" means: "+desc)
			}
		}
		if len(hints) > 0 {
			result["instructions"] = q.Instructions + "\n\n" + strings.Join(hints, "\n")
		}
	case "score":
		var levels []object
		for _, label := range q.Levels {
			levels = append(levels, object{"label": label})
		}
		result["levels"] = levels
	case "choice":
		choices := []object{}
		for _, v := range slices.Sorted(maps.Keys(q.Criteria)) {
			item := object{"value": v}
			if desc := q.Criteria[v]; desc != "" {
				item["description"] = desc
			}
			choices = append(choices, item)
		}
		result["choices"] = choices
	}
	return result
}

func classifierURL(b agent.Block) string { return "data:" + b.MIMEType + ";base64," + b.Data }

func addClassifierImages(m catalog.Model, images []agent.Block, body object, headers map[string]string) error {
	mode := "assets"
	optIn := m.API == systemOneAPI
	if m.Provider == "openrouter" || strings.Contains(m.BaseURL, "openrouter.ai") {
		mode = "state-image-urls"
		optIn = false
	}
	if m.API == cloudflareAPI && strings.HasPrefix(m.ID, "@cf/cloudflare/clef") {
		mode = "images"
	}
	if m.Compat != nil {
		if m.Compat.ImageInput != "" {
			mode = m.Compat.ImageInput
		}
		if m.Compat.SendImageOptInHeader != nil {
			optIn = *m.Compat.SendImageOptInHeader
		}
	}
	if optIn {
		headers["TypeSafe-Danger-Zone-Images"] = "true"
	}
	assets := object{}
	var state []any
	var urls []string
	for i, img := range images {
		switch mode {
		case "images":
			if img.MIMEType != "image/png" && img.MIMEType != "image/jpeg" && img.MIMEType != "image/webp" {
				return fmt.Errorf("unsupported image format %q", img.MIMEType)
			}
			urls = append(urls, classifierURL(img))
		case "state-image-urls":
			state = append(state, object{"type": "image_url", "image_url": object{"url": classifierURL(img)}})
		case "assets":
			if img.MIMEType != "image/png" && img.MIMEType != "image/jpeg" {
				return fmt.Errorf("unsupported asset format %q", img.MIMEType)
			}
			key := fmt.Sprintf("<image-%d>", i+1)
			state = append(state, key)
			assets[key] = object{
				"type":        "image",
				"format":      strings.TrimPrefix(img.MIMEType, "image/"),
				"data_base64": img.Data,
			}
		default:
			return fmt.Errorf("unknown classifier image mode %q", mode)
		}
	}
	if len(state) > 0 {
		body["state"] = append(state, body["state"])
	}
	if len(assets) > 0 {
		body["assets"] = assets
	}
	if len(urls) > 0 {
		body["images"] = urls
	}
	return nil
}
