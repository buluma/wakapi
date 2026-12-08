package models

import (
	"errors"
	"iter"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewAIReport(t *testing.T) {
	tz := time.FixedZone("EAT", 3*60*60)
	from := time.Date(2026, 11, 30, 0, 0, 0, 0, tz)
	to := from.AddDate(0, 0, 3)
	heartbeats := make(chan *Heartbeat, 4)
	heartbeats <- &Heartbeat{
		Time: CustomTime(from.Add(time.Hour)), Type: HeartbeatTypeFile, Entity: "/work/src/main.go", Project: "app",
		AIModel: "Opus", AISession: "one", AILineChanges: 12, AIInputTokens: 100, AIPromptLength: 151,
	}
	heartbeats <- &Heartbeat{
		Time: CustomTime(from.Add(2 * time.Hour)), Type: HeartbeatTypeFile, Entity: "C:\\work\\main.go", Project: "other",
		AIModel: "GPT", AISession: "one", AILineChanges: -4, AIOutputTokens: 5, AIPromptLength: 20,
	}
	heartbeats <- &Heartbeat{
		Time: CustomTime(from.Add(52 * time.Hour)), Type: HeartbeatTypeApp, Entity: "terminal", Project: "app",
		AISession: "two", AICachedInputTokens: 80, HumanLineChanges: 3,
	}
	heartbeats <- &Heartbeat{Time: CustomTime(from.Add(time.Hour)), Type: HeartbeatTypeApp, Entity: "terminal", AILineChanges: 1}
	close(heartbeats)

	report, err := NewAIReport(from, to, heartbeatSeq(heartbeats))
	require.NoError(t, err)
	assert.True(t, report.HasData())
	assert.Equal(t, int64(9), report.AILineChanges)
	assert.Equal(t, AILineDirection{Increases: 13, Decreases: 4}, report.AI)
	assert.Equal(t, AILineDirection{Increases: 3}, report.Human)
	assert.Equal(t, 2, report.SessionCount)
	assert.Equal(t, int64(2), report.PromptCount)
	assert.Equal(t, int64(86), report.AveragePromptLength())
	require.Len(t, report.Periods, 3)
	assert.Equal(t, "Nov 30", report.Periods[0].Label)
	assert.Equal(t, AIPeriodActivity{Label: "Dec 1"}, report.Periods[1])
	assert.Equal(t, report.Human, report.Periods[2].Human)
	require.Len(t, report.Models, 3)
	assert.Equal(t, "Opus", report.Models[0].Name)
	assert.Equal(t, "Unattributed", report.Models[2].Name)
	assert.Equal(t, int64(80), report.Models[2].AICachedInputTokens)
	require.Len(t, report.Projects, 2)
	assert.Equal(t, "app", report.Projects[0].Name)
	require.Len(t, report.Files, 2)
	assert.Equal(t, "main.go", report.Files[1].Name)
	assert.Equal(t, "other", report.Files[1].Project)
}

func TestAIReportRecordsReviewOnlyHeartbeats(t *testing.T) {
	from := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	heartbeats := make(chan *Heartbeat, 4)
	heartbeats <- &Heartbeat{Time: CustomTime(from), Category: HeartbeatCategoryCodeReviewing, Project: "app"}
	heartbeats <- &Heartbeat{Time: CustomTime(from), Category: HeartbeatCategoryCodeReviewing, Project: "app"}
	heartbeats <- &Heartbeat{Time: CustomTime(from), Category: HeartbeatCategoryCodeReviewing}
	heartbeats <- &Heartbeat{Time: CustomTime(from), Category: "coding", Project: "app"}
	close(heartbeats)

	report, err := NewAIReport(from, from.AddDate(0, 0, 1), heartbeatSeq(heartbeats))
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"app": 2, "": 1}, report.ReviewHeartbeats)
	assert.False(t, report.HasData())
}

func TestAIReportReviewAttribution(t *testing.T) {
	from := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	review := HeartbeatCategoryCodeReviewing
	ai := HeartbeatCategoryAiCoding
	records := []*Heartbeat{
		{Category: review, Project: "repo-a", AISession: "shared"},
		{Category: review, Project: "repo-a", AISession: "shared"},
		{Category: review, Project: "repo-c", AISession: "shared"},
		{Category: review, Project: "repo-a", AISession: "unknown"},
		{Category: review, Project: "repo-a"},
		{Category: review, AISession: "missing-project"},
		{Category: review, Project: "repo-a ", AISession: "shared"},
		{Category: review, Project: "repo-a", AISession: "shared "},
		{Category: review, Project: "repo-a", AISession: " "},
		{Category: ai, Project: "repo-a", AISession: "shared"},
		{Category: ai, Project: "repo-a", AISession: "shared"},
		{Category: ai, Project: "repo-b", AISession: "shared"},
		{Category: ai, AISession: "missing-project"},
	}
	stream := make(chan *Heartbeat, len(records))
	for _, record := range records {
		record.Time = CustomTime(from)
		stream <- record
	}
	close(stream)

	report, err := NewAIReport(from, from.AddDate(0, 0, 1), heartbeatSeq(stream))
	require.NoError(t, err)
	assert.Equal(t, 2, report.SessionCount)
	assert.Equal(t, ReviewAttribution{
		EligibleSessions: 2, ReviewedSessions: 1,
		LinkedHeartbeats: 2, UnattributedHeartbeats: 7,
	}, report.ReviewAttribution)
	assert.Equal(t, 50.0, report.ReviewAttribution.ReviewRate())
	assert.InDelta(t, 200.0/9, report.ReviewAttribution.LinkCoverage(), 0.001)
}

// heartbeatSeq adapts a test channel to the error-returning sequence NewAIReport reads.
func TestAIReportCountsOnlyClaudeAndGPT(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	at := CustomTime(from.Add(time.Hour))
	heartbeats := make(chan *Heartbeat, 5)
	heartbeats <- &Heartbeat{Time: at, Project: "app", AIModel: "Opus", AISession: "kept", AILineChanges: 5, AIInputTokens: 10, AIPromptLength: 40}
	heartbeats <- &Heartbeat{Time: at, Project: "app", Editor: "Zed", HumanLineChanges: 2}
	heartbeats <- &Heartbeat{Time: at, Project: "app", Editor: "Gemini", AISession: "gemini", AILineChanges: 50, AIInputTokens: 900, AIPromptLength: 80}
	heartbeats <- &Heartbeat{Time: at, Project: "app", AIModel: "deepseek-4-flash-free", AISession: "deepseek", AIOutputTokens: 70, AIPromptLength: 9}
	heartbeats <- &Heartbeat{Time: at, Project: "app", Editor: "Qwen-code-cli", Category: HeartbeatCategoryCodeReviewing, AISession: "qwen"}
	close(heartbeats)

	report, err := NewAIReport(from, to, heartbeatSeq(heartbeats))
	require.NoError(t, err)
	assert.Equal(t, AICodingStats{AILineChanges: 5, HumanLineChanges: 2, HumanReports: 1, AIInputTokens: 10}, report.AICodingStats)
	assert.Equal(t, int64(1), report.PromptCount)
	assert.Equal(t, 1, report.SessionCount)
	assert.Empty(t, report.ReviewHeartbeats)
	require.Len(t, report.Models, 1)
	assert.Equal(t, "Opus", report.Models[0].Name)
}

func heartbeatSeq(heartbeats <-chan *Heartbeat) iter.Seq2[*Heartbeat, error] {
	return func(yield func(*Heartbeat, error) bool) {
		for hb := range heartbeats {
			if !yield(hb, nil) {
				return
			}
		}
	}
}

func TestAIReportStopsAtStreamError(t *testing.T) {
	from := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	failure := errors.New("scan failed")
	read := 0
	heartbeats := func(yield func(*Heartbeat, error) bool) {
		read++
		if !yield(&Heartbeat{Time: CustomTime(from), AISession: "one", AILineChanges: 3}, nil) {
			return
		}
		read++
		if !yield(nil, failure) {
			return
		}
		read++
		yield(&Heartbeat{Time: CustomTime(from), AISession: "two", AILineChanges: 5}, nil)
	}

	report, err := NewAIReport(from, from.AddDate(0, 0, 1), heartbeats)
	require.ErrorIs(t, err, failure)
	assert.Equal(t, 2, read, "the report must stop reading at the first error")
	assert.Zero(t, report.SessionCount, "a failed read must not return a partial report")
}
