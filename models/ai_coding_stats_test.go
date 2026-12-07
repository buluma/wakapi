package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAICodingStats_AddHeartbeat_CountsHumanReportsThatNetToZero(t *testing.T) {
	var stats AICodingStats
	for _, lines := range []int{2, -3, 1, 0} {
		stats.AddHeartbeat(&Heartbeat{HumanLineChanges: lines})
	}

	assert.Equal(t, int64(0), stats.HumanLineChanges)
	assert.Equal(t, int64(3), stats.HumanReports)
	assert.True(t, stats.HasHumanLineChanges())
	assert.True(t, stats.HasData())
}

func TestAICodingStats_HasHumanLineChanges_FalseWithoutReports(t *testing.T) {
	stats := AICodingStats{AILineChanges: 5}

	assert.False(t, stats.HasHumanLineChanges())
}
