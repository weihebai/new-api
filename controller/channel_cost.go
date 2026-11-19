package controller

import (
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

// fillLogUpstreamCost 为管理端日志补充「上游渠道消耗」，按渠道成本倍率与售价倍率折算。
func fillLogUpstreamCost(logs []*model.Log) {
	if len(logs) == 0 {
		return
	}
	costs, err := model.GetChannelCostMap()
	if err != nil || len(costs) == 0 {
		return
	}
	for _, item := range logs {
		if item == nil || item.Quota <= 0 {
			continue
		}
		costRatio, ok := costs[model.ChannelCostKey(item.ChannelId, item.ModelName)]
		if !ok || costRatio <= 0 {
			continue
		}
		modelRatio, _, _ := ratio_setting.GetModelRatio(item.ModelName)
		saleRatio := modelRatio * ratio_setting.GetGroupRatio(item.Group)
		if saleRatio <= 0 {
			continue
		}
		item.UpstreamCost = int(math.Round(float64(item.Quota) * costRatio / saleRatio))
	}
}

func GetChannelCosts(c *gin.Context) {
	rows, err := model.GetChannelCostRatios()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{
		"items":     rows,
		"threshold": common.ChannelProfitThreshold,
	})
}

func SetChannelCost(c *gin.Context) {
	var req struct {
		ChannelId int     `json:"channel_id"`
		ModelName string  `json:"model_name"`
		CostRatio float64 `json:"cost_ratio"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.ChannelId <= 0 || strings.TrimSpace(req.ModelName) == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if req.CostRatio < 0 {
		common.ApiErrorT(c, "Invalid cost ratio")
		return
	}
	if err := model.SetChannelCostRatio(req.ChannelId, req.ModelName, req.CostRatio, "manual"); err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"updated": true})
}

func BulkSetChannelCosts(c *gin.Context) {
	var req struct {
		ChannelId int                `json:"channel_id"`
		Ratios    map[string]float64 `json:"ratios"`
		Source    string             `json:"source"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.ChannelId <= 0 || len(req.Ratios) == 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	source := req.Source
	if source != "manual" {
		source = "pulled"
	}
	saved := 0
	for name, ratio := range req.Ratios {
		if strings.TrimSpace(name) == "" || ratio < 0 {
			continue
		}
		if err := model.SetChannelCostRatio(req.ChannelId, name, ratio, source); err != nil {
			common.ApiError(c, err)
			return
		}
		saved++
	}
	agentOk(c, gin.H{"saved": saved})
}

func DeleteChannelCost(c *gin.Context) {
	var req struct {
		ChannelId int    `json:"channel_id"`
		ModelName string `json:"model_name"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.ChannelId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.DeleteChannelCostRatio(req.ChannelId, req.ModelName); err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"deleted": true})
}

type channelProfitRow struct {
	ChannelId   int     `json:"channel_id"`
	ChannelName string  `json:"channel_name"`
	Group       string  `json:"group"`
	ModelName   string  `json:"model_name"`
	SaleRatio   float64 `json:"sale_ratio"`
	CostRatio   float64 `json:"cost_ratio"`
	MarginPct   float64 `json:"margin_pct"`
	Source      string  `json:"source"`
	LowProfit   bool    `json:"low_profit"`
}

// GetChannelProfits 按「渠道 × 分组 × 模型」计算售价倍率、成本倍率与毛利率。
func GetChannelProfits(c *gin.Context) {
	var channels []model.Channel
	if err := model.DB.Select("id", "name", "group", "models").Find(&channels).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	costs, err := model.GetChannelCostMap()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	modelRatios := ratio_setting.GetModelRatioCopy()
	rows := make([]channelProfitRow, 0, 128)
	for _, channel := range channels {
		for _, modelName := range strings.Split(channel.Models, ",") {
			modelName = strings.TrimSpace(modelName)
			if modelName == "" {
				continue
			}
			costRatio, ok := costs[model.ChannelCostKey(channel.Id, modelName)]
			if !ok {
				continue
			}
			saleBase := modelRatios[modelName]
			if saleBase <= 0 {
				continue
			}
			for _, group := range strings.Split(channel.Group, ",") {
				group = strings.TrimSpace(group)
				if group == "" {
					continue
				}
				saleRatio := saleBase * ratio_setting.GetGroupRatio(group)
				if saleRatio <= 0 {
					continue
				}
				margin := (saleRatio - costRatio) / saleRatio * 100
				rows = append(rows, channelProfitRow{
					ChannelId:   channel.Id,
					ChannelName: channel.Name,
					Group:       group,
					ModelName:   modelName,
					SaleRatio:   saleRatio,
					CostRatio:   costRatio,
					MarginPct:   margin,
					Source:      costSourceFor(costs, channel.Id, modelName),
					LowProfit:   margin < float64(common.ChannelProfitThreshold),
				})
			}
		}
	}
	agentOk(c, gin.H{
		"items":     rows,
		"threshold": common.ChannelProfitThreshold,
	})
}

func costSourceFor(costs map[string]float64, channelId int, modelName string) string {
	if _, ok := costs[model.ChannelCostKey(channelId, modelName)]; ok {
		return "set"
	}
	return ""
}
