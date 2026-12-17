package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTopUpRebate(t *testing.T, quota int) User {
	t.Helper()
	truncateTables(t)
	setting := operation_setting.GetPaymentSetting()
	oldSetting := *setting
	oldUnit, oldCap := common.QuotaPerUnit, common.AffRebatePerInviteeCap
	oldShare, oldSecond := common.AffInviteeRebateEnabled, common.AffSecondLevelEnabled
	t.Cleanup(func() {
		*setting = oldSetting
		common.QuotaPerUnit, common.AffRebatePerInviteeCap = oldUnit, oldCap
		common.AffInviteeRebateEnabled, common.AffSecondLevelEnabled = oldShare, oldSecond
	})
	setting.ComplianceConfirmed = true
	setting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	common.QuotaPerUnit, common.AffRebatePerInviteeCap = 100, 0
	common.AffInviteeRebateEnabled, common.AffSecondLevelEnabled = true, false
	require.NoError(t, DB.AutoMigrate(&AffRebateRate{}, &AffRebateRecord{}))
	t.Cleanup(func() {
		assert.NoError(t, DB.Migrator().DropTable(&AffRebateRecord{}, &AffRebateRate{}))
	})
	inviter := insertUserForPaymentGuardTest(t, 551, 0)
	user := User{Id: 552, Username: "invitee", InviterId: inviter.Id, AffCode: "newuser", Quota: quota}
	require.NoError(t, DB.Create(&user).Error)
	require.NoError(t, DB.Create(&AffRebateRate{UserId: inviter.Id, RatePercent: 10, ShareToInviteePercent: 50}).Error)
	return user
}

func TestTopUpRebate(t *testing.T) {
	t.Run("manual credit", func(t *testing.T) {
		user := setupTopUpRebate(t, 0)
		order, quota, err := ManualTopUp(user.Id, 2, 11, "cash", "127.0.0.1")
		require.NoError(t, err)
		assert.Equal(t, 200, quota)
		assert.Equal(t, common.TopUpStatusSuccess, getTopUpStatusForPaymentGuardTest(t, order.TradeNo))
		assert.Equal(t, 210, getUserQuotaForPaymentGuardTest(t, user.Id))
	})
	t.Run("shared cap and cache", func(t *testing.T) {
		user := setupTopUpRebate(t, 0)
		common.AffRebatePerInviteeCap = 30
		useUserCacheMiniRedis(t)
		require.NoError(t, populateUserCache(user))
		for _, trade := range []string{"first", "second", "third"} {
			createEpayTestOrder(t, user.Id, trade, PaymentProviderEpay, common.TopUpStatusPending)
			_, err := RechargeEpay(trade, "alipay", "127.0.0.1")
			require.NoError(t, err)
		}
		var inviter User
		require.NoError(t, DB.First(&inviter, user.InviterId).Error)
		assert.Equal(t, 15, inviter.AffQuota)
		assert.Equal(t, 615, getUserQuotaForPaymentGuardTest(t, user.Id))
		cached, err := cacheGetUserBase(user.Id)
		require.NoError(t, err)
		assert.Equal(t, 615, cached.Quota)
	})
	for _, tc := range []struct {
		name  string
		quota int
		drop  any
	}{
		{"rebate write failure", 0, &AffRebateRecord{}},
		{"rate read failure", 0, &AffRebateRate{}},
		{"wallet ceiling", common.MaxWalletQuota - 200, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := setupTopUpRebate(t, tc.quota)
			if tc.drop != nil {
				require.NoError(t, DB.Migrator().DropTable(tc.drop))
			}
			createEpayTestOrder(t, user.Id, "rollback", PaymentProviderEpay, common.TopUpStatusPending)
			_, err := RechargeEpay("rollback", "alipay", "127.0.0.1")
			require.Error(t, err)
			assert.Equal(t, common.TopUpStatusPending, getTopUpStatusForPaymentGuardTest(t, "rollback"))
			assert.Equal(t, tc.quota, getUserQuotaForPaymentGuardTest(t, user.Id))
		})
	}
}
