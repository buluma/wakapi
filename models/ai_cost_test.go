package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	rateStart  = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rateChange = rateStart.AddDate(0, 0, 3)
)

// testRates price claude-opus-5-5 at $4 / $20 / $0.20 / $5 per 1M prompt / completion / cache read /
// cache write tokens, doubling the prompt rate at rateChange, and gpt-6.2-sol at $2 / $10 / $0.10 with
// a 1.5 multiplier.
func testRates() *AIRates {
	return NewAIRates([]AIModelRate{
		{Model: "claude-opus-5-5", EffectiveFromMs: rateStart.UnixMilli(), Available: true, Prompt: 4, Completion: 20, CacheRead: 0.2, CacheWrite: 5, Multiplier: 1},
		{Model: "claude-opus-5-5", EffectiveFromMs: rateChange.UnixMilli(), Available: true, Prompt: 8, Completion: 20, CacheRead: 0.2, CacheWrite: 5, Multiplier: 1},
		{Model: "gpt-6.2-sol", EffectiveFromMs: rateStart.UnixMilli(), Available: true, Prompt: 2, Completion: 10, CacheRead: 0.1, Multiplier: 1.5},
		// Removed from Oh My CPA, which keeps the last available rate.
		{Model: "gpt-6.2-sol", EffectiveFromMs: rateChange.UnixMilli(), Available: false, Prompt: 99, Completion: 99, CacheRead: 99, Multiplier: 1},
		{Model: "gemini-3.5-flash-lite", EffectiveFromMs: rateStart.UnixMilli(), Available: true, Prompt: 1, Completion: 1, CacheRead: 1, Multiplier: 1},
	})
}

func usage(model string, at time.Time, input, cached, output int64) ProjectAIActivity {
	return ProjectAIActivity{Project: "p", AISession: "s", AIModel: model, RatesAt: at,
		AICodingStats: AICodingStats{AIInputTokens: input, AICachedInputTokens: cached, AIOutputTokens: output}}
}

func TestAIRates_At(t *testing.T) {
	rates := testRates()
	assert.Equal(t, []time.Time{time.UnixMilli(rateStart.UnixMilli()), time.UnixMilli(rateChange.UnixMilli())}, rates.Changes(), "unavailable versions do not split periods")

	_, ok := rates.At("claude-opus-5-5", rateStart.Add(-time.Millisecond))
	assert.False(t, ok, "no rate before the first version")
	rate, ok := rates.At("claude-opus-5-5", rateStart)
	require.True(t, ok)
	assert.Equal(t, 4.0, rate.Prompt)
	rate, _ = rates.At("claude-opus-5-5", rateChange.Add(time.Hour))
	assert.Equal(t, 8.0, rate.Prompt)
	rate, ok = rates.At("gpt-6.2-sol", rateChange.Add(time.Hour))
	require.True(t, ok, "a removed model keeps its last available rate")
	assert.Equal(t, 2.0, rate.Prompt)
	_, ok = rates.At("gpt", rateChange)
	assert.False(t, ok)
	_, ok = (*AIRates)(nil).At("gpt-6.2-sol", rateChange)
	assert.False(t, ok)
}

func TestPriceAIActivity(t *testing.T) {
	rates := testRates()

	// Cached input is priced once, at the cache read rate: 1M × $4 + 2M × $0.20 + 0.5M × $20.
	cost := PriceAIActivity(usage("claude-opus-5-5", rateStart, 1_000_000, 2_000_000, 500_000), rates)
	assert.InDelta(t, 14.4, cost.USD, 1e-9)
	assert.Equal(t, AICost{USD: cost.USD, Tokens: 3_500_000, PricedTokens: 3_500_000}, cost)
	assert.True(t, cost.FullyPriced())

	// After the rate change the prompt rate doubles.
	assert.InDelta(t, 18.4, PriceAIActivity(usage("claude-opus-5-5", rateChange, 1_000_000, 2_000_000, 500_000), rates).USD, 1e-9)

	// The multiplier scales the whole row: (1M × $2 + 1M × $0.10 + 1M × $10) × 1.5.
	assert.InDelta(t, 18.15, PriceAIActivity(usage("gpt-6.2-sol", rateStart, 1_000_000, 1_000_000, 1_000_000), rates).USD, 1e-9)

	for _, model := range []string{"gpt", "claude-opus-9", ""} {
		cost := PriceAIActivity(usage(model, rateStart, 10, 20, 30), rates)
		assert.Equal(t, AICost{Tokens: 60, NoRateTokens: 60}, cost, model)
		assert.False(t, cost.Priced())
	}
	assert.Equal(t, AICost{Tokens: 60, NoRateTokens: 60}, PriceAIActivity(usage("claude-opus-5-5", time.Time{}, 10, 20, 30), rates), "usage before the first rate is unpriced")

	// Without a cache split the input is still fresh input (producers never folded cache reads into
	// it), so it is priced; only the cache reads are missing, which makes the estimate partial.
	unsplit := usage("claude-opus-5-5", rateStart, 1_000_000, 0, 500_000)
	unsplit.UnsplitInputTokens, unsplit.UnsplitOutputTokens = 1_000_000, 500_000
	cost = PriceAIActivity(unsplit, rates)
	assert.InDelta(t, 14.0, cost.USD, 1e-9)
	assert.Equal(t, AICost{USD: cost.USD, Tokens: 1_500_000, PricedTokens: 1_500_000, NoCacheSplitTokens: 1_500_000}, cost)
	assert.True(t, cost.Priced())
	assert.False(t, cost.FullyPriced(), "cache reads were not reported")
	assert.Equal(t, "100%", cost.Coverage())

	// Without a rate, tokens without a cache split are unpriced for the missing rate alone.
	unsplitNoRate := usage("gpt", rateStart, 10, 0, 5)
	unsplitNoRate.UnsplitInputTokens, unsplitNoRate.UnsplitOutputTokens = 10, 5
	assert.Equal(t, AICost{Tokens: 15, NoRateTokens: 15}, PriceAIActivity(unsplitNoRate, rates))

	// A row mixing heartbeats with and without a cache split prices all of it:
	// 1.5M × $4 + 2M × $0.20 + 0.6M × $20.
	mixed := usage("claude-opus-5-5", rateStart, 1_500_000, 2_000_000, 600_000)
	mixed.UnsplitInputTokens, mixed.UnsplitOutputTokens = 500_000, 100_000
	cost = PriceAIActivity(mixed, rates)
	assert.InDelta(t, 18.4, cost.USD, 1e-9)
	assert.Equal(t, int64(4_100_000), cost.PricedTokens)
	assert.Equal(t, int64(600_000), cost.NoCacheSplitTokens)
	assert.Equal(t, "100%", cost.Coverage())
	assert.False(t, cost.FullyPriced())
}

func TestPriceAIActivity_CacheWrites(t *testing.T) {
	rates := testRates()

	// Cache writes are priced at their own rate: 1M × $4 + 2M × $5 + 3M × $0.20 + 0.5M × $20.
	written := usage("claude-opus-5-5", rateStart, 1_000_000, 3_000_000, 500_000)
	written.AICacheWriteTokens = 2_000_000
	cost := PriceAIActivity(written, rates)
	assert.InDelta(t, 24.6, cost.USD, 1e-9)
	assert.Equal(t, AICost{USD: cost.USD, Tokens: 6_500_000, PricedTokens: 6_500_000}, cost)
	assert.True(t, cost.FullyPriced())

	// Older Claude heartbeats without the field carry cache writes inside input, priced at the input
	// rate, and are counted so the note can say so.
	old := usage("claude-opus-5-5", rateStart, 1_000_000, 3_000_000, 500_000)
	old.CacheWritesInInputTokens = 1_000_000
	cost = PriceAIActivity(old, rates)
	assert.InDelta(t, 14.6, cost.USD, 1e-9)
	assert.Equal(t, int64(1_000_000), cost.CacheWritesInInputTokens)
	assert.True(t, cost.FullyPriced(), "cache writes in input are priced, only at the input rate")

	// Producers without cache writes, like Codex, never send the field: nothing to note.
	gpt := usage("gpt-6.2-sol", rateStart, 1_000_000, 0, 0)
	gpt.CacheWritesInInputTokens = 1_000_000
	assert.Zero(t, PriceAIActivity(gpt, rates).CacheWritesInInputTokens)
}

func TestProjectRollup_CacheWriteTokens(t *testing.T) {
	written := usage("claude-opus-5-5", rateStart, 10, 30, 5)
	written.AICacheWriteTokens = 20
	rollup := NewProjectRollups(nil, []ProjectAIActivity{written}, lowerAlias, testRates()).Get("p")
	require.NotNil(t, rollup)
	assert.Equal(t, int64(20), rollup.AICacheWriteTokens)
	assert.Equal(t, int64(65), rollup.TotalTokens())
	assert.Equal(t, int64(65), rollup.Sessions["s"].Tokens)
}

func TestProjectRollups_Cost(t *testing.T) {
	rates := testRates()
	lines := func(a ProjectAIActivity, churn int64, prompts int64) ProjectAIActivity {
		a.AILineChurn, a.Prompts = churn, prompts
		return a
	}
	rollups := NewProjectRollups(nil, []ProjectAIActivity{
		// One session spanning the rate change is priced per period.
		lines(usage("claude-opus-5-5", rateStart, 1_000_000, 0, 0), 40, 2),
		lines(usage("claude-opus-5-5", rateChange, 1_000_000, 0, 0), 40, 2),
		// Other AI families are left out, even with a rate.
		lines(usage("gemini-3.5-flash-lite", rateStart, 1_000_000, 0, 0), 500, 9),
		{Project: "partial", AISession: "a", AIModel: "gpt-6.2-sol", RatesAt: rateStart, AICodingStats: AICodingStats{AIOutputTokens: 1_000_000}, AILineChurn: 10, Prompts: 1},
		{Project: "partial", AISession: "b", AIModel: "gpt", RatesAt: rateStart, AICodingStats: AICodingStats{AIOutputTokens: 3_000_000}, AILineChurn: 30, Prompts: 1},
		// Lines without a model are not paired with any model's cost.
		{Project: "partial", AISession: "z", Editor: "Zed", AILineChurn: 5},
		{Project: "nosplit", AISession: "c", AIModel: "claude-opus-5-5", RatesAt: rateStart, AICodingStats: AICodingStats{AIInputTokens: 50, AIOutputTokens: 5}, UnsplitInputTokens: 50, UnsplitOutputTokens: 5, Prompts: 1},
		{Project: "", AISession: "d", AIModel: "gpt-6.2-sol", RatesAt: rateStart, AICodingStats: AICodingStats{AIOutputTokens: 2_000_000}},
	}, lowerAlias, rates)

	p := rollups.Get("p")
	require.NotNil(t, p)
	assert.InDelta(t, 12.0, p.Cost.USD, 1e-9)
	assert.True(t, p.Cost.FullyPriced())
	assert.Equal(t, "$12.00", p.Cost.String())
	assert.Equal(t, "100%", p.Cost.Coverage())
	assert.InDelta(t, 3.0, p.CostPerPrompt().Value, 1e-9)
	assert.InDelta(t, 12.0, p.CostPerSession().Value, 1e-9)
	assert.InDelta(t, 0.15, p.CostPerAILine().Value, 1e-9)
	require.Len(t, p.ModelCostList(), 1)
	assert.Equal(t, "$0.15", p.ModelCostList()[0].CostPerAILine().USD())

	partial := rollups.Get("partial")
	require.NotNil(t, partial)
	assert.InDelta(t, 15.0, partial.Cost.USD, 1e-9)
	assert.True(t, partial.Cost.Priced())
	assert.False(t, partial.Cost.FullyPriced())
	assert.Equal(t, "25%", partial.Cost.Coverage())
	assert.Equal(t, int64(3_000_000), partial.Cost.NoRateTokens)
	assert.False(t, partial.CostPerPrompt().Valid, "averages need every token priced")
	assert.False(t, partial.CostPerSession().Valid)
	assert.False(t, partial.CostPerAILine().Valid)
	assert.Equal(t, int64(40), partial.AttributedLineChurn)
	models := partial.ModelCostList()
	require.Len(t, models, 2)
	assert.Equal(t, "gpt-6.2-sol", models[0].Model)
	assert.Equal(t, Metric{1.5, true}, models[0].CostPerAILine())
	assert.Equal(t, "gpt", models[1].Model)
	assert.False(t, models[1].CostPerAILine().Valid, "unpriced models get no cost per line")

	nosplit := rollups.Get("nosplit")
	require.NotNil(t, nosplit)
	assert.True(t, nosplit.Cost.Priced(), "input and output without a cache split are priced")
	assert.InDelta(t, 50*4e-6+5*20e-6, nosplit.Cost.USD, 1e-12)
	assert.Equal(t, int64(55), nosplit.Cost.NoCacheSplitTokens)
	assert.Equal(t, "100%", nosplit.Cost.Coverage())
	assert.False(t, nosplit.Cost.FullyPriced())
	assert.False(t, nosplit.CostPerPrompt().Valid, "averages need the cache reads too")

	assert.InDelta(t, 30.0, rollups.Unattributed.Cost.USD, 1e-9)
}

func TestDefaultAIRates(t *testing.T) {
	rates := DefaultAIRates()
	require.NotEmpty(t, rates.Changes())
	rate, ok := rates.At("claude-opus-5-5", time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	require.True(t, ok)
	assert.Positive(t, rate.Prompt)
	assert.Positive(t, rate.Multiplier)

	// gpt-6.3-astra was first priced by Oh My CPA on 2026-12-12 14:14 UTC; earlier usage stays unpriced.
	rate, ok = rates.At("gpt-6.3-astra", time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC))
	require.True(t, ok)
	assert.Equal(t, [4]float64{8, 40, 0.4, 10}, [4]float64{rate.Prompt, rate.Completion, rate.CacheRead, rate.CacheWrite})
	_, ok = rates.At("gpt-6.3-astra", time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC))
	assert.False(t, ok)
}

func TestDefaultAIRates_Manual(t *testing.T) {
	rates := DefaultAIRates()
	// Manual rates from OpenAI's pricing page apply to all history, before Oh My CPA's first record.
	for model, want := range map[string][3]float64{
		"gpt-5.5": {5, 30, 0.5},
		"gpt-5.4": {2.5, 15, 0.25},
	} {
		rate, ok := rates.At(model, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
		require.True(t, ok, model)
		assert.Equal(t, want, [3]float64{rate.Prompt, rate.Completion, rate.CacheRead}, model)
		assert.Equal(t, 1.0, rate.Multiplier, model)
	}
	// Vendored Oh My CPA rates are unchanged.
	rate, ok := rates.At("gpt-6.2-sol", time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	require.True(t, ok)
	assert.Equal(t, 2.0, rate.Prompt)
}

func TestFormatUSD(t *testing.T) {
	for usd, want := range map[float64]string{
		0:         "$0.00",
		0.0042:    "$0.0042",
		0.04213:   "$0.042",
		0.42:      "$0.42",
		0.999:     "$1.00",
		12:        "$12.00",
		1234.567:  "$1,234.57",
		0.0000001: "<$0.000001",
	} {
		assert.Equal(t, want, FormatUSD(usd), usd)
	}
	assert.Equal(t, "–", Metric{}.USD())
	assert.Equal(t, "<1%", AICost{Tokens: 1000, PricedTokens: 1}.Coverage())
	assert.Equal(t, "99%", AICost{Tokens: 1000, PricedTokens: 999}.Coverage())
}
