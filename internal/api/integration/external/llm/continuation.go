package llm

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Compare the exact provider input, including tool calls, tool results and
// developer instructions. Changes outside input invalidate a continuation,
// except for max_output_tokens which only limits the new answer.
type codexRequest struct {
	body     map[string]json.RawMessage
	input    []json.RawMessage
	settings []byte
}

type continuation struct {
	response string
	prefix   []json.RawMessage
	settings []byte
}

func parseCodexRequest(raw []byte) (codexRequest, error) {
	var r codexRequest
	if err := json.Unmarshal(raw, &r.body); err != nil {
		return r, err
	}
	if err := json.Unmarshal(r.body["input"], &r.input); err != nil {
		return r, err
	}
	limit := r.body["max_output_tokens"]
	delete(r.body, "input")
	delete(r.body, "previous_response_id")
	delete(r.body, "max_output_tokens")
	settings, err := json.Marshal(r.body)
	if err != nil {
		return r, err
	}
	r.settings = settings
	if limit != nil {
		r.body["max_output_tokens"] = limit
	}
	r.body["type"] = json.RawMessage(`"response.create"`)
	return r, nil
}

func (r codexRequest) frame(previous continuation) ([]byte, error) {
	input := r.input
	delete(r.body, "previous_response_id")
	n := len(previous.prefix)
	if previous.response != "" && len(input) >= n && bytes.Equal(previous.settings, r.settings) &&
		slices.EqualFunc(input[:n], previous.prefix, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
		input = input[n:]
		r.body["previous_response_id"], _ = json.Marshal(previous.response)
	}
	data, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	r.body["input"] = data
	return json.Marshal(r.body)
}

func (c Client) remember(req codexRequest, answer agent.Message) continuation {
	if answer.ResponseID == "" || len(answer.Content) == 0 {
		return continuation{}
	}
	_, body := c.responses([]agent.Message{answer}, nil)
	tail := body["input"].([]object)
	if len(tail) == 0 {
		return continuation{}
	}
	prefix := slices.Clone(req.input)
	for _, item := range tail {
		raw, err := json.Marshal(item)
		if err != nil {
			return continuation{}
		}
		prefix = append(prefix, raw)
	}
	return continuation{response: answer.ResponseID, prefix: prefix, settings: req.settings}
}
