package models

type AICodingStats struct {
	AILineChanges    int64
	HumanLineChanges int64
	// HumanReports counts heartbeats with human line changes, which can net to zero.
	HumanReports        int64
	AIInputTokens       int64
	AICachedInputTokens int64
	AIOutputTokens      int64
}

func (s AICodingStats) HasData() bool {
	return s != (AICodingStats{})
}

func (s AICodingStats) HasHumanLineChanges() bool {
	return s.HumanReports > 0
}

func (s *AICodingStats) AddHeartbeat(hb *Heartbeat) {
	s.AILineChanges += int64(hb.AILineChanges)
	s.HumanLineChanges += int64(hb.HumanLineChanges)
	if hb.HumanLineChanges != 0 {
		s.HumanReports++
	}
	s.AIInputTokens += int64(hb.AIInputTokens)
	s.AICachedInputTokens += int64(hb.AICachedInputTokens)
	s.AIOutputTokens += int64(hb.AIOutputTokens)
}

func (s *AICodingStats) Add(other AICodingStats) {
	s.AILineChanges += other.AILineChanges
	s.HumanLineChanges += other.HumanLineChanges
	s.HumanReports += other.HumanReports
	s.AIInputTokens += other.AIInputTokens
	s.AICachedInputTokens += other.AICachedInputTokens
	s.AIOutputTokens += other.AIOutputTokens
}

// AILineChangesByModel tracks whether each source reported line changes even when the net change is zero.
type AILineChangesByModel struct {
	AIModel          string
	AILineChanges    int64
	HumanLineChanges int64
	AIReports        int64
	HumanReports     int64
}
