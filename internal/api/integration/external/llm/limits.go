package llm

import (
	"encoding/base64"
	"fmt"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/service/attachment"
)

// fitHistory leaves the stored image untouched when a conversation changes models.
func fitHistory(history []agent.Message, model catalog.Model) ([]agent.Message, error) {
	limits := model.InputLimits.Images
	total := 0
	for i, m := range history {
		count := 0
		for _, b := range m.Content {
			if b.Type == "image" {
				count++
			}
		}
		if count == 0 {
			continue
		}
		if !slices.Contains(model.Input, "image") {
			return nil, fmt.Errorf("%s does not accept image inputs", model.ID)
		}
		if limits.MaxPerMessage > 0 && count > limits.MaxPerMessage {
			return nil, fmt.Errorf("message %d exceeds %d images", i+1, limits.MaxPerMessage)
		}
		total += count
	}
	if total == 0 {
		return history, nil
	}
	if limits.MaxPerRequest > 0 && total > limits.MaxPerRequest {
		return nil, fmt.Errorf("request exceeds %d images", limits.MaxPerRequest)
	}
	if limits.Resize == (catalog.Resize{}) {
		return history, nil
	}
	result := slices.Clone(history)
	for i, m := range history {
		if !hasImages(m.Content) {
			continue
		}
		var blocks []agent.Block
		for _, b := range m.Content {
			if b.Type != "image" {
				blocks = append(blocks, b)
				continue
			}
			data, err := base64.StdEncoding.DecodeString(b.Data)
			if err != nil {
				return nil, fmt.Errorf("decode image in message %d: %w", i+1, err)
			}
			resized, note, err := attachment.Fit(data, b.MIMEType, limits.Resize)
			if err != nil {
				return nil, fmt.Errorf("image in message %d: %w", i+1, err)
			}
			if note != "" {
				blocks = append(blocks, agent.Text(note)...)
			}
			blocks = append(blocks, resized)
		}
		result[i].Content = blocks
	}
	return result, nil
}
