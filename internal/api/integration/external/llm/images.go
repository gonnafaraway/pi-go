package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type ImagesOptions struct {
	AspectRatio string         `json:"aspectRatio,omitempty"`
	Size        string         `json:"size,omitempty"`
	SessionID   string         `json:"sessionId,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type AssistantImages struct {
	ProviderResult
	Output []agent.Block `json:"output"`
}

type providerFailure struct {
	Message string
	Code    any
}

func (e providerFailure) err() error {
	if msg := strings.TrimSpace(e.Message); msg != "" {
		return errors.New(msg)
	}
	if e.Code != nil {
		return fmt.Errorf("provider error (%v)", e.Code)
	}
	return nil
}

type imageResponse struct {
	ID, ResponseID string
	Usage          json.RawMessage
	Error          providerFailure
	Output         []struct {
		Type, Data, MIMEType string
		Text                 *string
	}
	Data []struct {
		Base64 string `json:"b64_json"`
		Media  string `json:"media_type"`
	}
	Choices []struct {
		Error   providerFailure
		Finish  string `json:"finish_reason"`
		Native  string `json:"native_finish_reason"`
		Message struct {
			Content string
			Images  []struct {
				URL json.RawMessage `json:"image_url"`
			}
		}
	}
}

// GenerateImages returns inline output blocks. Remote image URLs are never fetched.
func (c Client) GenerateImages(ctx context.Context, input []agent.Block, opts ImagesOptions) (AssistantImages, error) {
	m, base := c.resolveModel("image")
	result := AssistantImages{ProviderResult: base, Output: []agent.Block{}}
	var resp imageResponse
	path, payload, err := imageRequest(m, input, opts)
	if err == nil {
		err = c.postJSON(ctx, m, path, payload, nil, &resp)
	}
	if err == nil {
		result.Usage = imageUsage(resp.Usage, m)
		switch m.API {
		case "pi-image":
			result.ResponseID = resp.ResponseID
		case "openrouter-chat-images":
			result.ResponseID = resp.ID
		}
		var blocks []agent.Block
		blocks, err = resp.blocks(m.API)
		if err == nil {
			result.Output = blocks
		}
	}
	if err != nil {
		result.fail(ctx, err)
	}
	return result, err
}

func imageRequest(m catalog.Model, input []agent.Block, opts ImagesOptions) (string, object, error) {
	body := object{"model": m.ID}
	var prompts []string
	var references []object
	blocks := make([]object, 0, len(input))
	for _, b := range input {
		switch b.Type {
		case "text":
			prompts = append(prompts, b.Text)
			blocks = append(blocks, object{"type": "text", "text": b.Text})
		case "image":
			if b.Data == "" || b.MIMEType == "" {
				return "", nil, errors.New("invalid input image")
			}
			if len(m.Input) > 0 && !slices.Contains(m.Input, "image") {
				return "", nil, fmt.Errorf("%s does not support image input", m.ID)
			}
			references = append(references, userParts([]agent.Block{b}, false)...)
			blocks = append(blocks, object{"type": "image", "data": b.Data, "mimeType": b.MIMEType})
		default:
			return "", nil, fmt.Errorf("unsupported image input %q", b.Type)
		}
	}
	switch m.API {
	case "pi-image":
		body["context"] = object{"input": blocks}
		if opts.Size != "" || opts.AspectRatio != "" || opts.SessionID != "" || opts.Metadata != nil {
			body["options"] = opts
		}
		return "/image", body, nil
	case "openrouter-images":
		prompt := strings.TrimSpace(strings.Join(prompts, "\n\n"))
		if prompt == "" {
			return "", nil, errors.New("image generation request requires a text prompt")
		}
		body["prompt"] = prompt
		body["response_format"] = "b64_json"
		if len(references) > 0 {
			body["input_references"] = references
		}
		if opts.AspectRatio != "" {
			body["aspect_ratio"] = opts.AspectRatio
		}
		if opts.Size != "" {
			body["resolution"] = opts.Size
		}
		return "/images", body, nil
	case "openrouter-chat-images":
		body["messages"] = []object{{"role": "user", "content": userParts(input, false)}}
		body["stream"] = false
		modes := []string{"image"}
		if slices.Contains(m.Output, "text") {
			modes = append(modes, "text")
		}
		body["modalities"] = modes
		config := object{}
		if opts.AspectRatio != "" {
			config["aspect_ratio"] = opts.AspectRatio
		}
		if opts.Size != "" {
			config["image_size"] = opts.Size
		}
		if len(config) > 0 {
			body["image_config"] = config
		}
		return "/chat/completions", body, nil
	default:
		return "", nil, fmt.Errorf("unsupported image API %q", m.API)
	}
}

func inlineImage(value string) (agent.Block, bool) {
	media, data, ok := strings.Cut(value, ";base64,")
	media, prefix := strings.CutPrefix(media, "data:")
	if !ok || !prefix || media == "" || strings.Contains(media, ";") || data == "" {
		return agent.Block{}, false
	}
	return agent.Block{Type: "image", MIMEType: media, Data: data}, true
}

func (r imageResponse) blocks(api string) ([]agent.Block, error) {
	out := []agent.Block{}
	if err := r.Error.err(); err != nil {
		return nil, err
	}
	switch api {
	case "pi-image":
		if r.Output == nil {
			return nil, errors.New("missing image output")
		}
		for i, b := range r.Output {
			switch {
			case b.Type == "text" && b.Text != nil:
				out = append(out, agent.Block{Type: "text", Text: *b.Text})
			case b.Type == "image" && b.MIMEType != "" && b.Data != "":
				out = append(out, agent.Block{Type: "image", Data: b.Data, MIMEType: b.MIMEType})
			default:
				return nil, fmt.Errorf("invalid output block at index %d", i)
			}
		}
	case "openrouter-images":
		for _, item := range r.Data {
			if item.Base64 == "" {
				continue
			}
			b, ok := inlineImage(item.Base64)
			if !ok {
				media := strings.TrimSpace(item.Media)
				if media == "" {
					return nil, errors.New("provider returned an image without a media type")
				}
				b = agent.Block{Type: "image", Data: item.Base64, MIMEType: media}
			}
			out = append(out, b)
		}
		if len(out) == 0 {
			return nil, errors.New("provider returned no inline image data")
		}
	case "openrouter-chat-images":
		if len(r.Choices) == 0 {
			return nil, errors.New("provider returned no choices")
		}
		ch := r.Choices[0]
		if err := ch.Error.err(); err != nil {
			return nil, err
		}
		if ch.Finish != "" && ch.Finish != "stop" && ch.Finish != "end" {
			if ch.Native != "" && ch.Native != ch.Finish {
				return nil, fmt.Errorf("provider finish_reason: %s (native_finish_reason: %s)", ch.Finish, ch.Native)
			}
			return nil, fmt.Errorf("provider finish_reason: %s", ch.Finish)
		}
		if ch.Message.Content != "" {
			out = append(out, agent.Block{Type: "text", Text: ch.Message.Content})
		}
		for _, img := range ch.Message.Images {
			var url string
			if json.Unmarshal(img.URL, &url) != nil {
				var ref struct{ URL string }
				if json.Unmarshal(img.URL, &ref) != nil {
					continue
				}
				url = ref.URL
			}
			if b, ok := inlineImage(url); ok {
				out = append(out, b)
			}
		}
	}
	return out, nil
}
