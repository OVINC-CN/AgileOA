package projectConstants

import "time"

const (
	AutoSubmitDrafts     = "project:auto_submit_drafts"
	AutoSubmitDelay      = time.Minute
	RankApplications     = "project:rank_applications"
	NotifyRankingFailure = "project:notify_ranking_failure"
)

// RankingDimensions 是申报排名支持的固定分组目录。
var RankingDimensions = []string{"grade", "education_level", "major", "class_name"}
