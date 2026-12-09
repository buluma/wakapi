package models

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/formatter"
)

// ProjectAIActivity is the AI telemetry of one stored project and AI session. AISession is empty for
// heartbeats outside a session, including code reviews and human follow-ups, which the AI report does
// not count as sessions either.
type ProjectAIActivity struct {
	Project   string
	AISession string
	// AIModel and Editor identify the AI family, see CountsAsAIUsage.
	AIModel string
	Editor  string
	AICodingStats
	// Churn sums absolute line changes, so edits that cancel out still count as recorded changes.
	AILineChurn    int64
	HumanLineChurn int64
	Prompts        int64
	PromptChars    int64
	// UnsplitInputTokens and UnsplitOutputTokens come from heartbeats without a cached input figure,
	// which are left unpriced.
	UnsplitInputTokens  int64
	UnsplitOutputTokens int64
	// CacheWritesInInputTokens is the input of heartbeats without a cache write figure. Claude Code
	// clients before ai_cache_write_tokens include cache writes in it.
	CacheWritesInInputTokens int64
	// RatePeriod numbers the AI rate changes up to the heartbeats' time, see AIRates.Changes, and
	// RatesAt is when that rate change took effect, zero before the first.
	RatePeriod int
	RatesAt    time.Time `gorm:"-"`
}

// AISessionUsage is what one AI session recorded within a project.
type AISessionUsage struct {
	Prompts     int64
	PromptChars int64
	Tokens      int64
}

// Metric is a derived figure that is only Valid when its denominator was recorded.
type Metric struct {
	Value float64
	Valid bool
}

// String shows the figure with up to one decimal, whole numbers from 100 with thousands separators,
// figures below 1 with two significant digits, so 20 prompts over 560 sessions reads 0.036 rather
// than 0, or a dash when it was not recorded.
func (m Metric) String() string {
	if !m.Valid {
		return "–"
	}
	abs := math.Abs(m.Value)
	if abs >= 100 {
		return formatter.Comma(int64(math.Round(m.Value)), "")
	}
	if abs > 0 && abs < 1 {
		if abs < 0.000001 {
			return "<0.000001"
		}
		decimals := min(1-int(math.Floor(math.Log10(abs))), 6)
		formatted := strings.TrimRight(strconv.FormatFloat(m.Value, 'f', decimals, 64), "0")
		return strings.TrimSuffix(formatted, ".")
	}
	return strings.TrimSuffix(strconv.FormatFloat(m.Value, 'f', 1, 64), ".0")
}

// Percent rounds the figure to a whole percentage.
func (m Metric) Percent() string {
	return strconv.Itoa(int(math.Round(m.Value))) + "%"
}

func ratio(numerator, denominator float64) Metric {
	if denominator == 0 {
		return Metric{}
	}
	return Metric{numerator / denominator, true}
}

// ProjectRollup combines a project's time with its AI and human telemetry for a date range.
type ProjectRollup struct {
	Project string
	// Time comes from durations, which include agent activity.
	Time time.Duration
	AICodingStats
	AILineChurn    int64
	HumanLineChurn int64
	Prompts        int64
	PromptChars    int64
	Sessions       map[string]AISessionUsage
	// Cost estimates the AI usage at Oh My CPA rates, per model in ModelCosts. AttributedLineChurn
	// counts the AI line changes of heartbeats that name their model.
	Cost                AICost
	ModelCosts          map[string]*AIModelCost
	AttributedLineChurn int64
}

func (r *ProjectRollup) add(activity ProjectAIActivity, rates *AIRates) {
	cost := PriceAIActivity(activity, rates)
	r.Cost.add(cost)
	if activity.AIModel != "" && (cost.HasTokens() || activity.AILineChurn != 0) {
		if r.ModelCosts == nil {
			r.ModelCosts = make(map[string]*AIModelCost)
		}
		model := r.ModelCosts[activity.AIModel]
		if model == nil {
			model = &AIModelCost{Model: activity.AIModel}
			r.ModelCosts[activity.AIModel] = model
		}
		model.add(cost)
		model.AILineChurn += activity.AILineChurn
		r.AttributedLineChurn += activity.AILineChurn
	}

	r.AILineChanges += activity.AILineChanges
	r.HumanLineChanges += activity.HumanLineChanges
	r.HumanReports += activity.HumanReports
	r.AIInputTokens += activity.AIInputTokens
	r.AICachedInputTokens += activity.AICachedInputTokens
	r.AICacheWriteTokens += activity.AICacheWriteTokens
	r.AIOutputTokens += activity.AIOutputTokens
	r.AILineChurn += activity.AILineChurn
	r.HumanLineChurn += activity.HumanLineChurn
	r.Prompts += activity.Prompts
	r.PromptChars += activity.PromptChars
	if activity.AISession == "" {
		return
	}
	if r.Sessions == nil {
		r.Sessions = make(map[string]AISessionUsage)
	}
	session := r.Sessions[activity.AISession]
	session.Prompts += activity.Prompts
	session.PromptChars += activity.PromptChars
	session.Tokens += activity.TotalTokens()
	r.Sessions[activity.AISession] = session
}

func (r ProjectRollup) SessionCount() int {
	return len(r.Sessions)
}

func (r ProjectRollup) HasAIActivity() bool {
	return r.AILineChanges != 0 || r.AILineChurn != 0 || r.TotalTokens() != 0 || r.Prompts != 0 || len(r.Sessions) != 0
}

// AIShare is the AI percentage of recorded line changes. It is not ok without human line change
// telemetry, because a missing human figure would make any AI share look like 100%.
func (r ProjectRollup) AIShare() (float64, bool) {
	if !r.HasHumanLineChanges() || r.AILineChurn+r.HumanLineChurn == 0 {
		return 0, false
	}
	return 100 * float64(r.AILineChurn) / float64(r.AILineChurn+r.HumanLineChurn), true
}

// AIShareMetric wraps AIShare for templates.
func (r ProjectRollup) AIShareMetric() Metric {
	share, ok := r.AIShare()
	return Metric{share, ok}
}

func (r ProjectRollup) sessionTotals() (prompts, tokens int64) {
	for _, session := range r.Sessions {
		prompts += session.Prompts
		tokens += session.Tokens
	}
	return prompts, tokens
}

// SessionsWithPrompts counts the sessions that recorded at least one prompt. Per-session prompt
// figures only count these, because some tools, like browser chats, never report prompts and would
// otherwise pull the figures towards 0.
func (r ProjectRollup) SessionsWithPrompts() int {
	var sessions int
	for _, session := range r.Sessions {
		if session.Prompts > 0 {
			sessions++
		}
	}
	return sessions
}

// AveragePromptsPerSession averages the prompts of sessions with prompts, see SessionsWithPrompts.
func (r ProjectRollup) AveragePromptsPerSession() Metric {
	prompts, _ := r.sessionTotals()
	return ratio(float64(prompts), float64(r.SessionsWithPrompts()))
}

// MedianPromptsPerSession is the median over sessions with prompts, see SessionsWithPrompts.
func (r ProjectRollup) MedianPromptsPerSession() Metric {
	counts := make([]int64, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		if session.Prompts > 0 {
			counts = append(counts, session.Prompts)
		}
	}
	if len(counts) == 0 {
		return Metric{}
	}
	slices.Sort(counts)
	middle := len(counts) / 2
	if len(counts)%2 == 1 {
		return Metric{float64(counts[middle]), true}
	}
	return Metric{float64(counts[middle-1]+counts[middle]) / 2, true}
}

func (r ProjectRollup) AveragePromptLength() Metric {
	return ratio(float64(r.PromptChars), float64(r.Prompts))
}

// AveragePromptLengthPerSession averages each session's mean prompt length, so long sessions do
// not outweigh short ones. Sessions without prompts are left out.
func (r ProjectRollup) AveragePromptLengthPerSession() Metric {
	var sum float64
	var sessions int
	for _, session := range r.Sessions {
		if session.Prompts > 0 {
			sum += float64(session.PromptChars) / float64(session.Prompts)
			sessions++
		}
	}
	return ratio(sum, float64(sessions))
}

func (r ProjectRollup) TokensPerPrompt() Metric {
	return ratio(float64(r.TotalTokens()), float64(r.Prompts))
}

func (r ProjectRollup) TokensPerSession() Metric {
	_, tokens := r.sessionTotals()
	return ratio(float64(tokens), float64(len(r.Sessions)))
}

// costPer averages the estimated cost, but only when every token is priced, as a partial cost
// would understate the average.
func (r ProjectRollup) costPer(denominator float64) Metric {
	if !r.Cost.FullyPriced() {
		return Metric{}
	}
	return ratio(r.Cost.USD, denominator)
}

func (r ProjectRollup) CostPerPrompt() Metric {
	return r.costPer(float64(r.Prompts))
}

func (r ProjectRollup) CostPerSession() Metric {
	return r.costPer(float64(len(r.Sessions)))
}

// CostPerAILine averages the cost over AI line changes of heartbeats that name their model, so
// lines from tools that report no model or tokens do not dilute it.
func (r ProjectRollup) CostPerAILine() Metric {
	return r.costPer(float64(r.AttributedLineChurn))
}

// ModelCostList lists the estimated cost per model, most expensive first.
func (r ProjectRollup) ModelCostList() []AIModelCost {
	models := make([]AIModelCost, 0, len(r.ModelCosts))
	for _, model := range r.ModelCosts {
		models = append(models, *model)
	}
	slices.SortFunc(models, func(a, b AIModelCost) int {
		if c := cmp.Compare(b.USD, a.USD); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Tokens, a.Tokens); c != 0 {
			return c
		}
		return strings.Compare(a.Model, b.Model)
	})
	return models
}

// ProjectRollups holds one rollup per aliased project. AI activity without a project is kept in
// Unattributed instead of being dropped.
type ProjectRollups struct {
	Projects     map[string]*ProjectRollup
	Unattributed ProjectRollup
}

func (r *ProjectRollups) Get(project string) *ProjectRollup {
	if r == nil {
		return nil
	}
	return r.Projects[project]
}

func isUnattributedProject(project string) bool {
	hb := Heartbeat{Project: project}
	return strings.TrimSpace(project) == "" || hb.IsPlaceholderProject()
}

// NewProjectRollups merges project durations, keyed by aliased project, with AI activity, keyed by
// stored project, which alias maps to its aliased name. Activity of other AI families than Claude and
// GPT is left out, as in the AI report; its time stays in the durations.
// Tokens are priced at rates; nil rates leave them unpriced.
func NewProjectRollups(times map[string]time.Duration, activity []ProjectAIActivity, alias func(string) string, rates *AIRates) *ProjectRollups {
	rollups := &ProjectRollups{
		Projects: make(map[string]*ProjectRollup, len(times)),
	}
	project := func(name string) *ProjectRollup {
		if rollups.Projects[name] == nil {
			rollups.Projects[name] = &ProjectRollup{Project: name}
		}
		return rollups.Projects[name]
	}
	for name, duration := range times {
		project(name).Time += duration
	}
	for _, row := range activity {
		if !CountsAsAIUsage(row.AIModel, row.Editor) {
			continue
		}
		if isUnattributedProject(row.Project) {
			rollups.Unattributed.add(row, rates)
			continue
		}
		project(alias(row.Project)).add(row, rates)
	}
	return rollups
}
