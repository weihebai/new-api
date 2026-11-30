package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func agentOk(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": data})
}

func normalizeAgentDomain(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "https://")
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	return s
}

// GetAgentSelf 返回当前用户作为代理的信息（非代理返回 is_agent=false）。
func GetAgentSelf(c *gin.Context) {
	userId := c.GetInt("id")
	rate, err := model.GetUserAffRebateRate(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if rate == nil {
		agentOk(c, gin.H{"is_agent": false})
		return
	}
	levelName := ""
	if rate.LevelId > 0 {
		var lvl model.AgentLevel
		if err := model.DB.Where("id = ?", rate.LevelId).First(&lvl).Error; err == nil {
			levelName = lvl.Name
		}
	}
	var domain any = nil
	if d, derr := model.GetAgentDomainByAgentUser(userId); derr == nil && d != nil {
		domain = gin.H{
			"id": d.Id, "domain": d.Domain, "system_name": d.SystemName,
			"logo": d.Logo, "footer": d.Footer, "home_content": d.HomeContent,
			"test_quota_budget": d.TestQuotaBudget, "test_quota_used": d.TestQuotaUsed,
			"test_quota_remaining": d.TestQuotaBudget - d.TestQuotaUsed, "status": d.Status,
		}
	}
	agentOk(c, gin.H{
		"is_agent":                 true,
		"rate_percent":             rate.RatePercent,
		"level_id":                 rate.LevelId,
		"level_name":               levelName,
		"share_to_invitee_percent": rate.ShareToInviteePercent,
		"domain":                   domain,
	})
}

// SaveAgentDomain 代理绑定/编辑自己的专属域名与品牌（一个代理一个域名）。
func SaveAgentDomain(c *gin.Context) {
	userId := c.GetInt("id")
	rate, err := model.GetUserAffRebateRate(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if rate == nil {
		common.ApiErrorT(c, "Only agents can bind a domain")
		return
	}
	var req struct {
		Domain      string `json:"domain"`
		SystemName  string `json:"system_name"`
		Logo        string `json:"logo"`
		Footer      string `json:"footer"`
		HomeContent string `json:"home_content"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	nd := normalizeAgentDomain(req.Domain)
	if nd == "" || !strings.Contains(nd, ".") {
		common.ApiErrorT(c, "Invalid domain")
		return
	}
	var cnt int64
	if err := model.DB.Model(&model.AgentDomain{}).Where("domain = ? AND agent_user_id <> ?", nd, userId).Count(&cnt).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if cnt > 0 {
		common.ApiErrorT(c, "This domain is already bound by another agent")
		return
	}
	existing, derr := model.GetAgentDomainByAgentUser(userId)
	if derr != nil {
		common.ApiError(c, derr)
		return
	}
	if existing != nil {
		if err := model.DB.Transaction(func(tx *gorm.DB) error {
			row := tx.Model(&model.AgentDomain{}).Where("id = ? AND agent_user_id = ?", existing.Id, userId)
			updates := map[string]any{
				"system_name": req.SystemName, "logo": req.Logo,
				"footer": req.Footer, "home_content": req.HomeContent,
			}
			if err := row.Session(&gorm.Session{}).Where("domain = ?", nd).Updates(updates).Error; err != nil {
				return err
			}
			updates["domain"] = nd
			updates["session_origin_approved"] = false
			return row.Where("domain <> ?", nd).Updates(updates).Error
		}); err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		d := model.AgentDomain{Domain: nd, AgentUserId: userId, SystemName: req.SystemName, Logo: req.Logo, Footer: req.Footer, HomeContent: req.HomeContent, Status: 1}
		if err := model.DB.Create(&d).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	}
	_ = model.LoadAgentDomainCache()
	agentOk(c, gin.H{"saved": true})
}

// SetAgentShare 代理设置回馈被邀请人比例（0-50%）。
func SetAgentShare(c *gin.Context) {
	userId := c.GetInt("id")
	rate, err := model.GetUserAffRebateRate(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if rate == nil {
		common.ApiErrorT(c, "Only agents can set the share")
		return
	}
	var req struct {
		ShareToInviteePercent float64 `json:"share_to_invitee_percent"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if req.ShareToInviteePercent < 0 || req.ShareToInviteePercent > 50 {
		common.ApiErrorT(c, "Share percent must be between 0 and 50")
		return
	}
	if err := model.SetUserAffRebateSharePercent(userId, req.ShareToInviteePercent); err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"saved": true})
}

// GetAgentAffiliates 代理查看自己的邀请与返利明细（目前仅一级）。
func GetAgentAffiliates(c *gin.Context) {
	userId := c.GetInt("id")
	var records []model.AffRebateRecord
	if err := model.DB.Where("inviter_id = ?", userId).Order("id desc").Limit(500).Find(&records).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	ids := make([]int, 0, len(records))
	for _, r := range records {
		ids = append(ids, r.InviteeId)
	}
	nameMap := map[int]string{}
	if len(ids) > 0 {
		var users []model.User
		model.DB.Select("id", "username").Where("id IN ?", ids).Find(&users)
		for _, u := range users {
			nameMap[u.Id] = u.Username
		}
	}
	items := make([]gin.H, 0, len(records))
	for _, r := range records {
		items = append(items, gin.H{
			"invitee_id": r.InviteeId, "invitee_name": nameMap[r.InviteeId],
			"base_quota": r.BaseQuota, "rate_percent": r.RatePercent,
			"rebate_quota": r.RebateQuota, "invitee_rebate_quota": r.InviteeRebateQuota,
			"level": r.Level, "created_at": r.CreatedAt,
		})
	}
	var inviteeCount, totalInviter, totalInvitee int64
	model.DB.Model(&model.AffRebateRecord{}).Where("inviter_id = ?", userId).Distinct("invitee_id").Count(&inviteeCount)
	model.DB.Model(&model.AffRebateRecord{}).Where("inviter_id = ?", userId).Select("COALESCE(SUM(rebate_quota), 0)").Scan(&totalInviter)
	model.DB.Model(&model.AffRebateRecord{}).Where("inviter_id = ?", userId).Select("COALESCE(SUM(invitee_rebate_quota), 0)").Scan(&totalInvitee)
	agentOk(c, gin.H{
		"summary": gin.H{"invitee_count": inviteeCount, "total_rebate_quota": totalInviter, "total_invitee_rebate_quota": totalInvitee},
		"items":   items,
	})
}

// ---------- 管理员 ----------

func AdminListAgentLevels(c *gin.Context) {
	var levels []model.AgentLevel
	if err := model.DB.Order("sort_order asc, id asc").Find(&levels).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, levels)
}

type agentLevelReq struct {
	Name         string  `json:"name"`
	RatePercent  float64 `json:"rate_percent"`
	Rate2Percent float64 `json:"rate2_percent"`
	SortOrder    int     `json:"sort_order"`
}

func AdminCreateAgentLevel(c *gin.Context) {
	var req agentLevelReq
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	lvl := model.AgentLevel{Name: strings.TrimSpace(req.Name), RatePercent: req.RatePercent, Rate2Percent: req.Rate2Percent, SortOrder: req.SortOrder}
	if err := model.DB.Create(&lvl).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, lvl)
}

func AdminUpdateAgentLevel(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req agentLevelReq
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.DB.Model(&model.AgentLevel{}).Where("id = ?", id).Updates(map[string]any{
		"name": req.Name, "rate_percent": req.RatePercent, "rate2_percent": req.Rate2Percent, "sort_order": req.SortOrder,
	}).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"updated": true})
}

func AdminDeleteAgentLevel(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.DB.Delete(&model.AgentLevel{}, id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"deleted": true})
}

func AdminAssignAgentLevel(c *gin.Context) {
	var req struct {
		UserId  int `json:"user_id"`
		LevelId int `json:"level_id"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.UserId <= 0 || req.LevelId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var lvl model.AgentLevel
	if err := model.DB.Where("id = ?", req.LevelId).First(&lvl).Error; err != nil {
		common.ApiErrorT(c, "Level not found")
		return
	}
	if err := model.SetUserAgentLevel(req.UserId, lvl.Id, lvl.RatePercent); err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"assigned": true})
}

func AdminListAgentDomains(c *gin.Context) {
	var domains []model.AgentDomain
	if err := model.DB.Order("id desc").Find(&domains).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, domains)
}

func AdminApproveAgentDomainSession(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Domain string `json:"domain"`
	}
	if id <= 0 || common.DecodeJson(c.Request.Body, &req) != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	origin, err := common.NormalizeOrigin("https://" + req.Domain)
	if err != nil || req.Domain == "" || origin != "https://"+req.Domain || strings.Contains(req.Domain, ":") {
		common.ApiErrorT(c, "Invalid domain")
		return
	}
	result := model.DB.Model(&model.AgentDomain{}).
		Where("id = ? AND domain = ? AND status = ?", id, req.Domain, 1).
		Update("session_origin_approved", true)
	if result.Error != nil {
		common.ApiError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		common.ApiErrorT(c, "The domain has changed or is disabled. Refresh the list and try again.")
		return
	}
	recordManageAudit(c, "agent.domain_session_approve", map[string]any{"id": id, "domain": req.Domain})
	agentOk(c, gin.H{"updated": true})
}

func AdminSetAgentDomainStatus(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var req struct {
		Status int `json:"status"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	updates := map[string]any{"status": req.Status}
	if req.Status != 1 {
		updates["session_origin_approved"] = false
	}
	if err := model.DB.Model(&model.AgentDomain{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	_ = model.LoadAgentDomainCache()
	agentOk(c, gin.H{"updated": true})
}
