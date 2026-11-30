package controller

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

type costPricingGroup struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Ratio float64 `json:"ratio"`
}
type upstreamCostPricingResult struct {
	Rows       []model.ChannelCostPricing `json:"items"`
	Groups     []costPricingGroup         `json:"groups"`
	NeedsGroup bool                       `json:"needs_group"`
	Skipped    []string                   `json:"skipped"`
}
type upstreamNewAPIPrice struct {
	ModelName        string   `json:"model_name"`
	QuotaType        int      `json:"quota_type"`
	ModelRatio       *float64 `json:"model_ratio"`
	CompletionRatio  *float64 `json:"completion_ratio"`
	CacheRatio       *float64 `json:"cache_ratio"`
	CreateCacheRatio *float64 `json:"create_cache_ratio"`
	ModelPrice       *float64 `json:"model_price"`
	BillingMode      string   `json:"billing_mode"`
	BillingExpr      string   `json:"billing_expr"`
}
type sub2APICostInterval struct {
	MinTokens         int      `json:"min_tokens"`
	MaxTokens         *int     `json:"max_tokens"`
	InputPrice        *float64 `json:"input_price"`
	OutputPrice       *float64 `json:"output_price"`
	CacheReadPrice    *float64 `json:"cache_read_price"`
	CacheWritePrice   *float64 `json:"cache_write_price"`
	CacheWrite1hPrice *float64 `json:"cache_write_1h_price"`
}
type sub2APICostPrice struct {
	BillingMode       string                `json:"billing_mode"`
	InputPrice        *float64              `json:"input_price"`
	OutputPrice       *float64              `json:"output_price"`
	CacheReadPrice    *float64              `json:"cache_read_price"`
	CacheWritePrice   *float64              `json:"cache_write_price"`
	CacheWrite1hPrice *float64              `json:"cache_write_1h_price"`
	PerRequestPrice   *float64              `json:"per_request_price"`
	Intervals         []sub2APICostInterval `json:"intervals"`
	Reasoning         map[string]float64    `json:"reasoning_effort_multipliers"`
}

func scaledPrice(value *float64, scale float64) *float64 {
	if value == nil {
		return nil
	}
	v := *value * scale
	return &v
}
func parseUpstreamCostPricing(channelID int, body []byte, format, group string, override *float64) (upstreamCostPricingResult, error) {
	result := upstreamCostPricingResult{Rows: []model.ChannelCostPricing{}, Groups: []costPricingGroup{}, Skipped: []string{}}
	if override != nil && (math.IsNaN(*override) || math.IsInf(*override, 0) || *override < 0) {
		return result, fmt.Errorf("invalid upstream group multiplier")
	}
	var envelope struct {
		Success    *bool              `json:"success"`
		Code       *int               `json:"code"`
		Data       json.RawMessage    `json:"data"`
		GroupRatio map[string]float64 `json:"group_ratio"`
	}
	if err := common.Unmarshal(body, &envelope); err != nil {
		return result, fmt.Errorf("upstream did not return a pricing JSON document")
	}
	if envelope.Success != nil && !*envelope.Success || envelope.Code != nil && *envelope.Code != 0 {
		return result, fmt.Errorf("upstream refused the pricing request")
	}
	if format == "sub2api" {
		return parseSub2APICostPricing(channelID, envelope.Data, group, override)
	}
	for key, rate := range envelope.GroupRatio {
		result.Groups = append(result.Groups, costPricingGroup{key, key, rate})
	}
	sort.Slice(result.Groups, func(i, j int) bool { return result.Groups[i].ID < result.Groups[j].ID })
	rate := 1.0
	if group != "" {
		v, ok := envelope.GroupRatio[group]
		if !ok {
			return result, fmt.Errorf("upstream group not found")
		}
		rate = v
	} else if override == nil {
		if len(result.Groups) != 1 {
			result.NeedsGroup = true
			return result, nil
		}
		group = result.Groups[0].ID
		rate = result.Groups[0].Ratio
	}
	if override != nil {
		rate = *override
	}
	var items []upstreamNewAPIPrice
	if err := common.Unmarshal(envelope.Data, &items); err != nil {
		return result, fmt.Errorf("unsupported upstream pricing format (expected New API /api/pricing)")
	}
	if len(items) == 0 {
		return result, fmt.Errorf("upstream returned no model prices")
	}
	for _, item := range items {
		row := model.ChannelCostPricing{ChannelId: channelID, ModelName: item.ModelName, GroupRatio: rate, Source: "upstream", UpstreamGroup: group}
		switch {
		case item.BillingMode == "tiered_expr":
			row.BillingMode = "tiered_expr"
			row.Expression = item.BillingExpr
		case item.QuotaType == 1:
			row.BillingMode = "fixed"
			row.FixedPrice = item.ModelPrice
		case item.BillingMode != "" && item.BillingMode != "ratio":
			result.Skipped = append(result.Skipped, item.ModelName+": unsupported billing mode")
			continue
		case item.ModelRatio != nil:
			row.BillingMode = "token"
			row.InputPrice = scaledPrice(item.ModelRatio, 1000.0/float64(ratio_setting.USD))
			if item.CompletionRatio != nil {
				row.OutputPrice = scaledPrice(row.InputPrice, *item.CompletionRatio)
			}
			if item.CacheRatio != nil {
				row.CacheReadPrice = scaledPrice(row.InputPrice, *item.CacheRatio)
			}
			if item.CreateCacheRatio != nil {
				row.CacheCreatePrice = scaledPrice(row.InputPrice, *item.CreateCacheRatio)
			}
		default:
			result.Skipped = append(result.Skipped, item.ModelName+": missing model prices")
			continue
		}
		if err := model.ValidateChannelCostPricing(row); err != nil {
			result.Skipped = append(result.Skipped, row.ModelName+": "+err.Error())
			continue
		}
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}
func sub2APITierExpression(iv sub2APICostInterval) (string, error) {
	if iv.InputPrice == nil || iv.OutputPrice == nil {
		return "", fmt.Errorf("tier has missing input/output prices")
	}
	expr := []string{}
	for _, item := range []struct {
		name string
		v    *float64
	}{{"p", iv.InputPrice}, {"c", iv.OutputPrice}, {"cr", iv.CacheReadPrice}, {"cc", iv.CacheWritePrice}, {"cc1h", iv.CacheWrite1hPrice}} {
		if item.v == nil {
			continue
		}
		if math.IsNaN(*item.v) || math.IsInf(*item.v, 0) || *item.v < 0 {
			return "", fmt.Errorf("invalid tier price")
		}
		expr = append(expr, item.name+" * "+strconv.FormatFloat(*item.v*1e6, 'g', -1, 64))
	}
	return strings.Join(expr, " + "), nil
}
func parseSub2APICostPricing(channelID int, data json.RawMessage, group string, override *float64) (upstreamCostPricingResult, error) {
	result := upstreamCostPricingResult{Rows: []model.ChannelCostPricing{}, Groups: []costPricingGroup{}, Skipped: []string{}}
	var catalog struct {
		Groups []struct {
			ID             int     `json:"id"`
			Name           string  `json:"name"`
			RateMultiplier float64 `json:"rate_multiplier"`
			PeakEnabled    bool    `json:"peak_rate_enabled"`
			Models         []struct {
				Name        string            `json:"name"`
				Pricing     *sub2APICostPrice `json:"pricing"`
				Basis       string            `json:"long_context_basis"`
				TimePricing json.RawMessage   `json:"time_pricing"`
			} `json:"models"`
		} `json:"groups"`
	}
	if common.Unmarshal(data, &catalog) != nil || len(catalog.Groups) == 0 {
		return result, fmt.Errorf("Sub2API model plaza is unavailable or has no visible groups")
	}
	for _, g := range catalog.Groups {
		result.Groups = append(result.Groups, costPricingGroup{strconv.Itoa(g.ID), g.Name, g.RateMultiplier})
	}
	if group == "" {
		if len(catalog.Groups) != 1 {
			result.NeedsGroup = true
			return result, nil
		}
		group = strconv.Itoa(catalog.Groups[0].ID)
	}
	found := false
	for _, g := range catalog.Groups {
		if strconv.Itoa(g.ID) != group {
			continue
		}
		found = true
		if g.PeakEnabled {
			return result, fmt.Errorf("upstream group uses peak-hour pricing; automatic cost import is not supported")
		}
		rate := g.RateMultiplier
		if override != nil {
			rate = *override
		}
		for _, m := range g.Models {
			if m.Pricing == nil {
				result.Skipped = append(result.Skipped, m.Name+": no upstream selling price")
				continue
			}
			if len(m.Pricing.Reasoning) > 0 || len(m.TimePricing) > 0 && string(m.TimePricing) != "null" {
				result.Skipped = append(result.Skipped, m.Name+": dynamic request/time pricing is not supported")
				continue
			}
			price := m.Pricing
			row := model.ChannelCostPricing{ChannelId: channelID, ModelName: m.Name, GroupRatio: rate, Source: "upstream", UpstreamGroup: group, BillingMode: price.BillingMode}
			switch price.BillingMode {
			case "token":
				row.InputPrice = scaledPrice(price.InputPrice, 1e6)
				row.OutputPrice = scaledPrice(price.OutputPrice, 1e6)
				row.CacheReadPrice = scaledPrice(price.CacheReadPrice, 1e6)
				row.CacheCreatePrice = scaledPrice(price.CacheWritePrice, 1e6)
				row.CacheCreate1hPrice = scaledPrice(price.CacheWrite1hPrice, 1e6)
				if len(price.Intervals) > 0 {
					if m.Basis != "" && m.Basis != "whole_request" {
						result.Skipped = append(result.Skipped, m.Name+": marginal tiers unsupported")
						continue
					}
					ivs := price.Intervals
					sort.Slice(ivs, func(i, j int) bool { return ivs[i].MinTokens < ivs[j].MinTokens })
					valid := ivs[0].MinTokens == 0
					expr := ""
					for i := len(ivs) - 1; i >= 0; i-- {
						iv := ivs[i]
						base, err := sub2APITierExpression(iv)
						if err != nil {
							valid = false
							break
						}
						if i == len(ivs)-1 {
							if iv.MaxTokens != nil {
								valid = false
								break
							}
							expr = "(" + base + ")"
						} else {
							if iv.MaxTokens == nil || *iv.MaxTokens != ivs[i+1].MinTokens || *iv.MaxTokens <= iv.MinTokens {
								valid = false
								break
							}
							expr = fmt.Sprintf("len <= %d ? (%s) : (%s)", *iv.MaxTokens, base, expr)
						}
					}
					if !valid {
						result.Skipped = append(result.Skipped, m.Name+": incomplete tier prices or boundaries")
						continue
					}
					row.BillingMode = "tiered_expr"
					row.Expression = expr
				}
			case "per_request":
				row.BillingMode = "fixed"
				row.FixedPrice = price.PerRequestPrice
			default:
				result.Skipped = append(result.Skipped, m.Name+": unsupported media billing mode")
				continue
			}
			if err := model.ValidateChannelCostPricing(row); err != nil {
				result.Skipped = append(result.Skipped, m.Name+": "+err.Error())
				continue
			}
			result.Rows = append(result.Rows, row)
		}
	}
	if !found {
		return result, fmt.Errorf("upstream group not found")
	}
	return result, nil
}
