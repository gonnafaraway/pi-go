package llm

import "encoding/json"

// Gemini ignores const on string and numeric schemas. Only traverse schema
// positions, as examples and defaults may contain literal keys named const.
func googleParameters(params object) (object, error) {
	// Schema builders may use typed maps or slices. Normalize them without
	// mutating the tool registry or the schema used for local validation.
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	var copyParams object
	if err := json.Unmarshal(raw, &copyParams); err != nil {
		return nil, err
	}
	googleEnums(copyParams)
	return copyParams, nil
}

func googleEnums(value any) {
	switch node := value.(type) {
	case []any:
		for _, sub := range node {
			googleEnums(sub)
		}
	case object:
		for key, v := range node {
			switch key {
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies":
				children, _ := v.(object)
				for _, child := range children {
					googleEnums(child)
				}
			case "additionalProperties", "unevaluatedProperties", "propertyNames", "items", "prefixItems",
				"additionalItems", "unevaluatedItems", "contains", "allOf", "anyOf", "oneOf", "not", "if", "then", "else", "contentSchema":
				googleEnums(v)
			}
		}
		if _, exists := node["enum"]; exists {
			return
		}
		switch node["const"].(type) {
		case string, float64:
			node["enum"] = []any{node["const"]}
			delete(node, "const")
		}
	}
}
