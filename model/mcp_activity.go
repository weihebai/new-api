package model

import "context"

type MCPActivity struct {
	NewUsers    int64 `json:"new_users"`
	ActiveUsers int64 `json:"active_users"`
	Requests    int64 `json:"requests"`
	Errors      int64 `json:"errors"`
}

// GetMCPActivity counts registrations and recorded activity in [start, end) Unix seconds.
func GetMCPActivity(ctx context.Context, start, end int64) (MCPActivity, error) {
	var activity MCPActivity
	// Channel probes use a synthetic token name and no token ID. Real tokens can share that name.
	err := LOG_DB.WithContext(ctx).Model(&Log{}).
		Where("created_at >= ? AND created_at < ?", start, end).
		Where("type IN ?", []int{LogTypeConsume, LogTypeError}).
		Where("COALESCE(token_id, 0) <> 0 OR COALESCE(token_name, '') <> ?", "Model test").
		Select(`COUNT(DISTINCT CASE WHEN type = ? AND user_id > 0 THEN user_id END) AS active_users,
			COUNT(CASE WHEN type = ? THEN 1 END) AS requests,
			COUNT(CASE WHEN type = ? THEN 1 END) AS errors`, LogTypeConsume, LogTypeConsume, LogTypeError).
		Scan(&activity).Error
	if err != nil {
		return MCPActivity{}, err
	}
	// A subsequent soft deletion does not undo a registration in a historical report.
	err = DB.WithContext(ctx).Unscoped().Model(&User{}).
		Where("created_at >= ? AND created_at < ?", start, end).
		Count(&activity.NewUsers).Error
	if err != nil {
		return MCPActivity{}, err
	}
	return activity, nil
}

func GetMCPChannelCounts(ctx context.Context) (map[int]int64, error) {
	var rows []struct {
		Status int
		Total  int64
	}
	err := DB.WithContext(ctx).Model(&Channel{}).
		Select("status, COUNT(*) AS total").Group("status").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := make(map[int]int64, len(rows))
	for _, row := range rows {
		counts[row.Status] = row.Total
	}
	return counts, nil
}
