package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbeMCPChannel(t *testing.T) {
	dialect := os.Getenv("TEST_MCP_PROBE_DIALECT")
	if dialect == "" {
		dialect = "sqlite"
	}
	types := map[string]common.DatabaseType{"sqlite": common.DatabaseTypeSQLite, "mysql": common.DatabaseTypeMySQL, "postgres": common.DatabaseTypePostgreSQL}
	require.Contains(t, types, dialect)
	db, dsn := newAuditTestDatabase(t, dialect, os.Getenv("TEST_"+strings.ToUpper(dialect)+"_DSN"))
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	oldMaster, oldPath := common.IsMasterNode, common.SQLitePath
	oldDB, oldLogs := model.DB, model.LOG_DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	oldMemory, oldRedis, oldConsume := common.MemoryCacheEnabled, common.RedisEnabled, common.LogConsumeEnabled
	oldDisable, oldEnable, oldThreshold := common.AutomaticDisableChannelEnabled, common.AutomaticEnableChannelEnabled, common.ChannelDisableThreshold
	oldPrices := ratio_setting.ModelPrice2JSONString()
	monitor := operation_setting.GetMonitorSetting()
	oldMonitor := *monitor
	oldCodes := operation_setting.AutomaticDisableStatusCodeRanges
	t.Cleanup(func() {
		common.IsMasterNode, common.SQLitePath = oldMaster, oldPath
		model.DB, model.LOG_DB = oldDB, oldLogs
		common.SetDatabaseTypes(oldMain, oldLog)
		common.MemoryCacheEnabled, common.RedisEnabled, common.LogConsumeEnabled = oldMemory, oldRedis, oldConsume
		common.AutomaticDisableChannelEnabled, common.AutomaticEnableChannelEnabled, common.ChannelDisableThreshold = oldDisable, oldEnable, oldThreshold
		*monitor = oldMonitor
		operation_setting.AutomaticDisableStatusCodeRanges = oldCodes
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
	})
	common.IsMasterNode = false
	if dialect == "sqlite" {
		common.SQLitePath = dsn
		dsn = "local"
	}
	t.Setenv("SQL_DSN", dsn)
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitDB())
	db = model.DB
	model.LOG_DB = db
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, conn.Close()) })
	require.Equal(t, types[dialect], common.MainDatabaseType())
	common.MemoryCacheEnabled, common.RedisEnabled, common.LogConsumeEnabled = false, false, false
	common.ChannelDisableThreshold = 0
	t.Setenv("CHANNEL_TEST_FREQUENCY", "")
	monitor.ChannelTestMode = operation_setting.ChannelTestModeScheduledAll
	require.NoError(t, operation_setting.AutomaticDisableStatusCodesFromString("401"))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"mcp-test":0.01}`))
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}))
	query := "SELECT version()"
	if dialect == "sqlite" {
		query = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(query).Scan(&version).Error)
	t.Logf("%s %s", dialect, version)
	owner := model.User{Username: "probe-owner", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&owner).Error)
	service.InitHttpClient()
	_, err = ProbeMCPChannel(t.Context(), 999, owner.Id, false)
	require.Error(t, err)
	const enabled, auto, manual = common.ChannelStatusEnabled, common.ChannelStatusAutoDisabled, common.ChannelStatusManuallyDisabled
	for _, tc := range []struct {
		name                                                    string
		status, want                                            int
		failure, manualProbe, noDisable, noEnable, noBan, multi bool
		manualDuringTest, rotateKey, plainText                  bool
		skip                                                    string
	}{
		{name: "manual test only", status: enabled, want: enabled, failure: true, manualProbe: true},
		{name: "disable", status: enabled, want: auto, failure: true},
		{name: "plain text error", status: enabled, want: auto, failure: true, plainText: true},
		{name: "restore", status: auto, want: enabled},
		{name: "no restore while failing", status: auto, want: auto, failure: true},
		{name: "disable off", status: enabled, want: enabled, failure: true, noDisable: true},
		{name: "restore off", status: auto, want: auto, noEnable: true},
		{name: "auto ban off", status: enabled, want: enabled, failure: true, noBan: true},
		{name: "manual disable", status: manual, want: manual, skip: "manual_disabled"},
		{name: "manual probe respects manual disable", status: manual, want: manual, manualProbe: true, skip: "manual_disabled"},
		{name: "concurrent manual disable", status: auto, want: manual, manualDuringTest: true},
		{name: "concurrent key change", status: auto, want: auto, rotateKey: true},
		{name: "multi key", status: enabled, want: enabled, multi: true, skip: "multi_key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			common.AutomaticDisableChannelEnabled, common.AutomaticEnableChannelEnabled = !tc.noDisable, !tc.noEnable
			ban := 1
			if tc.noBan {
				ban = 0
			}
			ch := model.Channel{Name: "probe", Type: constant.ChannelTypeOpenAI, Models: "mcp-test", Key: "probe-key", Group: "default", AutoBan: &ban, Status: tc.status, ChannelInfo: model.ChannelInfo{IsMultiKey: tc.multi}}
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				assert.Equal(t, "/v1/chat/completions", r.URL.Path)
				assert.Equal(t, "Bearer probe-key", r.Header.Get("Authorization"))
				if tc.manualDuringTest {
					assert.True(t, model.UpdateChannelStatus(ch.Id, "", manual, "manual"))
				}
				if tc.rotateKey {
					assert.NoError(t, db.Model(&model.Channel{}).Where("id = ?", ch.Id).Update("key", "replacement").Error)
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.failure {
					w.WriteHeader(http.StatusUnauthorized)
					if tc.plainText {
						_, _ = w.Write([]byte("private-upstream-message"))
						return
					}
					_, _ = w.Write([]byte(`{"error":{"message":"probe-key","type":"auth"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"test","object":"chat.completion","model":"mcp-test","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
			}))
			defer upstream.Close()
			ch.BaseURL = &upstream.URL
			require.NoError(t, ch.Insert())
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err := ProbeMCPChannel(ctx, ch.Id, owner.Id, false)
			require.ErrorIs(t, err, context.Canceled)
			result, err := ProbeMCPChannel(t.Context(), ch.Id, owner.Id, !tc.manualProbe)
			require.NoError(t, err)
			assert.Equal(t, tc.skip != "", result.Skipped)
			assert.Equal(t, tc.skip, result.SkipReason)
			if result.Skipped {
				assert.Zero(t, calls.Load())
			} else {
				assert.EqualValues(t, 1, calls.Load())
				assert.Equal(t, !tc.failure, result.OK)
			}
			assert.Equal(t, tc.status, result.PreviousStatus)
			assert.Equal(t, tc.want, result.Status)
			payload, err := common.Marshal(result)
			require.NoError(t, err)
			assert.NotContains(t, string(payload), "probe-key")
			saved, err := model.GetChannelById(ch.Id, false)
			require.NoError(t, err)
			assert.Equal(t, tc.want, saved.Status)
			if tc.rotateKey || tc.manualDuringTest || tc.manualProbe || result.Skipped {
				assert.Zero(t, saved.TestTime)
			} else if result.OK {
				assert.Positive(t, saved.TestTime)
			}
			assert.NotContains(t, saved.OtherInfo, "probe-key")
			var ability model.Ability
			require.NoError(t, db.Where("channel_id = ?", ch.Id).First(&ability).Error)
			assert.Equal(t, tc.want == enabled, ability.Enabled)
		})
	}
}
