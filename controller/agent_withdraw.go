package controller

import (
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func startOfDayUnix(now time.Time) int64 {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location()).Unix()
}

// SubmitRebateWithdraw 代理提交返利提现申请：冻结对应返利，等待管理员手动打款。
func SubmitRebateWithdraw(c *gin.Context) {
	userId := c.GetInt("id")
	rate, err := model.GetUserAffRebateRate(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if rate == nil {
		common.ApiErrorT(c, "Only agents can withdraw rebates")
		return
	}
	var req struct {
		AmountQuota int    `json:"amount_quota"`
		QrImage     string `json:"qr_image"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if req.AmountQuota <= 0 || strings.TrimSpace(req.QrImage) == "" {
		common.ApiErrorT(c, "Amount and payment QR code are required")
		return
	}
	if common.AffWithdrawMinQuota > 0 && req.AmountQuota < common.AffWithdrawMinQuota {
		common.ApiErrorT(c, "Amount is below the minimum withdrawal")
		return
	}
	feePercent := common.AffWithdrawFeePercent
	if req.AmountQuota > common.MaxWalletQuota || math.IsNaN(feePercent) || feePercent < 0 || feePercent > 100 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	// Round the net payout once, then assign the remainder to the fee.
	payout, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(req.AmountQuota)).
		Mul(decimal.NewFromInt(100).Sub(decimal.NewFromFloat(feePercent))).Shift(-2))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	fee := req.AmountQuota - payout
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		// Serialize submissions on the user's balance before the first snapshot read.
		res := tx.Model(&model.User{}).
			Where("id = ? AND aff_quota >= ?", userId, req.AmountQuota).
			Update("aff_quota", gorm.Expr("aff_quota - ?", req.AmountQuota))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return common.NewMessage("Insufficient rebate balance")
		}
		now := time.Now()
		var todayCount int64
		if err := tx.Model(&model.RebateWithdrawRequest{}).
			Where("user_id = ? AND created_at >= ?", userId, startOfDayUnix(now)).Count(&todayCount).Error; err != nil {
			return err
		}
		if todayCount != 0 {
			return common.NewMessage("Only one withdrawal is allowed per day")
		}
		req2 := model.RebateWithdrawRequest{
			UserId:      userId,
			AmountQuota: req.AmountQuota,
			CreatedAt:   now.Unix(),
			FeePercent:  &feePercent,
			FeeQuota:    &fee,
			PayoutQuota: &payout,
			QrImage:     req.QrImage,
			Status:      "pending",
		}
		return tx.Create(&req2).Error
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"submitted": true})
}

// GetMyRebateWithdraws 代理查看自己的提现记录。
func GetMyRebateWithdraws(c *gin.Context) {
	userId := c.GetInt("id")
	var rows []model.RebateWithdrawRequest
	if err := model.DB.Where("user_id = ?", userId).Order("id desc").Limit(50).Find(&rows).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{
		"items":              rows,
		"min_quota":          common.AffWithdrawMinQuota,
		"fee_percent":        common.AffWithdrawFeePercent,
		"can_withdraw_today": canWithdrawToday(userId),
	})
}

func canWithdrawToday(userId int) bool {
	var cnt int64
	err := model.DB.Model(&model.RebateWithdrawRequest{}).
		Where("user_id = ? AND created_at >= ?", userId, startOfDayUnix(time.Now())).Count(&cnt).Error
	return err == nil && cnt == 0
}

// AdminListRebateWithdraws 管理员查看全部提现申请。
func AdminListRebateWithdraws(c *gin.Context) {
	var rows []model.RebateWithdrawRequest
	if err := model.DB.Order("id desc").Limit(200).Find(&rows).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{
		"items":       rows,
		"fee_percent": common.AffWithdrawFeePercent,
		"min_quota":   common.AffWithdrawMinQuota,
	})
}

// AdminPayRebateWithdraw 标记提现已打款（可附打款凭证）。
func AdminPayRebateWithdraw(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		PayoutProof string `json:"payout_proof"`
		AdminRemark string `json:"admin_remark"`
	}
	_ = common.DecodeJson(c.Request.Body, &req)
	res := model.DB.Model(&model.RebateWithdrawRequest{}).
		Where("id = ? AND status = ?", id, "pending").
		Updates(map[string]any{
			"status":       "paid",
			"payout_proof": req.PayoutProof,
			"admin_remark": req.AdminRemark,
			"handled_at":   time.Now().Unix(),
		})
	if res.Error != nil {
		common.ApiError(c, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		common.ApiErrorT(c, "Request not found or already handled")
		return
	}
	agentOk(c, gin.H{"paid": true})
}

// AdminRejectRebateWithdraw 驳回提现申请并把冻结的返利退回。
func AdminRejectRebateWithdraw(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		AdminRemark string `json:"admin_remark"`
	}
	_ = common.DecodeJson(c.Request.Body, &req)
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.RebateWithdrawRequest{}).Where("id = ? AND status = ?", id, "pending").
			Updates(map[string]any{
				"status":       "rejected",
				"admin_remark": req.AdminRemark,
				"handled_at":   time.Now().Unix(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return common.NewMessage("Request not found or already handled")
		}
		var row model.RebateWithdrawRequest
		if err := tx.Select("user_id", "amount_quota").Where("id = ?", id).First(&row).Error; err != nil {
			return err
		}
		if row.AmountQuota <= 0 || row.AmountQuota > common.MaxWalletQuota {
			return common.NewMessage("Invalid parameters")
		}
		res = tx.Model(&model.User{}).Where("id = ? AND aff_quota <= ?", row.UserId, common.MaxWalletQuota-row.AmountQuota).
			Update("aff_quota", gorm.Expr("aff_quota + ?", row.AmountQuota))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return common.NewMessage("Invalid parameters")
		}
		return nil
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	agentOk(c, gin.H{"rejected": true})
}
