package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetChannelCostPricing(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	rows, err := model.GetChannelCostPricings(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"items": rows})
}

func SaveChannelCostPricing(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		Items []struct {
			model.ChannelCostPricing
			GroupRatio *float64 `json:"group_ratio"`
		} `json:"items"`
	}
	if common.DecodeJson(c.Request.Body, &req) != nil || len(req.Items) == 0 || len(req.Items) > 1000 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if _, err := model.GetChannelById(id, false); err != nil {
		common.ApiErrorT(c, "Channel does not exist")
		return
	}
	rows := make([]model.ChannelCostPricing, len(req.Items))
	for i, item := range req.Items {
		if item.GroupRatio == nil {
			common.ApiErrorT(c, "Upstream group multiplier is required")
			return
		}
		rows[i] = item.ChannelCostPricing
		rows[i].GroupRatio = *item.GroupRatio
		rows[i].Source = "manual"
		rows[i].SourceURL = ""
	}
	if err := model.SaveChannelCostPricings(id, rows); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "channel.cost_pricing_save", map[string]any{"channel_id": id, "count": len(req.Items)})
	agentOk(c, gin.H{"saved": len(req.Items)})
}

// FetchChannelCostPricing saves upstream selling prices as our channel costs.
// It never modifies local model pricing or sends management credentials upstream.
func FetchChannelCostPricing(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		Format        string   `json:"format"`
		UpstreamGroup string   `json:"upstream_group"`
		GroupRatio    *float64 `json:"group_ratio"`
		Preview       bool     `json:"preview"`
	}
	if common.DecodeJson(c.Request.Body, &req) != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	ch, err := model.GetChannelById(id, true)
	if err != nil {
		common.ApiErrorT(c, "Channel does not exist")
		return
	}
	format := req.Format
	if format == "" || format == "auto" {
		format = "newapi"
		if ch.Type == constant.ChannelTypeSub2API {
			format = "sub2api"
		}
	}
	endpoint := "/api/pricing"
	switch format {
	case "sub2api":
		endpoint = "/api/v1/model-plaza"
	case "newapi":
	default:
		common.ApiErrorT(c, "Unsupported upstream pricing format")
		return
	}
	base, err := url.Parse(strings.TrimRight(ch.GetBaseURL(), "/"))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Scheme != "https" && base.Scheme != "http") {
		common.ApiErrorT(c, "Invalid upstream URL")
		return
	}
	target := strings.TrimRight(base.String(), "/") + endpoint
	body, err := fetchChannelCostPricingDocument(c.Request.Context(), target, "")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	parsed, err := parseUpstreamCostPricing(id, body, format, req.UpstreamGroup, req.GroupRatio)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if parsed.NeedsGroup {
		agentOk(c, gin.H{"items": parsed.Rows, "groups": parsed.Groups, "needs_group": true, "skipped": parsed.Skipped, "saved": 0})
		return
	}
	if format == "sub2api" && req.GroupRatio == nil {
		verified := false
		if base.Scheme == "https" && !ch.ChannelInfo.IsMultiKey {
			key, _, keyErr := ch.GetNextEnabledKey()
			if keyErr == nil {
				rateBody, rateErr := fetchChannelCostPricingDocument(c.Request.Context(), strings.TrimRight(base.String(), "/")+"/v1/sub2api/billing", key)
				if rateErr == nil {
					var billing struct {
						Object string   `json:"object"`
						Rate   *float64 `json:"resolved_rate_multiplier"`
						Peak   bool     `json:"peak_rate_enabled"`
					}
					if common.Unmarshal(rateBody, &billing) == nil && billing.Object == "sub2api.key_billing" && billing.Rate != nil && !billing.Peak {
						for i := range parsed.Rows {
							parsed.Rows[i].GroupRatio = *billing.Rate
						}
						verified = true
					}
				}
			}
		}
		if !verified {
			common.ApiErrorT(c, "Cannot verify the upstream key multiplier. Enter the confirmed upstream group multiplier and fetch again.")
			return
		}
	}
	// Bind imported prices to actual upstream model names, including channel mappings.
	available := map[string]bool{}
	for name := range strings.SplitSeq(ch.Models, ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			available[name] = true
		}
	}
	if ch.ModelMapping != nil && *ch.ModelMapping != "" {
		var mapping map[string]string
		if common.UnmarshalJsonStr(*ch.ModelMapping, &mapping) != nil {
			common.ApiErrorT(c, "Invalid model mapping")
			return
		}
		for local, remote := range mapping {
			if available[local] {
				available[remote] = true
			}
		}
	}
	filtered := make([]model.ChannelCostPricing, 0, len(parsed.Rows))
	for _, row := range parsed.Rows {
		if !available[row.ModelName] {
			continue
		}
		row.ChannelId = id
		row.SourceURL = target
		filtered = append(filtered, row)
	}
	if len(filtered) == 0 {
		common.ApiErrorT(c, "No usable upstream prices matched the channel models")
		return
	}
	saved := 0
	if !req.Preview {
		if err := model.SaveChannelCostPricings(id, filtered); err != nil {
			common.ApiError(c, err)
			return
		}
		saved = len(filtered)
		recordManageAudit(c, "channel.cost_pricing_fetch", map[string]any{"channel_id": id, "count": saved, "source": format})
	}
	agentOk(c, gin.H{"items": filtered, "groups": parsed.Groups, "needs_group": false, "skipped": parsed.Skipped, "saved": saved, "source": format})
}

func fetchChannelCostPricingDocument(parent context.Context, target, apiKey string) ([]byte, error) {
	if err := service.ValidateSSRFProtectedFetchURL(target); err != nil {
		return nil, fmt.Errorf("upstream pricing URL is blocked by fetch policy")
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid upstream pricing request")
	}
	req.Header.Set("Accept", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	baseClient := service.GetSSRFProtectedHTTPClient()
	if baseClient == nil {
		return nil, fmt.Errorf("upstream pricing HTTP client is unavailable")
	}
	client := *baseClient
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream pricing request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream pricing endpoint returned HTTP %d; it may require a website login or not publish prices", res.StatusCode)
	}
	const limit = 10 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read upstream prices")
	}
	if len(body) > limit {
		return nil, fmt.Errorf("upstream pricing document exceeds the size limit")
	}
	return body, nil
}
