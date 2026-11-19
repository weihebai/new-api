package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

type agentListRow struct {
	UserId                int     `json:"user_id"`
	Username              string  `json:"username"`
	Email                 string  `json:"email"`
	LevelId               int     `json:"level_id"`
	LevelName             string  `json:"level_name"`
	RatePercent           float64 `json:"rate_percent"`
	Rate2Percent          float64 `json:"rate2_percent"`
	ShareToInviteePercent float64 `json:"share_to_invitee_percent"`
	AffQuota              int     `json:"aff_quota"`
	AffHistoryQuota       int     `json:"aff_history_quota"`
	AffCount              int     `json:"aff_count"`
	Domain                string  `json:"domain"`
}

// AdminListAgents 返回所有代理（拥有专属返利比例的用户）的列表。
func AdminListAgents(c *gin.Context) {
	var rows []agentListRow
	err := model.DB.Table("aff_rebate_rates AS r").
		Select("r.user_id AS user_id, u.username AS username, u.email AS email, r.level_id AS level_id, COALESCE(l.name,'') AS level_name, r.rate_percent AS rate_percent, COALESCE(l.rate2_percent,0) AS rate2_percent, r.share_to_invitee_percent AS share_to_invitee_percent, u.aff_quota AS aff_quota, u.aff_history AS aff_history_quota, u.aff_count AS aff_count, COALESCE(d.domain,'') AS domain").
		Joins("LEFT JOIN users u ON u.id = r.user_id").
		Joins("LEFT JOIN agent_levels l ON l.id = r.level_id").
		Joins("LEFT JOIN agent_domains d ON d.agent_user_id = r.user_id").
		Order("r.user_id ASC").
		Scan(&rows).Error
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, rows)
}

// AdminRevokeAgent 取消某用户的代理身份（删除其专属比例并停用其域名）。
func AdminRevokeAgent(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("user_id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.DB.Where("user_id = ?", id).Delete(&model.AffRebateRate{}).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DB.Where("agent_user_id = ?", id).Delete(&model.AgentDomain{}).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	_ = model.LoadAgentDomainCache()
	agentOk(c, gin.H{"revoked": true})
}
