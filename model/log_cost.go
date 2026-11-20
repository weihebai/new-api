package model

import (
	"math"
)

func numericFromOther(other *LogOther, key string) float64 {
	if other == nil {
		return 0
	}
	value, ok := other.public[key]
	if !ok {
		return 0
	}
	switch v := value.(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return 0
	}
}

// computeLogUpstreamCost 按请求发生时的渠道成本倍率和计费分段计算上游消耗（额度单位）。
// 售价倍率 = (model_ratio + completion_ratio + cache_ratio + create_cache_ratio) * group_ratio。
func computeLogUpstreamCost(channelId int, modelName, group string, promptTokens, completionTokens int, other *LogOther) (input, output, cacheRead, cacheCreate, total int) {
	if promptTokens <= 0 && completionTokens <= 0 {
		return
	}
	costRatio, ok := channelCostRatio(channelId, modelName)
	if !ok || costRatio <= 0 {
		return
	}
	groupRatio := numericFromOther(other, "group_ratio")
	if groupRatio <= 0 {
		groupRatio = 1
	}
	modelRatio := numericFromOther(other, "model_ratio")
	completionRatio := numericFromOther(other, "completion_ratio")
	cacheRatio := numericFromOther(other, "cache_ratio")
	createCacheRatio := numericFromOther(other, "create_cache_ratio")
	if createCacheRatio == 0 {
		createCacheRatio = numericFromOther(other, "cache_write_ratio")
	}
	cacheReadTokens, _ := other.public["cache_tokens"].(int)
	cacheCreateTokens, _ := other.public["cache_write_tokens"].(int)
	if cacheCreateTokens == 0 {
		cacheCreateTokens, _ = other.public["cached_tokens"].(int)
	}
	if cacheReadTokens < 0 {
		cacheReadTokens = 0
	}
	if cacheCreateTokens < 0 {
		cacheCreateTokens = 0
	}
	if cacheReadTokens > promptTokens {
		cacheReadTokens = promptTokens
	}
	if cacheCreateTokens > promptTokens-cacheReadTokens {
		cacheCreateTokens = promptTokens - cacheReadTokens
	}
	inputTokens := promptTokens - cacheReadTokens - cacheCreateTokens
	if inputTokens < 0 {
		inputTokens = 0
	}
	round := func(v float64) int {
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return int(math.Round(v))
	}
	input = round(float64(inputTokens) * modelRatio * groupRatio * costRatio)
	output = round(float64(completionTokens) * completionRatio * groupRatio * costRatio)
	cacheRead = round(float64(cacheReadTokens) * cacheRatio * groupRatio * costRatio)
	cacheCreate = round(float64(cacheCreateTokens) * createCacheRatio * groupRatio * costRatio)
	total = input + output + cacheRead + cacheCreate
	return
}

func channelCostRatio(channelId int, modelName string) (float64, bool) {
	costs, err := GetChannelCostMap()
	if err != nil {
		return 0, false
	}
	v, ok := costs[ChannelCostKey(channelId, modelName)]
	return v, ok
}
