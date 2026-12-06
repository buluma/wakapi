package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHumanFollowUpReport(t *testing.T) {
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	yes, no := true, false
	record := func(user, project, session, file string, minute int, ai int, followUp *bool) *Heartbeat {
		category := "coding"
		if ai != 0 {
			category = HeartbeatCategoryAiCoding
		}
		return &Heartbeat{UserID: user, Project: project, AISession: session, Entity: file,
			Type: HeartbeatTypeFile, Time: CustomTime(start.Add(time.Duration(minute) * time.Minute)),
			Category: category, AILineChanges: ai, HumanFollowUp: followUp}
	}
	records := []*Heartbeat{
		record("user", "repo", "session", "a.go", 2, 0, &yes),
		record("user", "repo", "session", "a.go", 3, 0, &yes),
		record("user", "repo", "session", "a.go", 1, 1, nil),
		record("user", "repo", "session", "b.go", 1, -1, nil),
		record("user", "repo", "session", "b.go", 2, 0, &no),
		record("user", "repo", "session", "c.go", 1, 1, nil),
		record("user", "repo", "session", "c.go", 1, 0, &yes),
		record("user", "repo", "session", "c.go", 0, 0, &yes),
		record("other-user", "repo", "session", "c.go", 2, 0, &yes),
		record("user", "other-repo", "session", "c.go", 2, 0, &yes),
		record("user", "repo", "other-session", "c.go", 2, 0, &yes),
		record("user", "repo", "session", "dir/c.go", 2, 0, &yes),
		record("user", "repo", "session", "c.go", 2, 0, nil),
	}
	report := func(records ...*Heartbeat) HumanFollowUpStats {
		stream := make(chan *Heartbeat, len(records))
		for _, record := range records {
			stream <- record
		}
		close(stream)
		result, err := NewAIReport(start, start.AddDate(0, 0, 1), heartbeatSeq(stream))
		require.NoError(t, err)
		return result.HumanFollowUp
	}
	got := report(records...)
	require.Equal(t, HumanFollowUpStats{AIChangedFiles: 3, ObservedFiles: 2, EditedFiles: 1, EditHeartbeats: 2}, got)
	require.Equal(t, 50.0, got.Rate())

	zero := report(records[3:5]...)
	require.Equal(t, 1, zero.ObservedFiles)
	require.Zero(t, zero.EditHeartbeats)
	require.Zero(t, zero.Rate())
	missing := report(records[5])
	require.Equal(t, 1, missing.AIChangedFiles)
	require.Zero(t, missing.ObservedFiles)
}
