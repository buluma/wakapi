package models

import (
	"regexp"
	"strings"
)

// AI metrics only count Claude and GPT usage. Other families were free-tier trials whose
// heartbeats still count toward time.
var (
	countedAIFamilies = []string{"claude", "sonnet", "opus", "haiku", "fable", "gpt", "codex"}
	claudeFamilies    = []string{"claude", "sonnet", "opus", "haiku", "fable"}
	otherAIFamilies   = []string{"nemotron", "gemini", "deepseek", "step", "qwen", "opencode"}
	// "M" is too short for a prefix, so it matches as a whole name with an optional version, like M2.
	otherAIFamilyM = regexp.MustCompile(`^m\d*([^a-z0-9]|$)`)
)

// CountsAsAIUsage reports whether AI telemetry counts in AI metrics. A known AI model decides on
// its own: only Claude and GPT families count, so every other model id (including ones not listed
// here, like gemma-4-31b-it or the open-weight gpt-oss-120b) is left out. Without a model, the
// family comes from the editor, which agents such as Gemini report under their own name.
// Families match by prefix, so canonical ids like claude-opus-5-5 or deepseek-4-flash-free work too.
// Usage without an identifiable model, such as Zed or a browser, is kept.
func CountsAsAIUsage(aiModel, editor string) bool {
	if model := strings.ToLower(strings.TrimSpace(aiModel)); model != "" && model != "unknown" {
		return isCountedAIFamily(model)
	}
	name := strings.ToLower(strings.TrimSpace(editor))
	if isCountedAIFamily(name) {
		return true
	}
	for _, family := range otherAIFamilies {
		if strings.HasPrefix(name, family) {
			return false
		}
	}
	return !otherAIFamilyM.MatchString(name)
}

// IsClaudeModel reports whether an AI model id belongs to the Claude family, the only one with cache writes.
func IsClaudeModel(aiModel string) bool {
	model := strings.ToLower(strings.TrimSpace(aiModel))
	for _, family := range claudeFamilies {
		if strings.HasPrefix(model, family) {
			return true
		}
	}
	return false
}

func isCountedAIFamily(name string) bool {
	if strings.HasPrefix(name, "gpt-oss") { // OpenAI's open-weight models, run on free tiers
		return false
	}
	for _, family := range countedAIFamilies {
		if strings.HasPrefix(name, family) {
			return true
		}
	}
	return false
}

func (h *Heartbeat) CountsAsAIUsage() bool {
	return CountsAsAIUsage(h.AIModel, h.Editor)
}
