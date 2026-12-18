package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPrivateMCP(t *testing.T) {
	setupRelayRouterTestDB(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.UserAccessToken{}, &model.Channel{}, &model.Log{}, &model.AuditLog{}, &model.PerfMetric{}))
	owner := model.User{Id: 42, Username: "owner", Group: "default", Role: common.RoleRootUser, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Create(&model.User{Id: 43, Username: "other-root", AffCode: "other", Role: common.RoleRootUser, Status: common.UserStatusEnabled}).Error)
	now := common.GetTimestamp()
	const raw = "nap_private_test_token"
	token := model.UserAccessToken{UserId: 42, TokenHash: model.AccessTokenFingerprint(raw), ExpiresAt: now + 3600}
	require.NoError(t, token.SetScopes([]string{"ops:read", "channel:read", "log:read"}))
	require.NoError(t, db.Create(&token).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 7, Name: "primary", Key: "secret-value", ResponseTime: 321}).Error)
	require.NoError(t, db.Create(&model.Log{Type: model.LogTypeError, CreatedAt: now - 20, ChannelId: 7, ModelName: "sample", Content: "secret-value", Username: "secret-user"}).Error)
	require.NoError(t, db.Create(&model.PerfMetric{ModelName: "sample", BucketTs: now - 60, RequestCount: 11, SuccessCount: 9}).Error)
	day := time.Now().In(time.FixedZone("UTC+8", 8*3600)).AddDate(0, 0, -1)
	noon := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, day.Location())
	require.NoError(t, db.Create(&model.Log{Type: model.LogTypeConsume, CreatedAt: noon.Unix(), UserId: 42, Username: "secret-user"}).Error)
	t.Setenv("MCP_OWNER_ID", "42")
	t.Setenv("MCP_CHANNEL_IDS", "7,8")
	probeKey := strings.Repeat("c", 64)
	t.Setenv("MCP_PROBE_KEY_SHA256", model.AccessTokenFingerprint(probeKey))
	var suppliedKey string
	t.Setenv("MCP_TOKEN_SHA256", "")
	engine := gin.New()
	SetRouter(engine, WebAssets{})
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	post := func(auth, body, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://example.com/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", auth)
		if suppliedKey != "" {
			r.Header.Set("X-MCP-Probe-Key", suppliedKey)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	const auth = "Bearer " + raw
	assert.Equal(t, 404, post(auth, list, "").Code)
	t.Setenv("MCP_TOKEN_SHA256", token.TokenHash)
	engine = gin.New()
	SetRouter(engine, WebAssets{})
	for _, bad := range []string{"", raw, "Bearer legacy", "Bearer nap_other"} {
		assert.Equal(t, 401, post(bad, list, "").Code)
	}
	assert.Equal(t, 403, post(auth, list, "https://other.example").Code)
	w := post(auth, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, "2025-11-25", gjson.Get(w.Body.String(), "result.protocolVersion").String())
	w = post(auth, list, "")
	require.Equal(t, int64(5), gjson.Get(w.Body.String(), "result.tools.#").Int(), w.Body.String())
	const call = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"%s","arguments":{}}}`
	for _, tc := range []struct{ name, path, expected string }{
		{"channel_status", "channels.0.latency_ms", "321"},
		{"model_activity", "models.0.request_count", "11"},
		{"recent_errors", "errors.0.model_name", "sample"},
		{"user_activity", "activity.errors", "1"},
		{"daily_report", "activity.active_users", "1"},
		{"daily_report", "date", day.Format(time.DateOnly)},
	} {
		w = post(auth, fmt.Sprintf(call, tc.name), "")
		require.Equal(t, 200, w.Code)
		assert.Equal(t, tc.expected, gjson.Get(w.Body.String(), "result.structuredContent."+tc.path).String(), w.Body.String())
		assert.NotContains(t, w.Body.String(), "secret-")
	}
	assert.True(t, gjson.Get(post(auth, fmt.Sprintf(call, "delete_channel"), "").Body.String(), "error").Exists())
	probe := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"probe_channel","arguments":{"channel_id":9}}}`
	assert.True(t, gjson.Get(post(auth, probe, "").Body.String(), "error").Exists())
	suppliedKey = "bad"
	assert.Equal(t, 403, post(auth, probe, "").Code)
	suppliedKey = probeKey
	assert.Equal(t, 401, post("Bearer nap_other", probe, "").Code)
	assert.Equal(t, int64(6), gjson.Get(post(auth, list, "").Body.String(), "result.tools.#").Int())
	w = post(auth, probe, "")
	assert.True(t, gjson.Get(w.Body.String(), "result.isError").Bool())
	assert.Contains(t, w.Body.String(), "not allowed")
	service.InitHttpClient()
	oldPrices := ratio_setting.ModelPrice2JSONString()
	oldConsume := common.LogConsumeEnabled
	t.Cleanup(func() {
		common.LogConsumeEnabled = oldConsume
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
	})
	common.LogConsumeEnabled = false
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"mcp-test":0.01}`))
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "Bearer upstream-secret", r.Header.Get("Authorization"))
		assert.Empty(t, r.Header.Get("X-MCP-Probe-Key"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"test","object":"chat.completion","model":"mcp-test","choices":[{"index":0,"message":{"role":"assistant","content":"private-upstream-text"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	}))
	defer upstream.Close()
	require.NoError(t, db.Create(&model.Channel{Id: 8, Type: constant.ChannelTypeOpenAI, Name: "test", Group: "default", Models: "mcp-test", Key: "upstream-secret", BaseURL: &upstream.URL}).Error)
	allowed := strings.Replace(probe, `"channel_id":9`, `"channel_id":8`, 1)
	w = post(auth, allowed, "")
	assert.True(t, gjson.Get(w.Body.String(), "result.structuredContent.ok").Bool(), w.Body.String())
	assert.NotContains(t, w.Body.String(), "upstream-secret")
	assert.NotContains(t, w.Body.String(), "private-upstream-text")
	assert.Contains(t, post(auth, allowed, "").Body.String(), "recently probed")
	assert.EqualValues(t, 1, requests.Load())
	suppliedKey = ""
	invalid := strings.Replace(fmt.Sprintf(call, "recent_errors"), `"arguments":{}`, `"arguments":{"hours":0}`, 1)
	assert.True(t, gjson.Get(post(auth, invalid, "").Body.String(), "result.isError").Bool())
	var audit model.AuditLog
	require.NoError(t, db.Where("route = ?", "/mcp").Last(&audit).Error)
	assert.False(t, audit.Success)
	assert.Equal(t, token.TokenHash, audit.TokenRef)
	assert.Equal(t, "mcp.recent_errors", audit.Action)
	assert.NotContains(t, fmt.Sprint(audit), raw)
	r := httptest.NewRequest("POST", "http://example.com/mcp", strings.NewReader(list))
	r.Header.Set("Authorization", auth)
	r.Header.Set("X-Forwarded-Proto", "https")
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	assert.Equal(t, 403, w.Code)
	for _, tc := range []struct {
		column         string
		value, restore any
		status         int
	}{
		{"role", common.RoleAdminUser, common.RoleRootUser, 403}, {"status", common.UserStatusDisabled, common.UserStatusEnabled, 403},
	} {
		require.NoError(t, db.Model(&owner).Update(tc.column, tc.value).Error)
		assert.Equal(t, tc.status, post(auth, list, "").Code)
		require.NoError(t, db.Model(&owner).Update(tc.column, tc.restore).Error)
	}
	for _, tc := range []struct {
		column         string
		value, restore any
		status         int
	}{
		{"user_id", 43, 42, 403},
		{"scopes", `["ops:read"]`, token.Scopes, 403},
		{"scopes", `["ops:read","log:read","channel:read","user:write"]`, token.Scopes, 403},
		{"expires_at", now - 1, now + 3600, 401},
		{"expires_at", 0, now + 3600, 401},
	} {
		require.NoError(t, db.Model(&token).Update(tc.column, tc.value).Error)
		assert.Equal(t, tc.status, post(auth, fmt.Sprintf(call, "recent_errors"), "").Code)
		require.NoError(t, db.Model(&token).Update(tc.column, tc.restore).Error)
	}
	require.NoError(t, db.Delete(&token).Error)
	assert.Equal(t, 401, post(auth, list, "").Code)
}
