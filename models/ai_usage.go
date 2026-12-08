package models

import (
	"regexp"
	"strings"
)

// AI metrics only count Claude and GPT usage. Other families were free-tier trials whose
// heartbeats still count toward time.
var (
	countedAIFamilies = []string{"claude", "sonnet", "opus", "haiku", "fable", "gpt", "codex"}
	otherAIFamilies   = []string{"nemotron", "gemini", "deepseek", "step", "qwen", "opencode"}
	// "M" is too short for a prefix, so it matches as a whole name with an optional version, like M2.
	otherAIFamilyM = regexp.MustCompile(`^m\d*([^a-z0-9]|$)`)
)

// CountsAsAIUsage reports whether AI telemetry counts in AI metrics. The family comes from the AI
// model or, without one, from the editor, which agents such as Gemini report under their own name.
// Families match by prefix, so canonical ids like claude-opus-5-5 or deepseek-4-flash-free work too.
// Usage without an identifiable model, such as Zed or a browser, is kept.
func CountsAsAIUsage(aiModel, editor string) bool {
	name := strings.ToLower(strings.TrimSpace(aiModel))
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(editor))
	}
	for _, family := range countedAIFamilies {
		if strings.HasPrefix(name, family) {
			return true
		}
	}
	for _, family := range otherAIFamilies {
		if strings.HasPrefix(name, family) {
			return false
		}
	}
	return !otherAIFamilyM.MatchString(name)
}

func (h *Heartbeat) CountsAsAIUsage() bool {
	return CountsAsAIUsage(h.AIModel, h.Editor)
}
