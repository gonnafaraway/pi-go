// Package pi exposes the Pi agent loop for Go applications.
// A Chat is intended for serial use. Separate conversations can run concurrently.
package pi

import (
	"context"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type (
	InteractionsOptions = llm.InteractionsOptions
	BedrockOptions      = bedrock.Options
	MistralOptions      = llm.MistralOptions
	AzureOptions        = azure.Options
	PiMessagesOptions   = llm.PiMessagesOptions
	ContextUsage        = chat.ContextUsage
	ClassifierOptions   = llm.ClassifierOptions
	ClassifierContext   = llm.ClassifierContext
	ClassifierAnswer    = llm.ClassifierAnswer
	ClassifierQuestion  = llm.ClassifierQuestion
	ClassifierResult    = llm.ClassifierResult
	ProviderResult      = llm.ProviderResult
	ImagesOptions       = llm.ImagesOptions
	AssistantImages     = llm.AssistantImages
	InputLimits         = catalog.InputLimits
	ImageLimits         = catalog.ImageLimits
	Resize              = catalog.Resize
	Input               = chat.Input
	ModelInfo           = catalog.Model
	Pricing             = catalog.Pricing
	PriceTier           = catalog.Tier
	Cost                = agent.Cost
	ParallelTools       = chat.ParallelTools
	ContentTools        = chat.ContentTools
	Compaction          = chat.Compaction
	Usage               = agent.Usage
	Queue               = chat.Queue
	Pending             = chat.Pending
	Update              = agent.Update
	Block               = agent.Block
	Message             = agent.Message
	Tool                = agent.Tool
	ToolUpdate          = agent.ToolUpdate
	Event               = agent.Event
	Client              = llm.Client
	ThinkingBudgets     = catalog.ThinkingBudgets
	RetryPolicy         = llm.RetryPolicy
	RetryControl        = llm.RetryControl
	Model               = chat.Model
	Tools               = chat.Tools
	Journal             = chat.Journal
	Chat                = chat.Chat
)

// ReportToolProgress emits a transient update during an Execute call. Call it
// synchronously with the provided context. Only the final result enters history.
func ReportToolProgress(ctx context.Context, text string) {
	agent.ReportProgress(ctx, text, nil)
}

// LookupModel resolves a pinned chat, image or classifier model by exact ID.
func LookupModel(kind, provider, id string) (ModelInfo, bool) {
	return catalog.LookupKind(kind, provider, id)
}

// SearchModels searches the pinned catalog. An empty kind includes every type.
func SearchModels(kind, query string) ([]ModelInfo, error) { return catalog.Search(kind, query) }

// New creates a conversation with caller-provided dependencies.
func New(model Model, set Tools, journal Journal, history []Message) *Chat {
	return chat.New(model, set, journal, history)
}

// LocalTools selects built-in tools by comma-separated name. An empty list disables all.
func LocalTools(names string) (Tools, error) { return tools.New(names, "") }

// OpenSession loads or creates a JSONL session. An empty path selects in-memory operation.
func OpenSession(path string) (Journal, []Message, error) {
	return session.Open("", path, false, path == "")
}
