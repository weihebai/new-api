package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// AdminManualTopUp 管理员线下收款后手工入账，计入充值单并按规则产生返利。
func AdminManualTopUp(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		common.ApiErrorT(c, "Invalid user id")
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
		Remark string  `json:"remark"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil || req.Amount <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var user model.User
	if err := model.DB.First(&user, userId).Error; err != nil {
		common.ApiErrorT(c, "User not found")
		return
	}
	operatorId := c.GetInt("id")
	topUp, quota, err := model.ManualTopUp(userId, req.Amount, operatorId, strings.TrimSpace(req.Remark), c.ClientIP())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "user.manual_topup", map[string]any{
		"id":       userId,
		"username": user.Username,
		"amount":   req.Amount,
		"quota":    quota,
		"trade_no": topUp.TradeNo,
		"remark":   req.Remark,
	})
	agentOk(c, gin.H{
		"trade_no": topUp.TradeNo,
		"quota":    quota,
	})
}
