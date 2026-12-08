package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCountsAsAIUsage(t *testing.T) {
	for _, tc := range []struct {
		aiModel, editor string
		counted         bool
	}{
		// Claude and GPT families, by model or by editor, including canonical ids.
		{"Opus", "", true},
		{"Sonnet", "", true},
		{"Haiku", "", true},
		{"Fable", "", true},
		{"claude-opus-5-5", "", true},
		{"Claude-opus-5-5", "Zed", true},
		{"gpt-6.2-sol", "", true},
		{"GPT", "", true},
		{"Codex-mini", "", true},
		{"", "Claude-code", true},
		{"", "Codex-cli", true},
		// No identifiable model is kept.
		{"", "Zed", true},
		{"", "Helium", true},
		{"", "", true},
		{"  ", "VS Code", true},
		{"Unattributed", "", true},
		// Other families are left out, by model or, without one, by editor.
		{"", "Gemini", false},
		{"gemini-3-pro", "Zed", false},
		{"", "Nemotron", false},
		{"nemotron-ultra", "", false},
		{"", "Deepseek", false},
		{"deepseek-4-flash-free", "Claude-code", false},
		{"", "M", false},
		{"M2", "", false},
		{"", "Step", false},
		{"step-3", "", false},
		{"", "Qwen-code-cli", false},
		{"qwen3-coder", "", false},
		{"", "Opencode-cli", false},
		// The model decides when it is set, whatever the editor.
		{"claude-opus-5-5", "Opencode-cli", true},
		// Families only match from the start of a name.
		{"", "Mstep", true},
		{"", "Macvim", true},
	} {
		hb := Heartbeat{AIModel: tc.aiModel, Editor: tc.editor}
		assert.Equal(t, tc.counted, hb.CountsAsAIUsage(), "ai_model=%q editor=%q", tc.aiModel, tc.editor)
		assert.Equal(t, tc.counted, CountsAsAIUsage(tc.aiModel, tc.editor))
	}
}
