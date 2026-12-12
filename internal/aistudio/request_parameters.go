package aistudio

import (
	"encoding/json"
	"strings"
)

// UpstreamGenerationParameters is the sampling and thinking subset sent to the provider.
// Missing fields were not sent, even if the provider applies its own defaults.
type UpstreamGenerationParameters struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	TopP            *float64 `json:"top_p,omitempty"`
	MaxOutputTokens *int64   `json:"max_output_tokens,omitempty"`
	Thinking        string   `json:"thinking,omitempty"`
	ThinkingBudget  *int64   `json:"thinking_budget,omitempty"`
}

// generationParameters extracts parameters from the encoded request, not the
// requested config: encoders can fill defaults, clamp limits, or omit fields.
func (rpc RPCRequest) generationParameters() *UpstreamGenerationParameters {
	if rpc.encodedParameters != nil {
		return rpc.encodedParameters
	}
	if rpc.Meta != nil && rpc.Meta.parameters != nil {
		return rpc.Meta.parameters
	}
	var parameters UpstreamGenerationParameters
	var level int64
	switch rpc.Method {
	case "GenerateContent":
		fields, _ := wireArray(rpc.Body)
		config, _ := wireArray(rawAt(fields, 3))
		_ = json.Unmarshal(rawAt(config, 3), &parameters.MaxOutputTokens)
		_ = json.Unmarshal(rawAt(config, 4), &parameters.Temperature)
		_ = json.Unmarshal(rawAt(config, 5), &parameters.TopP)
		thinking, _ := wireArray(rawAt(config, 16))
		_ = json.Unmarshal(rawAt(thinking, 1), &parameters.ThinkingBudget)
		_ = json.Unmarshal(rawAt(thinking, 3), &level)
		level = catalogThinkingLevel(level)
	case "CreateInteraction", "CreateInteractionStream":
		fields, _ := wireArray(rpc.Body)
		interaction, _ := wireArray(rawAt(fields, 3))
		target, _ := wireArray(rawAt(interaction, 17))
		config, _ := wireArray(rawAt(target, 1))
		_ = json.Unmarshal(rawAt(config, 0), &parameters.Temperature)
		_ = json.Unmarshal(rawAt(config, 1), &parameters.TopP)
		_ = json.Unmarshal(rawAt(config, 7), &parameters.MaxOutputTokens)
		var wireLevel int64
		_ = json.Unmarshal(rawAt(config, 5), &wireLevel)
		level = interactionCatalogThinkingLevel(wireLevel)
	case assistantStreamMethod, assistantOfflineMethod:
		fields, _ := wireArray(rpc.Body)
		index := 6
		if rpc.Method == assistantOfflineMethod {
			index = 18
		}
		thinking, _ := wireArray(rawAt(fields, index))
		_ = json.Unmarshal(rawAt(thinking, 3), &level)
	default:
		return nil
	}
	parameters.Thinking = strings.ToLower(buildThinkingLevels[level])
	return &parameters
}

// encodedGenerationParameters projects the wire config without materializing a split media body.
func encodedGenerationParameters(config []any, interaction bool) *UpstreamGenerationParameters {
	var parameters UpstreamGenerationParameters
	var level int64
	if interaction {
		parameters.Temperature = wireNumber[float64](config, 0)
		parameters.TopP = wireNumber[float64](config, 1)
		parameters.MaxOutputTokens = wireNumber[int64](config, 7)
		wireLevel, _ := valueAt(config, 5).(int64)
		level = interactionCatalogThinkingLevel(wireLevel)
	} else {
		parameters.MaxOutputTokens = wireNumber[int64](config, 3)
		parameters.Temperature = wireNumber[float64](config, 4)
		parameters.TopP = wireNumber[float64](config, 5)
		thinking, _ := valueAt(config, 16).([]any)
		parameters.ThinkingBudget = wireNumber[int64](thinking, 1)
		wireLevel, _ := valueAt(thinking, 3).(int64)
		level = catalogThinkingLevel(wireLevel)
	}
	parameters.Thinking = strings.ToLower(buildThinkingLevels[level])
	return &parameters
}

func wireNumber[T int64 | float64](values []any, index int) *T {
	if number, ok := valueAt(values, index).(T); ok {
		return &number
	}
	return nil
}

func interactionCatalogThinkingLevel(wireLevel int64) int64 {
	for level, code := range interactionThinkingLevels {
		if code == wireLevel {
			return level
		}
	}
	return 0
}
