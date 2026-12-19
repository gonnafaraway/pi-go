package llm

import "github.com/gonnafaraway/pi-go/internal/api/domain/catalog"

func completionSettings(body object, meta catalog.Model, level string) {
	var compat catalog.Compatibility
	if meta.Compat != nil {
		compat = *meta.Compat
	}
	if compat.StreamUsage == nil || *compat.StreamUsage {
		body["stream_options"] = object{"include_usage": true}
	}
	if meta.ID != "" && !meta.Reasoning {
		return
	}
	enabled := level != "" && level != "off"
	if !enabled {
		level = "off"
	}
	mapped, listed := meta.ThinkingLevelMap[level]
	effort := level
	if mapped != nil {
		effort = *mapped
	} else if !enabled {
		effort = "none"
	}
	allowOff := !listed || mapped != nil
	switch compat.ThinkingFormat {
	case "openrouter":
		if enabled || allowOff {
			body["reasoning"] = object{"effort": effort}
		}
		return
	case "deepseek", "zai":
		if enabled {
			thinking := object{"type": "enabled"}
			if compat.ThinkingFormat == "zai" {
				thinking["clear_thinking"] = false
			}
			body["thinking"] = thinking
		} else if allowOff || compat.ThinkingFormat == "zai" {
			body["thinking"] = object{"type": "disabled"}
		}
	case "qwen":
		body["enable_thinking"] = enabled
	case "together":
		body["reasoning"] = object{"enabled": enabled}
	case "baseten":
		body["chat_template_args"] = object{"enable_thinking": enabled}
	case "string-thinking":
		if enabled || allowOff {
			body["thinking"] = effort
		}
		return
	case "qwen-chat-template":
		body["chat_template_kwargs"] = object{"enable_thinking": enabled, "preserve_thinking": true}
		return
	}
	if compat.ReasoningEffort != nil && !*compat.ReasoningEffort {
		return
	}
	if !enabled &&
		(mapped == nil || compat.ThinkingFormat != "" && compat.ThinkingFormat != "openai" && compat.ThinkingFormat != "baseten") {
		return
	}
	if listed && mapped == nil && (compat.ThinkingFormat == "zai" || compat.ThinkingFormat == "baseten") {
		return
	}
	body["reasoning_effort"] = effort
}
