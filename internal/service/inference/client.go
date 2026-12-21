// Package inference assembles provider clients and retry policies.
package inference

import (
	"time"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/transport/httpclient"
)

func NewClient(o config.InferenceSettings) *llm.Client {
	var responses *llm.ResponseSession
	if o.ResponseContinuation {
		responses = &llm.ResponseSession{Background: o.ResumeStream}
	}
	return &llm.Client{
		PromptCaching: o.PromptCaching, Responses: responses,
		Socket: new(llm.CodexSession), Transport: o.Transport,
		HTTPIdleTimeout: o.HTTPIdleTimeout, WebSocketConnectTimeout: o.WebSocketConnectTimeout,
		Lookup:  o.Lookup,
		Bedrock: o.Bedrock,
		Token:   o.Token,
		Headers: o.Headers,
		Retry:   &llm.RetryControl{},
		Policy: &llm.RetryPolicy{
			MaxRetries:      o.Retry.MaxRetries,
			BaseDelay:       time.Duration(o.Retry.BaseDelayMS) * time.Millisecond,
			MaxAgentDelay:   time.Duration(o.Retry.MaxAgentDelayMS) * time.Millisecond,
			ProviderRetries: o.Retry.Provider.MaxRetries,
			MaxRetryDelay:   time.Duration(o.Retry.Provider.MaxRetryDelayMS) * time.Millisecond,
		},
		DisableRetry:    o.NoRetry,
		API:             o.API,
		Thinking:        o.Thinking,
		ThinkingBudgets: o.ThinkingBudgets,
		HTTP:            httpclient.New(time.Duration(o.Retry.Provider.TimeoutMS) * time.Millisecond),
		Provider:        o.Provider,
		Model:           o.Model,
		BaseURL:         o.BaseURL,
		Key:             o.Key,
	}
}
