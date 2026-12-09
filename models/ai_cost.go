package models

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/duke-git/lancet/v2/formatter"
	"github.com/muety/wakapi/data"
)

// AIModelRate is one version of an AI model's price in USD per 1M tokens, as recorded by Oh My CPA,
// in effect from EffectiveFromMs until the model's next version. Long-context tiers are vendored too
// but not applied: heartbeats carry no per-request prompt sizes.
type AIModelRate struct {
	Model           string  `json:"model"`
	EffectiveFromMs int64   `json:"effective_from_ms"`
	Available       bool    `json:"available"`
	Prompt          float64 `json:"prompt_per_1m"`
	Completion      float64 `json:"completion_per_1m"`
	CacheRead       float64 `json:"cache_read_per_1m"`
	CacheWrite      float64 `json:"cache_write_per_1m"`
	Multiplier      float64 `json:"multiplier"`
}

// AIRates looks up the AI model rate in effect at a point in time.
type AIRates struct {
	byModel map[string][]AIModelRate // per model, in effective order
	changes []time.Time
}

// NewAIRates indexes rate versions, which must be listed in effective order per model, as
// scripts/refresh_ai_model_rates.py writes them. Only available versions are kept, so a model
// removed from Oh My CPA keeps its last rate.
func NewAIRates(rates []AIModelRate) *AIRates {
	r := &AIRates{byModel: make(map[string][]AIModelRate)}
	changes := make(map[int64]bool)
	for _, rate := range rates {
		if !rate.Available {
			continue
		}
		r.byModel[rate.Model] = append(r.byModel[rate.Model], rate)
		changes[rate.EffectiveFromMs] = true
	}
	for ms := range changes {
		r.changes = append(r.changes, time.UnixMilli(ms))
	}
	slices.SortFunc(r.changes, time.Time.Compare)
	return r
}

// DefaultAIRates are the rates vendored from Oh My CPA in data/ai_model_rates.json, plus the
// hand-maintained rates in data/ai_model_rates_manual.json for models Oh My CPA does not price.
var DefaultAIRates = sync.OnceValue(func() *AIRates {
	var rates []AIModelRate
	for name, file := range map[string][]byte{"vendored": data.AIModelRatesFile, "manual": data.AIModelRatesManualFile} {
		var parsed struct {
			Rates []AIModelRate `json:"rates"`
		}
		if err := json.Unmarshal(file, &parsed); err != nil {
			panic(fmt.Sprintf("invalid %s AI model rates: %v", name, err))
		}
		rates = append(rates, parsed.Rates...)
	}
	// NewAIRates expects each model's versions in effective order; the two files may both list a model.
	slices.SortStableFunc(rates, func(a, b AIModelRate) int { return cmp.Compare(a.EffectiveFromMs, b.EffectiveFromMs) })
	return NewAIRates(rates)
})

// Changes lists every time a rate took effect, in order. Usage between two changes has one rate per model.
func (r *AIRates) Changes() []time.Time {
	if r == nil {
		return nil
	}
	return r.changes
}

// At finds the latest available rate of a model that took effect at or before t.
func (r *AIRates) At(model string, t time.Time) (AIModelRate, bool) {
	if r == nil || t.IsZero() {
		return AIModelRate{}, false
	}
	versions := r.byModel[model]
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].EffectiveFromMs <= t.UnixMilli() {
			return versions[i], true
		}
	}
	return AIModelRate{}, false
}

// AICost is an estimate of what AI usage cost at Oh My CPA rates. Only priced tokens count towards
// USD; the rest are counted by why they could not be priced.
type AICost struct {
	USD          float64
	Tokens       int64
	PricedTokens int64
	// NoRateTokens were used by a model without a rate, including family-only models like "gpt".
	NoRateTokens int64
	// NoCacheSplitTokens were sent before producers reported cached input separately. They are priced,
	// because their input is still fresh input without cache reads, but the cache reads themselves
	// were never reported, so the estimate is low wherever there are any.
	NoCacheSplitTokens int64
	// CacheWritesInInputTokens is Claude input from heartbeats without a cache write figure, priced
	// at the input rate although it may include cache writes.
	CacheWritesInInputTokens int64
}

// PriceAIActivity estimates the cost of one activity row at the rate in effect at its RatesAt. Both
// Claude Code and Codex report input tokens without cache reads, which they send as cached input, and
// Claude Code sends cache writes as their own figure, so each token is priced once. Older Claude Code
// heartbeats include cache writes in input, which is then priced at the input rate (WAKA-127). Older
// heartbeats without a cache split carry the same input, only without the cache reads (WAKA-124).
func PriceAIActivity(activity ProjectAIActivity, rates *AIRates) AICost {
	cost := AICost{Tokens: activity.TotalTokens()}
	if cost.Tokens == 0 {
		return cost
	}
	rate, ok := rates.At(activity.AIModel, activity.RatesAt)
	if !ok {
		cost.NoRateTokens = cost.Tokens
		return cost
	}
	input := float64(activity.AIInputTokens)
	output := float64(activity.AIOutputTokens)
	cached := float64(activity.AICachedInputTokens)
	written := float64(activity.AICacheWriteTokens)
	cost.USD = (input*rate.Prompt + cached*rate.CacheRead + written*rate.CacheWrite + output*rate.Completion) / 1e6 * rate.Multiplier
	cost.PricedTokens = cost.Tokens
	cost.NoCacheSplitTokens = activity.UnsplitInputTokens + activity.UnsplitOutputTokens
	if IsClaudeModel(activity.AIModel) {
		cost.CacheWritesInInputTokens = activity.CacheWritesInInputTokens
	}
	return cost
}

func (c *AICost) add(other AICost) {
	c.USD += other.USD
	c.Tokens += other.Tokens
	c.PricedTokens += other.PricedTokens
	c.NoRateTokens += other.NoRateTokens
	c.NoCacheSplitTokens += other.NoCacheSplitTokens
	c.CacheWritesInInputTokens += other.CacheWritesInInputTokens
}

func (c AICost) HasTokens() bool {
	return c.Tokens > 0
}

// Priced tells whether any tokens were priced; without, the cost is shown as Unpriced, not $0.
func (c AICost) Priced() bool {
	return c.PricedTokens > 0
}

// FullyPriced tells whether every token was priced with its cache reads, which averages need to be meaningful.
func (c AICost) FullyPriced() bool {
	return c.Tokens > 0 && c.PricedTokens == c.Tokens && c.NoCacheSplitTokens == 0
}

// AllTokensPriced tells whether every token has a rate, even if some lack their cache reads.
func (c AICost) AllTokensPriced() bool {
	return c.Tokens > 0 && c.PricedTokens == c.Tokens
}

// Coverage is the priced share of tokens, rounded down so partial coverage never shows as 100%.
func (c AICost) Coverage() string {
	if c.Tokens == 0 {
		return "–"
	}
	percent := math.Floor(100 * float64(c.PricedTokens) / float64(c.Tokens))
	if percent == 0 && c.PricedTokens > 0 {
		return "<1%"
	}
	return strconv.Itoa(int(percent)) + "%"
}

func (c AICost) String() string {
	return FormatUSD(c.USD)
}

// USD formats the figure as dollars, or a dash when it was not recorded.
func (m Metric) USD() string {
	if !m.Valid {
		return "–"
	}
	return FormatUSD(m.Value)
}

// FormatUSD shows dollars with cents, and amounts below a dollar with two significant digits, so
// averages like $0.0042 per line stay readable.
func FormatUSD(usd float64) string {
	if usd <= 0 {
		return "$0.00"
	}
	if usd < 0.000001 {
		return "<$0.000001"
	}
	decimals := 2
	if usd < 1 {
		decimals = min(max(2, 1-int(math.Floor(math.Log10(usd)))), 6)
	}
	formatted := strconv.FormatFloat(usd, 'f', decimals, 64)
	whole, fraction, _ := strings.Cut(formatted, ".")
	if n, err := strconv.ParseInt(whole, 10, 64); err == nil && n >= 1000 {
		whole = formatter.Comma(n, "")
	}
	return "$" + whole + "." + fraction
}

// AIModelCost is the estimated cost of one AI model's usage with the AI line changes attributed to it.
type AIModelCost struct {
	Model string
	AICost
	AILineChurn int64
}

// CostPerAILine averages the cost over the model's AI line changes, when all its tokens are priced.
func (m AIModelCost) CostPerAILine() Metric {
	if !m.FullyPriced() {
		return Metric{}
	}
	return ratio(m.USD, float64(m.AILineChurn))
}
