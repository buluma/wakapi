package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeAIModel(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		// model tokens as sent in the user agent (family/version-effort)
		{"opus/5-5", "claude-opus-5-5"},
		{"opus/5", "claude-opus-5"},
		{"opus/4-8", "claude-opus-4-8"},
		{"opus/4.1-medium", "claude-opus-4-1"},
		{"opus/4.6-thinking", "claude-opus-4-6"},
		{"sonnet/5-5", "claude-sonnet-5-5"},
		{"sonnet/4-6", "claude-sonnet-4-6"},
		{"sonnet/4.6-thinking", "claude-sonnet-4-6"},
		{"haiku/5-5", "claude-haiku-5-5"},
		{"haiku/4-5-20251001", "claude-haiku-4-5-20251001"},
		{"haiku/4.5", "claude-haiku-4-5"},
		{"fable/5-2", "claude-fable-5-2"},
		{"claude/4.6-opus-high-thinking", "claude-opus-4-6"},       // cursor
		{"claude/4.6-sonnet-medium-thinking", "claude-sonnet-4-6"}, // cursor
		{"claude-3-5-sonnet/20241022", "claude-3-5-sonnet-20241022"},
		{"gpt/6.2-sol-medium", "gpt-6.2-sol"},
		{"gpt/6.1-terra-low", "gpt-6.1-terra"},
		{"gpt/6-luna-xhigh", "gpt-6-luna"},
		{"gpt/6.2-astra", "gpt-6.2-astra"},
		{"gpt/5.3-codex-medium", "gpt-5.3-codex"},
		{"gpt/5.4-mini-low", "gpt-5.4-mini"},
		{"gpt/5.5", "gpt-5.5"},
		{"gpt-oss/120b-medium", "gpt-oss-120b"},
		{"gemini/3.5-flash-lite", "gemini-3.5-flash-lite"},
		{"gemini/3.1-pro-high", "gemini-3.1-pro"},
		{"gemini/3-flash-preview", "gemini-3-flash-preview"},
		{"nemotron/3-super-120b-a12b:free", "nemotron-3-super-120b-a12b:free"},
		{"qwen/3.8-max-free", "qwen-3.8-max-free"},
		{"M/3.0", "m-3.0"},
		{"step/3.7-flash", "step-3.7-flash"},
		// free-tier markers are part of the id and must be kept
		{"deepseek/4-flash-free", "deepseek-4-flash-free"},
		{"m/2.5-free", "m-2.5-free"},
		{"m/3:free", "m-3:free"},
		{"nemotron/3-ultra-free", "nemotron-3-ultra-free"},
		{"oss/120b:free", "oss-120b:free"},
		{"fast/1:optimized:free", "fast-1:optimized:free"},
		{"gemma/4-26b-a4b-it:free", "gemma-4-26b-a4b-it:free"},
		{"antigravity/unknown", "antigravity"},
		// values without a version: only the family is known, keep it lower-cased
		{"Gpt", "gpt"},
		{"Opus", "opus"},
		{"M", "m"},
		{" gpt/ ", "gpt"},
		// already canonical ids are kept
		{"claude-opus-5-5", "claude-opus-5-5"},
		{"Claude-3-5-sonnet", "claude-3-5-sonnet"},
		{"gpt-6.2-sol", "gpt-6.2-sol"},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, NormalizeAIModel(tt.in))
		})
	}
}

func TestIsSpecificAIModel(t *testing.T) {
	assert.True(t, IsSpecificAIModel("claude-opus-5-5"))
	assert.True(t, IsSpecificAIModel("claude-3-5-sonnet"))
	assert.True(t, IsSpecificAIModel("gpt-4o"))
	assert.False(t, IsSpecificAIModel("Opus"))
	assert.False(t, IsSpecificAIModel("gpt"))
	assert.False(t, IsSpecificAIModel("M"))
	assert.False(t, IsSpecificAIModel(""))
}

// user agents as seen in production (os versions shortened)
func TestNormalizeAIAttribution(t *testing.T) {
	tests := []struct {
		name       string
		editor     string
		aiModel    string
		ua         string
		wantEditor string
		wantModel  string
	}{
		{
			"model family stored as editor (codex in vscode)",
			"Gpt", "",
			"wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 gpt/6.1-terra-low codex-vscode/0.155.0 Helium/0.14.5.1-0.14.5.1 macos-wakatime/5.28.5",
			"codex-vscode", "gpt-6.1-terra",
		},
		{
			"model family stored as editor (codex exec)",
			"Gpt", "",
			"wakatime/v2.28.4 (darwin-25.0.0-arm64) go1.27.3 gpt/6-luna-high codex-exec/0.173.0 Helium/0.22.2.1-0.22.2.1 macos-wakatime/5.28.5",
			"codex-exec", "gpt-6-luna",
		},
		{
			"model family stored as editor without a harness",
			"Nemotron", "",
			"wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 nemotron/3-super-120b-a12b OpenClaw Helium/0.14.5.1-0.14.5.1 macos-wakatime/5.28.5",
			"Helium", "nemotron-3-super-120b-a12b",
		},
		{
			"model family stored as editor, single letter family",
			"M", "",
			"wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 m/2.5-free Helium/0.14.5.1-0.14.5.1 macos-wakatime/5.28.5",
			"Helium", "m-2.5-free",
		},
		{
			"harness as editor, model missing",
			"Claude-code", "",
			"wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 sonnet/5 claude-code/2.1.263",
			"Claude-code", "claude-sonnet-5",
		},
		{
			"family stored as model",
			"Claude", "Opus",
			"wakatime/v2.28.4 (darwin-25.0.0-arm64) go1.27.3 opus/5-5 claude-code/2.1.336",
			"Claude", "claude-opus-5-5",
		},
		{
			"family stored as model, editor not the harness",
			"Zed", "Gpt",
			"wakatime/v2.28.4 (darwin-25.0.0-arm64) go1.27.3 gpt/6.2-sol-medium Zed/1.31.0-20261202.153132 codex-vscode/0.174.0 macos-wakatime/5.28.5",
			"Zed", "gpt-6.2-sol",
		},
		{
			"specific model is never overwritten",
			"Claude", "claude-3-5-sonnet",
			"wakatime/v2.28.4 (darwin-25.0.0-arm64) go1.27.3 opus/5-5 claude-code/2.1.336",
			"Claude", "claude-3-5-sonnet",
		},
		{
			"no model in user agent, family only lower-cased",
			"Claude", "Opus",
			"wakatime/v2.28.4 (darwin-25.0.0-arm64) go1.27.3 claude-code/2.1.336",
			"Claude", "opus",
		},
		{
			"no model anywhere",
			"Helium", "",
			"wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 Helium/0.14.5.1-0.14.5.1 macos-wakatime/5.28.5",
			"Helium", "",
		},
		{
			"unparsable user agent",
			"Gpt", "",
			"",
			"Gpt", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			editor, aiModel := NormalizeAIAttribution(tt.editor, tt.aiModel, tt.ua)
			assert.Equal(t, tt.wantEditor, editor)
			assert.Equal(t, tt.wantModel, aiModel)
		})
	}
}
