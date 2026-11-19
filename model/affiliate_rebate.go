package model

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

// AffRebateRecord 记录一次「被邀请人充值」为邀请人产生的返利（含二级）；trade_no 唯一用于幂等去重。
type AffRebateRecord struct {
	Id                 int     `json:"id"`
	InviterId          int     `json:"inviter_id" gorm:"index"`
	InviteeId          int     `json:"invitee_id" gorm:"index"`
	TopUpId            int     `json:"topup_id" gorm:"index"`
	TradeNo            string  `json:"trade_no" gorm:"type:varchar(255);uniqueIndex"`
	BaseQuota          int     `json:"base_quota"`
	RatePercent        float64 `json:"rate_percent"`
	RebateQuota        int     `json:"rebate_quota"`
	Level              int     `json:"level" gorm:"default:1"`
	UplineId           int     `json:"upline_id" gorm:"default:0"`
	InviteeRebateQuota int     `json:"invitee_rebate_quota" gorm:"default:0"`
	L2InviterId        int     `json:"l2_inviter_id" gorm:"default:0"`
	L2RatePercent      float64 `json:"l2_rate_percent" gorm:"default:0"`
	L2RebateQuota      int     `json:"l2_rebate_quota" gorm:"default:0"`
	CreatedAt          int64   `json:"created_at" gorm:"autoCreateTime"`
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

func loadInviterRebateConfigTx(tx *gorm.DB, inviterId int) (ratePercent float64, sharePercent float64) {
	var row AffRebateRate
	if err := tx.Where("user_id = ?", inviterId).First(&row).Error; err == nil {
		return clampAffRebateRatePercent(row.RatePercent), clampSharePercent(row.ShareToInviteePercent)
	}
	return clampAffRebateRatePercent(common.AffRebateRatePercent), 0
}

// level2RateForAgentTx 返回某代理等级配置的二级返利比例（非代理/无等级返回 0）。
func level2RateForAgentTx(tx *gorm.DB, agentUserId int) float64 {
	var row AffRebateRate
	if err := tx.Where("user_id = ?", agentUserId).First(&row).Error; err != nil || row.LevelId <= 0 {
		return 0
	}
	var lvl AgentLevel
	if err := tx.Where("id = ?", row.LevelId).First(&lvl).Error; err != nil {
		return 0
	}
	return clampAffRebateRatePercent(lvl.Rate2Percent)
}

// accrueAffiliateRebateTx 在充值入账事务内按「实充额度 × 邀请人比例」返利，并按代理设置回馈被邀请人，
// 以及按等级二级比例给上级代理额外返利（平台承担）。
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
	// 二级分销：仅代理体系、平台额外承担、按充值金额。
	if common.AffSecondLevelEnabled {
		var uplineId int
		if err := tx.Model(&User{}).Where("id = ?", inviterId).Pluck("inviter_id", &uplineId).Error; err != nil {
			return err
		}
		if uplineId != 0 && uplineId != inviterId && uplineId != topUp.UserId {
			rate2 := level2RateForAgentTx(tx, uplineId)
			if rate2 > 0 {
				l2 := int(math.Round(float64(creditedQuota) * rate2 / 100.0))
				if l2 > 0 {
					if err := tx.Model(&User{}).Where("id = ?", uplineId).Updates(map[string]any{
						"aff_quota":   gorm.Expr("aff_quota + ?", l2),
						"aff_history": gorm.Expr("aff_history + ?", l2),
					}).Error; err != nil {
						return err
					}
					if err := tx.Model(&AffRebateRecord{}).Where("id = ?", record.Id).Updates(map[string]any{
						"l2_inviter_id":   uplineId,
						"l2_rate_percent": rate2,
						"l2_rebate_quota": l2,
					}).Error; err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
