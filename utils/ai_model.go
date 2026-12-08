package utils

import (
	"strings"

	"github.com/duke-git/lancet/v2/condition"
	set "github.com/duke-git/lancet/v2/datastructure/set"
)

// Anthropic model families, reported by Claude Code as e.g. "opus/5-5" and by Cursor as e.g. "claude/4.6-opus-high-thinking", whose canonical ids are "claude-<family>-<version>" (e.g. "claude-opus-5-5")
var claudeModelFamilies = set.New[string]("opus", "sonnet", "haiku", "fable")

// Reasoning effort / thinking suffixes that AI harnesses append to the model version (e.g. "gpt/6.1-terra-low"). They are a request setting, not part of the model id.
// Free-tier markers ("-free", ":free") are deliberately not in here, because they are part of the model id (free-tier usage is told apart by them).
var aiModelEffortSuffixes = []string{"-xhigh", "-high", "-medium", "-low", "-minimal", "-thinking"}

// NormalizeAIModel turns an AI model as reported by a client into a canonical model id.
//
// It accepts the "<family>/<version>" token that wakatime-cli prepends to the user agent of AI heartbeats (e.g. "gpt/6.2-sol-medium" -> "gpt-6.2-sol", "opus/5-5" -> "claude-opus-5-5"),
// as well as plain values (e.g. "claude-opus-5-5" or "Opus"), which are only lower-cased. When only a family is known (e.g. "Gpt"), the lower-cased family is returned, no version is guessed.
func NormalizeAIModel(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	family, version, isToken := strings.Cut(model, "/")
	if !isToken {
		return model
	}
	family, version = strings.TrimSpace(family), trimAIModelEffort(strings.TrimSpace(version))
	if version == "" || version == "unknown" {
		return family
	}

	if family == "claude" { // cursor style, e.g. "claude/4.6-opus" (version first, family second)
		if parts := strings.SplitN(version, "-", 3); len(parts) >= 2 && claudeModelFamilies.Contain(parts[1]) {
			family = parts[1]
			version = strings.Join(append(parts[:1], parts[2:]...), "-")
		}
	}

	if claudeModelFamilies.Contain(family) {
		return "claude-" + family + "-" + strings.ReplaceAll(version, ".", "-")
	}
	return family + "-" + version
}

// IsSpecificAIModel tells whether an AI model names a concrete model (e.g. "claude-opus-5-5", "gpt-4o") rather than just a family (e.g. "Opus", "gpt").
func IsSpecificAIModel(model string) bool {
	return strings.ContainsAny(model, "0123456789")
}

// NormalizeAIAttribution corrects the editor and AI model of an AI heartbeat from its user agent.
// Heartbeats that WakaTime parsed, or that older versions of Wakapi stored, have the model family as their editor (e.g. "Gpt") and no or only a family as their AI model.
// The model is taken from the user agent unless the heartbeat already has a specific one, and the editor is replaced by the one parsed from the user agent only where it is the model family.
func NormalizeAIAttribution(editor, aiModel, userAgent string) (string, string) {
	parsed, _ := ParseUserAgent(userAgent)

	if !IsSpecificAIModel(aiModel) {
		aiModel = NormalizeAIModel(condition.Ternary[bool, string](parsed.AIModel != "", parsed.AIModel, aiModel))
	}
	if parsed.aiModelFamily != "" && parsed.Editor != "" && strings.EqualFold(editor, parsed.aiModelFamily) {
		editor = parsed.Editor
	}
	return editor, aiModel
}

func trimAIModelEffort(version string) string {
	for trimmed := true; trimmed; {
		trimmed = false
		for _, suffix := range aiModelEffortSuffixes {
			if v, ok := strings.CutSuffix(version, suffix); ok && v != "" {
				version, trimmed = v, true
			}
		}
	}
	return version
}
