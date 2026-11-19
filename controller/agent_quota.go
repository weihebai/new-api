package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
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
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Quota <= 0 || strings.TrimSpace(req.Username) == "" {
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
	remaining := domain.TestQuotaBudget - domain.TestQuotaUsed
	if req.Quota > remaining {
		common.ApiErrorT(c, "Insufficient test quota budget")
		return
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.AgentDomain{}).Where("id = ?", domain.Id).
			Update("test_quota_used", gorm.Expr("test_quota_used + ?", req.Quota)).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", target.Id).
			Update("quota", gorm.Expr("quota + ?", req.Quota)).Error; err != nil {
			return err
		}
		g := model.TestQuotaGrant{AgentDomainId: domain.Id, AgentUserId: agentId, TargetUserId: target.Id, Quota: req.Quota}
		return tx.Create(&g).Error
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"granted": true, "remaining": remaining - req.Quota})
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
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Budget < 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.DB.Model(&model.AgentDomain{}).Where("id = ?", id).
		Update("test_quota_budget", req.Budget).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"updated": true})
}
