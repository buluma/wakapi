package models

import "time"

type CodeReviewProject struct {
	Name       string
	Duration   time.Duration
	Heartbeats int64
}

type CodeReviewStats struct {
	Duration        time.Duration
	Heartbeats      int64
	Projects        []CodeReviewProject
	TimeUnavailable bool
}
