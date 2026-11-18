package model

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

// AffRebateRecord 记录一次「被邀请人充值」为邀请人产生的返利；trade_no 唯一用于幂等去重。
type AffRebateRecord struct {
	Id                  int     `json:"id"`
	InviterId           int     `json:"inviter_id" gorm:"index"`
	InviteeId           int     `json:"invitee_id" gorm:"index"`
	TopUpId             int     `json:"topup_id" gorm:"index"`
	TradeNo             string  `json:"trade_no" gorm:"type:varchar(255);uniqueIndex"`
	BaseQuota           int     `json:"base_quota"`
	RatePercent         float64 `json:"rate_percent"`
	RebateQuota         int     `json:"rebate_quota"`
	Level               int     `json:"level" gorm:"default:1"`
	UplineId            int     `json:"upline_id" gorm:"default:0"`
	InviteeRebateQuota  int     `json:"invitee_rebate_quota" gorm:"default:0"`
	CreatedAt           int64   `json:"created_at" gorm:"autoCreateTime"`
}

func (AffRebateRecord) TableName() string { return "aff_rebate_records" }

// AffRebateRate 用户级专属返利比例（有记录即视为代理）；无记录时沿用全局比例。
type AffRebateRate struct {
	UserId                int     `json:"user_id" gorm:"primaryKey;column:user_id"`
	RatePercent           float64 `json:"rate_percent"`
	LevelId               int     `json:"level_id" gorm:"default:0"`
	ShareToInviteePercent float64 `json:"share_to_invitee_percent" gorm:"default:0"`
	UpdatedAt             int64   `json:"updated_at" gorm:"autoUpdateTime"`
}

func (AffRebateRate) TableName() string { return "aff_rebate_rates" }

// GetUserAffRebateRatePercent 返回用户专属返利比例；不存在返回 nil。
func GetUserAffRebateRatePercent(userId int) (*float64, error) {
	var rate AffRebateRate
	err := DB.Where("user_id = ?", userId).First(&rate).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	v := rate.RatePercent
	return &v, nil
}

// GetUserAffRebateRate 返回用户专属返利配置；不存在返回 nil（非代理）。
func GetUserAffRebateRate(userId int) (*AffRebateRate, error) {
	var rate AffRebateRate
	err := DB.Where("user_id = ?", userId).First(&rate).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &rate, nil
}

// SetUserAffRebateRatePercent 设置/清除用户专属返利比例（ratePercent==nil 表示清除），保留等级与回馈比例。
func SetUserAffRebateRatePercent(userId int, ratePercent *float64) error {
	if ratePercent == nil {
		return DB.Where("user_id = ?", userId).Delete(&AffRebateRate{}).Error
	}
	res := DB.Model(&AffRebateRate{}).Where("user_id = ?", userId).Update("rate_percent", *ratePercent)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return DB.Create(&AffRebateRate{UserId: userId, RatePercent: *ratePercent}).Error
	}
	return nil
}

func clampAffRebateRatePercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func clampSharePercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 50 {
		return 50
	}
	return v
}

// loadInviterRebateConfigTx 返回邀请人的返利比例与回馈被邀请人比例（仅代理有回馈比例）。
func loadInviterRebateConfigTx(tx *gorm.DB, inviterId int) (ratePercent float64, sharePercent float64) {
	var row AffRebateRate
	if err := tx.Where("user_id = ?", inviterId).First(&row).Error; err == nil {
		return clampAffRebateRatePercent(row.RatePercent), clampSharePercent(row.ShareToInviteePercent)
	}
	return clampAffRebateRatePercent(common.AffRebateRatePercent), 0
}

// accrueAffiliateRebateTx 在充值入账事务内按「实充额度 × 邀请人比例」返利，并按代理设置回馈被邀请人。
// 幂等由 AffRebateRecord.trade_no 唯一约束 + 调用方订单状态判断共同保证。
func accrueAffiliateRebateTx(tx *gorm.DB, topUp *TopUp, creditedQuota int) error {
	if topUp == nil || creditedQuota <= 0 {
		return nil
	}
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return nil
	}
	var inviterId int
	if err := tx.Model(&User{}).Where("id = ?", topUp.UserId).Pluck("inviter_id", &inviterId).Error; err != nil {
		return err
	}
	if inviterId == 0 || inviterId == topUp.UserId {
		return nil
	}
	ratePercent, sharePercent := loadInviterRebateConfigTx(tx, inviterId)
	if ratePercent <= 0 {
		return nil
	}
	rebateQuota := int(math.Round(float64(creditedQuota) * ratePercent / 100.0))
	if rebateQuota <= 0 {
		return nil
	}
	if common.AffRebatePerInviteeCap > 0 {
		var existing int64
		if err := tx.Model(&AffRebateRecord{}).
			Where("inviter_id = ? AND invitee_id = ?", inviterId, topUp.UserId).
			Select("COALESCE(SUM(rebate_quota), 0)").
			Row().Scan(&existing); err != nil {
			return err
		}
		remaining := common.AffRebatePerInviteeCap - int(existing)
		if remaining <= 0 {
			return nil
		}
		if rebateQuota > remaining {
			rebateQuota = remaining
		}
	}
	inviteeShareQuota := 0
	inviterNetQuota := rebateQuota
	if common.AffInviteeRebateEnabled && sharePercent > 0 {
		inviteeShareQuota = int(math.Round(float64(rebateQuota) * sharePercent / 100.0))
		if inviteeShareQuota > rebateQuota {
			inviteeShareQuota = rebateQuota
		}
		if inviteeShareQuota < 0 {
			inviteeShareQuota = 0
		}
		inviterNetQuota = rebateQuota - inviteeShareQuota
	}
	record := &AffRebateRecord{
		InviterId:          inviterId,
		InviteeId:          topUp.UserId,
		TopUpId:            topUp.Id,
		TradeNo:            topUp.TradeNo,
		BaseQuota:          creditedQuota,
		RatePercent:        ratePercent,
		RebateQuota:        inviterNetQuota,
		Level:              1,
		InviteeRebateQuota: inviteeShareQuota,
	}
	if err := tx.Create(record).Error; err != nil {
		return nil
	}
	if err := tx.Model(&User{}).Where("id = ?", inviterId).Updates(map[string]any{
		"aff_quota":   gorm.Expr("aff_quota + ?", inviterNetQuota),
		"aff_history": gorm.Expr("aff_history + ?", inviterNetQuota),
	}).Error; err != nil {
		return err
	}
	if inviteeShareQuota > 0 {
		if err := tx.Model(&User{}).Where("id = ?", topUp.UserId).
			Update("quota", gorm.Expr("quota + ?", inviteeShareQuota)).Error; err != nil {
			return err
		}
	}
	return nil
}
