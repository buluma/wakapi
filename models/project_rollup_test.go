package models

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lowerAlias(project string) string { return strings.ToLower(project) }

func TestNewProjectRollups(t *testing.T) {
	rollups := NewProjectRollups(
		map[string]time.Duration{"app": 90 * time.Minute, "tokens-only": time.Hour, "plain": 30 * time.Minute},
		[]ProjectAIActivity{
			{Project: "app", AISession: "s1", AILineChanges: 30, AILineChurn: 40, AIInputTokens: 1000, AICachedInputTokens: 500, AIOutputTokens: 100, Prompts: 2, PromptChars: 300},
			// An aliased project merges into "app", and the same session ID stays one session.
			{Project: "APP", AISession: "s1", AILineChanges: -5, AILineChurn: 5, Prompts: 1, PromptChars: 60},
			{Project: "app", AISession: "s2", Prompts: 4, PromptChars: 200, AIOutputTokens: 50},
			{Project: "app", HumanLineChanges: 10, HumanLineChurn: 15, HumanReports: 3},
			{Project: "tokens-only", AISession: "s3", AIInputTokens: 20, Prompts: 1, PromptChars: 7},
			{Project: "", AISession: "orphan", AIInputTokens: 11, Prompts: 1, PromptChars: 10},
			{Project: "<<LAST_PROJECT>>", AIOutputTokens: 4, AILineChanges: 2, AILineChurn: 2},
			// Other AI families are left out of every AI figure.
			{Project: "app", AISession: "s9", Editor: "Gemini", AILineChanges: 500, AIInputTokens: 9000, AILineChurn: 500, Prompts: 30, PromptChars: 3000},
			{Project: "", AIModel: "deepseek-4-flash-free", AIInputTokens: 77, Prompts: 3},
		},
		lowerAlias,
		nil,
	)

	app := rollups.Get("app")
	require.NotNil(t, app)
	assert.Equal(t, 90*time.Minute, app.Time)
	assert.Equal(t, int64(25), app.AILineChanges)
	assert.Equal(t, int64(10), app.HumanLineChanges)
	assert.Equal(t, int64(7), app.Prompts)
	assert.Equal(t, 2, app.SessionCount())
	assert.Equal(t, int64(1650), app.TotalTokens())
	share, ok := app.AIShare()
	require.True(t, ok)
	// AI churn 45 against human churn 15.
	assert.InDelta(t, 75.0, share, 0.001)
	assert.True(t, app.HasAIActivity())

	tokensOnly := rollups.Get("tokens-only")
	require.NotNil(t, tokensOnly)
	assert.True(t, tokensOnly.HasAIActivity())
	_, ok = tokensOnly.AIShare()
	assert.False(t, ok, "missing human telemetry is No data, not 0%")

	plain := rollups.Get("plain")
	require.NotNil(t, plain)
	assert.Equal(t, 30*time.Minute, plain.Time)
	assert.False(t, plain.HasAIActivity())

	assert.Nil(t, rollups.Get("missing"))

	assert.Equal(t, int64(2), rollups.Unattributed.AILineChanges)
	assert.Equal(t, int64(11), rollups.Unattributed.AIInputTokens)
	assert.Equal(t, int64(4), rollups.Unattributed.AIOutputTokens)
	assert.Equal(t, int64(1), rollups.Unattributed.Prompts)
	assert.Equal(t, 1, rollups.Unattributed.SessionCount())
	assert.Zero(t, rollups.Unattributed.Time)
}

func TestProjectRollup_AIShareMeasuredZero(t *testing.T) {
	// Human edits that net to zero still count as recorded changes.
	rollup := ProjectRollup{AICodingStats: AICodingStats{HumanReports: 2}, HumanLineChurn: 6}
	share, ok := rollup.AIShare()
	require.True(t, ok)
	assert.Zero(t, share)

	rollup = ProjectRollup{AICodingStats: AICodingStats{AILineChanges: 3}, AILineChurn: 3}
	_, ok = rollup.AIShare()
	assert.False(t, ok)
}

func TestMetricFormatting(t *testing.T) {
	assert.Equal(t, "–", Metric{}.String())
	assert.Equal(t, "0", Metric{0, true}.String())
	assert.Equal(t, "4.5", Metric{4.5, true}.String())
	assert.Equal(t, "3", Metric{3, true}.String())
	assert.Equal(t, "58.8", Metric{58.75, true}.String())
	assert.Equal(t, "12,346", Metric{12345.6, true}.String())
	// Small non-zero figures keep two significant digits instead of rounding to 0.
	assert.Equal(t, "0.036", Metric{20.0 / 560, true}.String())
	assert.Equal(t, "0.5", Metric{0.5, true}.String())
	assert.Equal(t, "0.96", Metric{0.9649, true}.String())
	assert.Equal(t, "1", Metric{0.999, true}.String())
	assert.Equal(t, "0.0012", Metric{0.00123, true}.String())
	assert.Equal(t, "<0.000001", Metric{1e-9, true}.String())
	assert.Equal(t, "75%", Metric{74.6, true}.Percent())
}

func TestProjectRollup_SessionMetrics(t *testing.T) {
	rollups := NewProjectRollups(nil, []ProjectAIActivity{
		{Project: "p", AISession: "a", Prompts: 1, PromptChars: 100, AIInputTokens: 10},
		{Project: "p", AISession: "b", Prompts: 2, PromptChars: 50, AIOutputTokens: 20},
		{Project: "p", AISession: "c", Prompts: 6, PromptChars: 600, AICachedInputTokens: 60},
		{Project: "p", AISession: "d", Prompts: 9, PromptChars: 90},
		// Sessions that record no prompts, like browser chats, are left out of per-session prompt figures.
		{Project: "p", AISession: "e", AIOutputTokens: 10},
		// Prompts outside a session count toward prompt totals but not per-session figures.
		{Project: "p", Prompts: 2, PromptChars: 160, AIInputTokens: 10},
	}, lowerAlias, nil)
	p := rollups.Get("p")
	require.NotNil(t, p)

	assert.Equal(t, 5, p.SessionCount())
	assert.Equal(t, 4, p.SessionsWithPrompts())
	assert.Equal(t, Metric{4.5, true}, p.AveragePromptsPerSession())
	assert.Equal(t, Metric{4, true}, p.MedianPromptsPerSession())
	assert.Equal(t, Metric{1000.0 / 20, true}, p.AveragePromptLength())
	// Session means are 100, 25, 100 and 10.
	assert.Equal(t, Metric{58.75, true}, p.AveragePromptLengthPerSession())
	assert.Equal(t, Metric{110.0 / 20, true}, p.TokensPerPrompt())
	assert.Equal(t, Metric{100.0 / 5, true}, p.TokensPerSession())

	odd := NewProjectRollups(nil, []ProjectAIActivity{
		{Project: "q", AISession: "a", Prompts: 5},
		{Project: "q", AISession: "b", Prompts: 1},
		{Project: "q", AISession: "c", Prompts: 3},
	}, lowerAlias, nil).Get("q")
	assert.Equal(t, Metric{3, true}, odd.MedianPromptsPerSession())

	noPrompts := NewProjectRollups(nil, []ProjectAIActivity{
		{Project: "r", AISession: "a", AIInputTokens: 10},
	}, lowerAlias, nil).Get("r")
	assert.Equal(t, 0, noPrompts.SessionsWithPrompts())
	assert.False(t, noPrompts.AveragePromptsPerSession().Valid)
	assert.False(t, noPrompts.MedianPromptsPerSession().Valid)

	var empty ProjectRollup
	assert.False(t, empty.AveragePromptsPerSession().Valid)
	assert.False(t, empty.MedianPromptsPerSession().Valid)
	assert.False(t, empty.AveragePromptLength().Valid)
	assert.False(t, empty.AveragePromptLengthPerSession().Valid)
	assert.False(t, empty.TokensPerPrompt().Valid)
	assert.False(t, empty.TokensPerSession().Valid)
}
