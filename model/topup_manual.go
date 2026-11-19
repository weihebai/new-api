package model

import (
	"fmt"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentMethodManual   = "manual"
	PaymentProviderManual = "manual"
)

// ManualTopUp 管理员线下收款后手工入账：创建充值单、加额度并走与在线充值一致的返利结算。
func ManualTopUp(userId int, amount float64, operatorId int, remark string, callerIp string) (*TopUp, int, error) {
	if userId <= 0 || amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, 0, ErrInvalidTopUpQuota
	}
	quota, err := common.WalletQuotaFromDecimalStrict(
		decimal.NewFromFloat(amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
	)
	if err != nil || quota <= 0 {
		return nil, 0, ErrInvalidTopUpQuota
	}
	now := common.GetTimestamp()
	topUp := &TopUp{
		UserId:          userId,
		Amount:          int64(math.Round(amount)),
		Money:           amount,
		TradeNo:         fmt.Sprintf("manual-%d-%d-%d", userId, operatorId, time.Now().UnixNano()),
		PaymentMethod:   PaymentMethodManual,
		PaymentProvider: PaymentProviderManual,
		CreateTime:      now,
		CompleteTime:    now,
		Status:          common.TopUpStatusSuccess,
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(topUp).Error; err != nil {
			return err
		}
		return creditTopUpQuotaWithRebate(tx, topUp, quota, map[string]any{
			"manual_operator_id": operatorId,
			"manual_remark":      remark,
		})
	})
	if err != nil {
		return nil, 0, err
	}
	syncCreditUserQuotaCache(userId, quota, common.LogText("manual topup by admin %d", operatorId))
	RecordTopupLog(userId,
		common.NewMessage("Manual top-up succeeded, amount added: {{quota}}, amount paid: {{amount}}", map[string]any{
			"quota":  logger.FormatQuota(quota),
			"amount": fmt.Sprintf("%f", amount),
		}),
		callerIp, PaymentMethodManual, PaymentProviderManual)
	return topUp, quota, nil
}
