package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func recountAffCount(userId int) {
	if userId <= 0 {
		return
	}
	sub := model.DB.Model(&model.User{}).Where("inviter_id = ?", userId).Select("count(*)")
	model.DB.Model(&model.User{}).Where("id = ?", userId).Update("aff_count", sub)
}

// AdminSetUserInviter 给已注册用户补录/修改邀请人（支持邀请码或用户名）。
func AdminSetUserInviter(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		common.ApiErrorT(c, "Invalid user id")
		return
	}
	var req struct {
		Inviter string `json:"inviter"`
		Clear   bool   `json:"clear"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var user model.User
	if err := model.DB.First(&user, userId).Error; err != nil {
		common.ApiErrorT(c, "User not found")
		return
	}
	inviterId := 0
	if !req.Clear {
		key := strings.TrimSpace(req.Inviter)
		if key == "" {
			common.ApiErrorT(c, "Inviter code or username is required")
			return
		}
		var inviter model.User
		err := model.DB.Where("aff_code = ?", key).First(&inviter).Error
		if err != nil {
			err = model.DB.Where("username = ?", key).First(&inviter).Error
		}
		if err != nil {
			common.ApiErrorT(c, "Inviter not found")
			return
		}
		if inviter.Id == userId {
			common.ApiErrorT(c, "Cannot set the user as their own inviter")
			return
		}
		current := inviter.Id
		for depth := 0; depth < 20 && current != 0; depth++ {
			if current == userId {
				common.ApiErrorT(c, "Circular invitation detected")
				return
			}
			var upper int
			model.DB.Model(&model.User{}).Where("id = ?", current).Pluck("inviter_id", &upper)
			current = upper
		}
		inviterId = inviter.Id
	}
	oldInviterId := user.InviterId
	if err := model.DB.Model(&model.User{}).Where("id = ?", userId).
		Update("inviter_id", inviterId).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if oldInviterId != inviterId {
		recountAffCount(oldInviterId)
		recountAffCount(inviterId)
	}
	recordManageAudit(c, "user.set_inviter", map[string]any{
		"id":         userId,
		"inviter_id": inviterId,
	})
	agentOk(c, gin.H{"inviter_id": inviterId})
}
