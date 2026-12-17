package model

import "context"

type ChannelProfit struct {
	ChannelId        int      `json:"channel_id"`
	ChannelName      string   `json:"channel_name"`
	Group            string   `json:"group"`
	ModelName        string   `json:"model_name"`
	RecordedRequests int64    `json:"recorded_requests"`
	ExcludedRequests int64    `json:"excluded_requests"`
	Revenue          int64    `json:"revenue"`
	Cost             int64    `json:"cost"`
	Profit           int64    `json:"profit"`
	MarginPct        *float64 `json:"margin_pct"`
	LowProfit        bool     `json:"low_profit"`
}

// RecordedChannelProfits uses the same set of priced requests on both sides of the margin.
func RecordedChannelProfits(ctx context.Context, threshold int) ([]ChannelProfit, error) {
	rows := make([]ChannelProfit, 0)
	err := LOG_DB.WithContext(ctx).Model(&Log{}).
		Select(`channel_id, `+logGroupCol+`, model_name,
			SUM(CASE WHEN upstream_cost_status = 'recorded' THEN 1 ELSE 0 END) AS recorded_requests,
			SUM(CASE WHEN upstream_cost_status = 'recorded' THEN 0 ELSE 1 END) AS excluded_requests,
			SUM(CASE WHEN upstream_cost_status = 'recorded' THEN quota ELSE 0 END) AS revenue,
			SUM(CASE WHEN upstream_cost_status = 'recorded' THEN upstream_cost ELSE 0 END) AS cost`).
		Where("type = ? AND channel_id > 0", LogTypeConsume).
		Group("channel_id, " + logGroupCol + ", model_name").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		row.Profit = row.Revenue - row.Cost
		if row.Revenue > 0 {
			margin := float64(row.Profit) / float64(row.Revenue) * 100
			row.MarginPct = &margin
			row.LowProfit = margin < float64(threshold)
		}
	}
	return rows, nil
}
