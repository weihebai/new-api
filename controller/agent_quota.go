package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// GrantTestQuota 代理给自己域名下的用户发放测试额度（受预算限制，写审计流水）。
func GrantTestQuota(c *gin.Context) {
	agentId := c.GetInt("id")
	rate, err := model.GetUserAffRebateRate(agentId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if rate == nil {
		common.ApiErrorT(c, "Only agents can grant test quota")
		return
	}
	domain, err := model.GetAgentDomainByAgentUser(agentId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if domain == nil {
		common.ApiErrorT(c, "Please bind a domain first")
		return
	}
	var req struct {
		Username string `json:"username"`
		Quota    int    `json:"quota"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Quota <= 0 || req.Quota > common.MaxWalletQuota || strings.TrimSpace(req.Username) == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var target model.User
	if err := model.DB.Where("username = ?", strings.TrimSpace(req.Username)).First(&target).Error; err != nil {
		common.ApiErrorT(c, "User not found")
		return
	}
	if target.Id == agentId || target.InviterId != agentId {
		common.ApiErrorT(c, "This user is not in your domain")
		return
	}
	remaining, err := model.GrantAgentTestQuota(&model.TestQuotaGrant{
		AgentDomainId: domain.Id, AgentUserId: agentId, TargetUserId: target.Id, Quota: req.Quota,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"granted": true, "remaining": remaining})
}

// AdminSetAgentDomainBudget 管理员设置代理域名的测试额度总预算。
func AdminSetAgentDomainBudget(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		Budget int `json:"budget"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Budget < 0 || req.Budget > common.MaxWalletQuota {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	res := model.DB.Model(&model.AgentDomain{}).Where("id = ? AND test_quota_used <= ?", id, req.Budget).
		Update("test_quota_budget", req.Budget)
	if res.Error != nil {
		common.ApiError(c, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		// MySQL may report zero rows for an unchanged budget.
		var domain model.AgentDomain
		if err := model.DB.First(&domain, id).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		if domain.TestQuotaBudget != req.Budget || domain.TestQuotaUsed > req.Budget {
			common.ApiErrorT(c, "Budget cannot be lower than the amount already used")
			return
		}
	}
	agentOk(c, gin.H{"updated": true})
}
