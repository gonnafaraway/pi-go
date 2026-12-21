package config

import (
	"context"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/external/bedrock"
)

// InferenceSettings contains only the settings for the selected provider.
type InferenceSettings struct {
	ResponseContinuation, ResumeStream, PromptCaching bool
	Provider, Model, API, BaseURL, Key                string
	Token                                             func(context.Context) (string, error)
	Headers                                           map[string]string
	Lookup                                            func(string, string) (catalog.Model, bool)
	Bedrock                                           bedrock.Options
	Thinking, Transport                               string
	ThinkingBudgets                                   catalog.ThinkingBudgets
	Retry                                             RetrySettings
	NoRetry                                           bool
	HTTPIdleTimeout                                   time.Duration
	WebSocketConnectTimeout                           *time.Duration
}

func (o *Options) Inference() InferenceSettings {
	return InferenceSettings{
		ResponseContinuation: o.ResponseContinuation, ResumeStream: o.ResumeStream, PromptCaching: o.PromptCaching,
		Provider:                o.Provider,
		Model:                   o.Model,
		API:                     o.API,
		BaseURL:                 o.BaseURL,
		Key:                     o.Key,
		Token:                   o.Token,
		Headers:                 o.Headers,
		Lookup:                  o.Registry.LookupChat,
		Bedrock:                 o.Bedrock,
		Thinking:                o.Thinking,
		Transport:               o.Transport,
		ThinkingBudgets:         o.ThinkingBudgets,
		Retry:                   o.Retry,
		NoRetry:                 o.NoRetry,
		HTTPIdleTimeout:         o.HTTPIdleTimeout,
		WebSocketConnectTimeout: o.WebSocketConnectTimeout,
	}
}
