package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAgentBalances(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previous, fee, minQuota, redis := model.DB, common.AffWithdrawFeePercent, common.AffWithdrawMinQuota, common.RedisEnabled
	t.Cleanup(func() {
		model.DB, common.AffWithdrawFeePercent, common.AffWithdrawMinQuota, common.RedisEnabled = previous, fee, minQuota, redis
		require.NoError(t, sqlDB.Close())
	})
	model.DB, common.AffWithdrawFeePercent, common.AffWithdrawMinQuota, common.RedisEnabled = db, 2.5, 0, false
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AgentDomain{}, &model.AffRebateRate{}, &model.RebateWithdrawRequest{}, &model.TestQuotaGrant{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "agent", AffCode: "abc", AffQuota: 500}).Error)
	require.NoError(t, db.Create(&model.User{Id: 2, Username: "target", AffCode: "xyz", InviterId: 1}).Error)
	require.NoError(t, db.Create(&model.AffRebateRate{UserId: 1, RatePercent: 10}).Error)
	require.NoError(t, db.Create(&model.AgentDomain{Id: 1, AgentUserId: 1, Domain: "agent.example.com", TestQuotaBudget: 100}).Error)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("id", 1) })
	router.POST("/withdraw", SubmitRebateWithdraw)
	router.POST("/reject/:id", AdminRejectRebateWithdraw)
	router.POST("/pay/:id", AdminPayRebateWithdraw)
	router.POST("/list", AdminListRebateWithdraws)
	router.POST("/grant", GrantTestQuota)
	router.POST("/budget/:id", AdminSetAgentDomainBudget)
	post := func(path, body string) string {
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return res.Body.String()
	}
	pair := func(path, body string) {
		t.Helper()
		results := make(chan string, 2)
		for range 2 {
			go func() { results <- post(path, body) }()
		}
		responses := <-results + <-results
		require.Equal(t, 1, strings.Count(responses, `"success":true`), responses)
		require.Equal(t, 1, strings.Count(responses, `"success":false`), responses)
	}
	var user model.User
	pair("/withdraw", `{"amount_quota":100,"qr_image":"qr"}`)
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 400, user.AffQuota)
	common.AffWithdrawFeePercent = 20
	list := post("/list", `{}`)
	assert.Contains(t, list, `"fee_percent":2.5`)
	assert.Contains(t, list, `"payout_quota":98`)
	assert.Contains(t, list, `"fee_quota":2`)
	pair("/reject/1", `{}`)
	assert.Contains(t, post("/pay/1", `{}`), `"success":false`)
	assert.Contains(t, post("/withdraw", `{"amount_quota":100,"qr_image":"qr"}`), `"success":false`)
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 500, user.AffQuota)
	require.NoError(t, db.Create(&model.RebateWithdrawRequest{Id: 2, UserId: 1, Status: "pending", AmountQuota: 50, CreatedAt: time.Now().AddDate(0, 0, -1).Unix()}).Error)
	assert.Contains(t, post("/pay/2", `{}`), `"success":true`)
	assert.Contains(t, post("/reject/2", `{}`), `"success":false`)
	assert.Contains(t, post("/list", `{}`), `"payout_quota":null`)
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 500, user.AffQuota)
	require.NoError(t, db.Create(&model.RebateWithdrawRequest{Id: 3, UserId: 99, Status: "pending", AmountQuota: 50}).Error)
	assert.Contains(t, post("/reject/3", `{}`), `"success":false`)
	var missingUserRequest model.RebateWithdrawRequest
	require.NoError(t, db.First(&missingUserRequest, 3).Error)
	assert.Equal(t, "pending", missingUserRequest.Status)

	pair("/grant", `{"username":"target","quota":80}`)
	assert.Contains(t, post("/budget/1", `{"budget":70}`), `"success":false`)
	var domain model.AgentDomain
	require.NoError(t, db.First(&domain, 1).Error)
	assert.Equal(t, 80, domain.TestQuotaUsed)
	assert.Equal(t, 100, domain.TestQuotaBudget)
	var target model.User
	require.NoError(t, db.First(&target, 2).Error)
	assert.Equal(t, 80, target.Quota)
	require.NoError(t, db.Model(&target).Update("quota", common.MaxWalletQuota).Error)
	assert.Contains(t, post("/grant", `{"username":"target","quota":20}`), `"success":false`)
	require.NoError(t, db.First(&domain, 1).Error)
	assert.Equal(t, 80, domain.TestQuotaUsed)
	var count int64
	require.NoError(t, db.Model(&model.TestQuotaGrant{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}
