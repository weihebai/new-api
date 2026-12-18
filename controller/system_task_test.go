package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMCPInspectionAuthorization(t *testing.T) {
	t.Setenv("CHANNEL_TEST_FREQUENCY", "")
	t.Setenv("MCP_AUTO_MANAGE", "false")
	previousDB := model.DB
	initModelListColumnNames(t)
	model.DB = previousDB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	old := model.DB
	model.DB = db
	monitor := operation_setting.GetMonitorSetting()
	oldAuto := monitor.AutoTestChannelEnabled
	t.Cleanup(func() { model.DB = old; monitor.AutoTestChannelEnabled = oldAuto; require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserAccessToken{}))
	require.NoError(t, db.Create(&model.User{Id: 42, Username: "owner", Group: "default", Role: common.RoleRootUser, Status: common.UserStatusEnabled}).Error)
	token := model.UserAccessToken{UserId: 42, TokenHash: model.AccessTokenFingerprint("nap_test"), ExpiresAt: common.GetTimestamp() + 3600}
	require.NoError(t, token.SetScopes([]string{"log:read", "ops:read", "channel:read"}))
	require.NoError(t, db.Create(&token).Error)
	t.Setenv("MCP_OWNER_ID", "42")
	t.Setenv("MCP_TOKEN_SHA256", token.TokenHash)
	t.Setenv("MCP_CHANNEL_IDS", "7,9")
	t.Setenv("MCP_INSPECTION_MINUTES", "10")
	monitor.AutoTestChannelEnabled = false
	h := mcpInspectionHandler{cfg: service.PrivateMCPConfig()}
	require.True(t, h.Enabled())
	assert.Equal(t, 10*time.Minute, h.Interval())
	assert.NotEqual(t, model.SystemTaskTypeChannelTest, h.Type())
	monitor.AutoTestChannelEnabled = true
	assert.False(t, h.Enabled())
	monitor.AutoTestChannelEnabled = false
	t.Setenv("MCP_CHANNEL_IDS", "7,invalid")
	assert.False(t, mcpInspectionHandler{cfg: service.PrivateMCPConfig()}.Enabled())
	require.NoError(t, i18n.Init())
	oldLogs, oldRedis := model.LOG_DB, common.RedisEnabled
	oldLimit := constant.NotifyLimitCount
	t.Cleanup(func() { constant.NotifyLimitCount = oldLimit })
	constant.NotifyLimitCount = 2
	fetch := system_setting.GetFetchSetting()
	protected := fetch.EnableSSRFProtection
	t.Cleanup(func() { model.LOG_DB = oldLogs; common.RedisEnabled = oldRedis; fetch.EnableSSRFProtection = protected })
	model.LOG_DB = db
	common.RedisEnabled = false
	fetch.EnableSSRFProtection = false
	service.InitHttpClient()
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Log{}, &model.SystemTask{}, &model.SystemTaskLock{}))
	delivered := make(chan service.WebhookPayload, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var notification service.WebhookPayload
		assert.NoError(t, common.DecodeJson(r.Body, &notification))
		delivered <- notification
	}))
	defer server.Close()
	settings, err := common.Marshal(map[string]string{"language": "zh-CN", "notify_type": "webhook", "webhook_url": server.URL})
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 42).Update("setting", string(settings)).Error)
	t.Setenv("MCP_DAILY_REPORT", "true")
	daily := mcpDailyHandler{cfg: service.PrivateMCPConfig()}
	task, err := model.CreateSystemTask(daily.Type(), nil, nil)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, task.Type, "report-test", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	daily.Run(t.Context(), claimed, "report-test")
	stored, err := model.GetLatestSystemTask(daily.Type())
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, stored.Status, stored.Error)
	assert.NotContains(t, stored.Result, "新增用户")
	require.Len(t, delivered, 1)
	message := <-delivered
	assert.Contains(t, message.Title, "运营巡检日报")
	assert.Contains(t, message.Content, "消费用户 0 人")
	assert.False(t, daily.Enabled())
	t.Run("scheduled inspection records upstream and missing channel failures", func(t *testing.T) {
		require.NoError(t, db.AutoMigrate(&model.AuditLog{}))
		oldPrices := ratio_setting.ModelPrice2JSONString()
		t.Cleanup(func() {
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
			clear(mcpProbes.last)
		})
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"mcp-test":0.01}`))
		called := make(chan struct{}, 1)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called <- struct{}{}
			http.Error(w, "private-response", http.StatusUnauthorized)
		}))
		defer upstream.Close()
		require.NoError(t, db.Create(&model.Channel{Id: 7, Type: constant.ChannelTypeOpenAI, Name: "test", Group: "default", Models: "mcp-test", Key: "private-key", BaseURL: &upstream.URL, Status: common.ChannelStatusEnabled}).Error)
		task, err := model.CreateSystemTask(h.Type(), nil, nil)
		require.NoError(t, err)
		claimed, ok, err := model.ClaimSystemTask(task.ID, task.Type, "inspection-test", common.GetTimestamp()+60)
		require.NoError(t, err)
		require.True(t, ok)
		h.Run(t.Context(), claimed, "inspection-test")
		require.Len(t, called, 1)
		stored, err := model.GetLatestSystemTask(h.Type())
		require.NoError(t, err)
		assert.Equal(t, model.SystemTaskStatusFailed, stored.Status)
		assert.NotContains(t, stored.Result, "private-")
		var entries []model.AuditLog
		require.NoError(t, db.Where("action = ?", "mcp.inspection").Find(&entries).Error)
		require.Len(t, entries, 2)
		for _, entry := range entries {
			assert.False(t, entry.Success)
			assert.Equal(t, 42, entry.UserId)
		}
	})
	require.NoError(t, db.Delete(&token).Error)
	require.Error(t, daily.send(t.Context(), time.Now()))
	assert.Empty(t, delivered)
	assert.False(t, h.Enabled())
	_, err = h.runInspection(context.Background())
	require.Error(t, err)
}

func TestMCPDailyBoundary(t *testing.T) {
	now := time.Date(2026, 12, 31, 17, 30, 0, 0, time.UTC)
	start, end := mcpReportWindow(now)
	assert.Equal(t, "2026-12-31", start.Format(time.DateOnly))
	assert.Equal(t, "2026-12-30T16:00:00Z", start.UTC().Format(time.RFC3339))
	assert.Equal(t, "2026-12-31T16:00:00Z", end.UTC().Format(time.RFC3339))
	assert.False(t, mcpReportDue(now, 0))
	assert.True(t, mcpReportDue(end.Add(9*time.Hour), end.Unix()-1))
	assert.False(t, mcpReportDue(end.Add(10*time.Hour), end.Add(9*time.Hour).Unix()))
}

func TestSystemTaskListFiltersAndPaginationResponse(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	previousDB := model.DB
	model.DB = db
	t.Cleanup(func() {
		model.DB = previousDB
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.SystemTask{}))
	require.NoError(t, db.Create(&[]model.SystemTask{
		{TaskID: "older", Type: model.SystemTaskTypeModelUpdate, Status: model.SystemTaskStatusFailed},
		{TaskID: "newer", Type: model.SystemTaskTypeModelUpdate, Status: model.SystemTaskStatusFailed},
		{TaskID: "other-status", Type: model.SystemTaskTypeModelUpdate, Status: model.SystemTaskStatusSucceeded},
		{TaskID: "other-type", Type: model.SystemTaskTypeChannelTest, Status: model.SystemTaskStatusFailed},
	}).Error)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/system-task/list?scope=history&type=model_update&status=failed&offset=1&limit=1", nil)
	ListSystemTasks(c)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool                       `json:"success"`
		Total   int64                      `json:"total"`
		Data    []model.SystemTaskResponse `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.EqualValues(t, 2, response.Total)
	require.Len(t, response.Data, 1)
	assert.Equal(t, "older", response.Data[0].TaskID)
}

func TestSystemTaskInvalidFiltersAreRejected(t *testing.T) {
	for _, tc := range []struct {
		query   string
		handler gin.HandlerFunc
	}{
		{"?scope=invalid", ListSystemTasks},
		{"?status=unknown", ListSystemTasks},
		{"?offset=-1", ListSystemTasks},
		{"?limit=invalid", ListSystemTasks},
		{"?status=unknown", DeleteSystemTaskHistory},
		{"?scope=invalid", DeleteSystemTaskHistory},
	} {
		t.Run(tc.query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/"+tc.query, nil)
			tc.handler(c)
			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.JSONEq(t, `{"success":false,"message":"invalid system task filters"}`, recorder.Body.String())
		})
	}
}
