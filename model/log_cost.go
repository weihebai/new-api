package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var errMissingUpstreamPrice = errors.New("upstream price is missing")
var errUnsupportedUpstreamCost = errors.New("upstream cost cannot be decomposed from recorded token usage")

// MarshalJSON omits every privileged cost field from user projections while
// retaining the existing integer JSON contract for administrator log views.
func (log Log) MarshalJSON() ([]byte, error) {
	type logJSON Log
	if !log.hideUpstreamCost {
		return common.Marshal(logJSON(log))
	}
	return common.Marshal(struct {
		*logJSON
		Input   *int    `json:"upstream_input_cost,omitempty"`
		Output  *int    `json:"upstream_completion_cost,omitempty"`
		Read    *int    `json:"upstream_cache_read_cost,omitempty"`
		Create  *int    `json:"upstream_cache_create_cost,omitempty"`
		Other   *int    `json:"upstream_other_cost,omitempty"`
		Total   *int    `json:"upstream_cost,omitempty"`
		Pricing *string `json:"upstream_cost_pricing,omitempty"`
		Status  *string `json:"upstream_cost_status,omitempty"`
	}{logJSON: (*logJSON)(&log)})
}

func stripLogUpstreamCost(log *Log) {
	log.UpstreamInputCost = 0
	log.UpstreamCompletionCost = 0
	log.UpstreamCacheReadCost = 0
	log.UpstreamCacheCreateCost = 0
	log.UpstreamOtherCost = 0
	log.UpstreamCost = 0
	log.UpstreamCostPricing = ""
	log.UpstreamCostStatus = ""
	log.hideUpstreamCost = true
}

// applyLogUpstreamCost is called only when a new consumption log is created.
// Historic amounts and unknown historic statuses are never recalculated.
func applyLogUpstreamCost(log *Log, other *LogOther) {
	if log == nil || log.Type != LogTypeConsume {
		return
	}
	log.UpstreamInputCost = 0
	log.UpstreamCompletionCost = 0
	log.UpstreamCacheReadCost = 0
	log.UpstreamCacheCreateCost = 0
	log.UpstreamOtherCost = 0
	log.UpstreamCost = 0
	log.UpstreamCostPricing = ""
	log.UpstreamCostStatus = "missing_pricing"
	modelName := log.ModelName
	if other != nil {
		if mapped, ok := other.public["upstream_model_name"].(string); ok && strings.TrimSpace(mapped) != "" {
			modelName = mapped
		}
	}
	if log.ChannelId <= 0 || modelName == "" {
		return
	}
	if DB == nil {
		log.UpstreamCostStatus = "error"
		return
	}
	var pricing ChannelCostPricing
	result := DB.Where("channel_id = ? AND model_name = ?", log.ChannelId, modelName).Limit(1).Find(&pricing)
	if result.Error != nil {
		log.UpstreamCostStatus = "error"
		return
	}
	if result.RowsAffected == 0 {
		return
	}
	if err := ValidateChannelCostPricing(pricing); err != nil {
		log.UpstreamCostStatus = "error"
		return
	}
	snapshot, err := common.Marshal(pricing)
	if err != nil {
		log.UpstreamCostStatus = "error"
		return
	}
	log.UpstreamCostPricing = string(snapshot)
	// Task submission and delta logs do not identify a final unique upstream
	// charge; applying a full request price to each would double-count it.
	if other != nil && other.public["is_task"] == true {
		log.UpstreamCostStatus = "unsupported"
		return
	}
	var costs [5]float64
	switch pricing.BillingMode {
	case "fixed":
		costs[4] = *pricing.FixedPrice * 1_000_000
	case "token", "tiered_expr":
		var usage upstreamCostUsage
		usage, err = logUpstreamTokenUsage(log, other)
		if err == nil {
			if pricing.BillingMode == "token" {
				costs, err = upstreamTokenCosts(pricing, usage)
			} else {
				costs, err = upstreamExpressionCosts(pricing.Expression, usage)
			}
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, errMissingUpstreamPrice):
			log.UpstreamCostStatus = "missing_pricing"
		case errors.Is(err, errUnsupportedUpstreamCost):
			log.UpstreamCostStatus = "unsupported"
		default:
			log.UpstreamCostStatus = "error"
		}
		return
	}
	// Cumulative rounding keeps the persisted parts equal to the rounded total.
	// Strict quota conversion rejects overflow instead of recording an accurate-
	// looking saturated price.
	var rounded [5]int
	cumulative := float64(0)
	previous := 0
	for i, cost := range costs {
		if cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
			log.UpstreamCostStatus = "error"
			return
		}
		cumulative += cost / 1_000_000 * common.QuotaPerUnit * pricing.GroupRatio
		total, err := common.QuotaRoundStrict(cumulative)
		if err != nil {
			log.UpstreamCostStatus = "error"
			return
		}
		rounded[i] = total - previous
		previous = total
	}
	log.UpstreamInputCost = rounded[0]
	log.UpstreamCompletionCost = rounded[1]
	log.UpstreamCacheReadCost = rounded[2]
	log.UpstreamCacheCreateCost = rounded[3]
	log.UpstreamOtherCost = rounded[4]
	log.UpstreamCost = previous
	log.UpstreamCostStatus = "recorded"
}

type upstreamCostUsage struct {
	input, output, read, write, write1h, write12h, inputLen float64
	inputInclusive                                          bool
}

func upstreamLogTokenCount(other *LogOther, key string) (float64, bool, error) {
	if other == nil {
		return 0, false, nil
	}
	value, ok := other.public[key]
	if !ok {
		return 0, false, nil
	}
	var count float64
	switch v := value.(type) {
	case int:
		count = float64(v)
	case int32:
		count = float64(v)
	case int64:
		count = float64(v)
	case uint:
		count = float64(v)
	case uint64:
		count = float64(v)
	case float64:
		count = v
	case float32:
		count = float64(v)
	case json.Number:
		var err error
		count, err = v.Float64()
		if err != nil {
			return 0, true, fmt.Errorf("invalid upstream token quantity %s", key)
		}
	default:
		return 0, true, fmt.Errorf("invalid upstream token quantity %s", key)
	}
	if count < 0 || math.IsNaN(count) || math.IsInf(count, 0) || math.Trunc(count) != count {
		return 0, true, fmt.Errorf("invalid upstream token quantity %s", key)
	}
	return count, true, nil
}

func logUpstreamTokenUsage(log *Log, other *LogOther) (upstreamCostUsage, error) {
	usage := upstreamCostUsage{input: float64(log.PromptTokens), output: float64(log.CompletionTokens), inputInclusive: true}
	if usage.input < 0 || usage.output < 0 {
		return usage, fmt.Errorf("negative upstream token quantity")
	}
	values := []*float64{&usage.read, &usage.write, &usage.write1h, &usage.write12h}
	for i, key := range []string{"cache_tokens", "cache_write_tokens", "cache_creation_tokens_1h", "cache_creation_tokens_12h"} {
		count, _, err := upstreamLogTokenCount(other, key)
		if err != nil {
			return usage, err
		}
		*values[i] = count
	}
	if usage.write1h+usage.write12h > usage.write {
		return usage, fmt.Errorf("upstream cache write split exceeds total")
	}
	total, hasTotal, err := upstreamLogTokenCount(other, "input_tokens_total")
	if err != nil {
		return usage, err
	}
	anthropic := false
	if other != nil {
		anthropic = other.public["usage_semantic"] == "anthropic"
	}
	switch {
	case hasTotal:
		usage.inputLen = total
		usage.input = math.Max(total-usage.read-usage.write, 0)
	case anthropic:
		usage.inputInclusive = false
		usage.inputLen = usage.input + usage.read + usage.write
	default:
		usage.inputLen = usage.input
		usage.input = math.Max(usage.input-usage.read-usage.write, 0)
	}
	usage.write -= usage.write1h + usage.write12h
	return usage, nil
}

func upstreamTokenCosts(pricing ChannelCostPricing, usage upstreamCostUsage) ([5]float64, error) {
	var costs [5]float64
	quantities := []float64{usage.input, usage.output, usage.read, usage.write, usage.write1h, usage.write12h}
	prices := []*float64{pricing.InputPrice, pricing.OutputPrice, pricing.CacheReadPrice, pricing.CacheCreatePrice, pricing.CacheCreate1hPrice, pricing.CacheCreate12hPrice}
	for i, quantity := range quantities {
		if quantity == 0 {
			continue
		}
		if prices[i] == nil {
			return costs, errMissingUpstreamPrice
		}
		segment := min(i, 3)
		costs[segment] += quantity * *prices[i]
	}
	return costs, nil
}
