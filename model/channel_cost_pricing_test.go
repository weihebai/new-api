package model

import (
	"context"
	"math"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func upstreamCostPrice(v float64) *float64 { return &v }

func upstreamCostTestDB(t *testing.T, dialect string) *gorm.DB {
	t.Helper()
	var driver gorm.Dialector
	switch dialect {
	case "sqlite":
		driver = sqlite.Open(":memory:")
	case "mysql":
		dsn := os.Getenv("TEST_MYSQL_DSN")
		if dsn == "" {
			t.Skip("TEST_MYSQL_DSN is not configured; use a disposable database")
		}
		driver = mysql.Open(dsn)
	case "postgres":
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN is not configured; use a disposable database")
		}
		driver = postgres.Open(dsn)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB, oldLogDB, oldQuota := DB, LOG_DB, common.QuotaPerUnit
	DB, LOG_DB, common.QuotaPerUnit = db, db, 500000
	t.Cleanup(func() { DB, LOG_DB, common.QuotaPerUnit = oldDB, oldLogDB, oldQuota; assert.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&ChannelCostPricing{}, &ChannelCostRatio{}, &Log{}, &User{}))
	t.Cleanup(func() {
		assert.NoError(t, db.Migrator().DropTable(&ChannelCostPricing{}, &ChannelCostRatio{}, &Log{}, &User{}))
	})
	return db
}

func upstreamCostTokenPricing() ChannelCostPricing {
	return ChannelCostPricing{ModelName: "priced", BillingMode: "token", InputPrice: upstreamCostPrice(2), OutputPrice: upstreamCostPrice(8), CacheReadPrice: upstreamCostPrice(.2), CacheCreatePrice: upstreamCostPrice(3), CacheCreate1hPrice: upstreamCostPrice(6), CacheCreate12hPrice: upstreamCostPrice(10), GroupRatio: 2, Source: "manual", SourceURL: "https://upstream.test/pricing", UpstreamGroup: "upstream-group"}
}

func TestChannelCostPricingValidation(t *testing.T) {
	base := upstreamCostTokenPricing()
	base.ChannelId = 7
	require.NoError(t, ValidateChannelCostPricing(base))
	for _, tc := range []struct {
		name   string
		mutate func(*ChannelCostPricing)
	}{
		{"channel", func(r *ChannelCostPricing) { r.ChannelId = 0 }},
		{"model", func(r *ChannelCostPricing) { r.ModelName = " " }},
		{"mode", func(r *ChannelCostPricing) { r.BillingMode = "ratio" }},
		{"negative group", func(r *ChannelCostPricing) { r.GroupRatio = -1 }},
		{"nan group", func(r *ChannelCostPricing) { r.GroupRatio = math.NaN() }},
		{"infinite price", func(r *ChannelCostPricing) { r.InputPrice = upstreamCostPrice(math.Inf(1)) }},
		{"negative price", func(r *ChannelCostPricing) { r.CacheCreatePrice = upstreamCostPrice(-1) }},
		{"missing fixed", func(r *ChannelCostPricing) { r.BillingMode = "fixed" }},
		{"no token prices", func(r *ChannelCostPricing) {
			r.InputPrice = nil
			r.OutputPrice = nil
			r.CacheReadPrice = nil
			r.CacheCreatePrice = nil
			r.CacheCreate1hPrice = nil
			r.CacheCreate12hPrice = nil
		}},
		{"broken expression", func(r *ChannelCostPricing) { r.BillingMode = "tiered_expr"; r.Expression = "tier(" }},
	} {
		t.Run(tc.name, func(t *testing.T) { r := base; tc.mutate(&r); assert.Error(t, ValidateChannelCostPricing(r)) })
	}
	base.GroupRatio = 0
	base.InputPrice = upstreamCostPrice(0)
	require.NoError(t, ValidateChannelCostPricing(base))
	base.BillingMode = "fixed"
	base.FixedPrice = upstreamCostPrice(0)
	require.NoError(t, ValidateChannelCostPricing(base))
}

func TestChannelCostPricingPersistenceAtomicAndHistory(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := upstreamCostTestDB(t, dialect)
			legacy := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "historical", UpstreamInputCost: 123, UpstreamCompletionCost: 45, UpstreamCost: 168}
			require.NoError(t, createLog(legacy))
			for _, column := range []string{"UpstreamOtherCost", "UpstreamCostPricing", "UpstreamCostStatus"} {
				require.NoError(t, db.Migrator().DropColumn(&Log{}, column))
			}
			require.NoError(t, db.Migrator().DropTable(&ChannelCostPricing{}))
			for range 2 {
				require.NoError(t, db.AutoMigrate(&ChannelCostPricing{}, &Log{}))
			}
			var oldLog Log
			require.NoError(t, db.First(&oldLog, legacy.Id).Error)
			assert.Equal(t, 123, oldLog.UpstreamInputCost)
			assert.Equal(t, 45, oldLog.UpstreamCompletionCost)
			assert.Equal(t, 168, oldLog.UpstreamCost)
			assert.Empty(t, oldLog.UpstreamCostStatus)
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)
			row := upstreamCostTokenPricing()
			require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
			rows, err := GetChannelCostPricings(7)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, 7, rows[0].ChannelId)
			assert.Positive(t, rows[0].UpdatedAt)
			require.NoError(t, SetChannelCostRatio(7, "priced", .06, "manual"))
			log := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 1000, CompletionTokens: 100, Quota: 0}
			other := NewLogOther()
			other.MergePublic(map[string]any{"cache_tokens": 200, "cache_write_tokens": 100, "model_ratio": 999, "completion_ratio": 999, "group_ratio": 100})
			applyLogUpstreamCost(log, other)
			require.Equal(t, "recorded", log.UpstreamCostStatus)
			assert.Equal(t, 2540, log.UpstreamCost)
			require.NoError(t, createLog(log))
			frozen := log.UpstreamCostPricing
			row.InputPrice = upstreamCostPrice(99)
			invalid := row
			invalid.ModelName = "invalid"
			invalid.GroupRatio = -1
			require.Error(t, SaveChannelCostPricings(7, []ChannelCostPricing{row, invalid}))
			rows, err = GetChannelCostPricings(7)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, 2., *rows[0].InputPrice)
			row.OutputPrice = nil
			row.CacheReadPrice = upstreamCostPrice(0)
			require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
			rows, err = GetChannelCostPricings(7)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Nil(t, rows[0].OutputPrice)
			require.NotNil(t, rows[0].CacheReadPrice)
			assert.Zero(t, *rows[0].CacheReadPrice)
			for range 2 {
				require.NoError(t, db.AutoMigrate(&ChannelCostPricing{}, &Log{}))
			}
			var historic Log
			require.NoError(t, db.First(&historic, log.Id).Error)
			assert.Equal(t, 2540, historic.UpstreamCost)
			assert.Equal(t, frozen, historic.UpstreamCostPricing)
			var snapshot ChannelCostPricing
			require.NoError(t, common.UnmarshalJsonStr(frozen, &snapshot))
			assert.Equal(t, 2., *snapshot.InputPrice)
			assert.Equal(t, 2., snapshot.GroupRatio)
			assert.Equal(t, "upstream-group", snapshot.UpstreamGroup)
			assert.Error(t, db.Create(&ChannelCostPricing{ChannelId: 7, ModelName: "priced"}).Error, "composite key must remain unique")
			assert.Error(t, SaveChannelCostPricings(7, []ChannelCostPricing{{ChannelId: 8, ModelName: "cross-channel", BillingMode: "fixed", FixedPrice: upstreamCostPrice(0)}}))
			assert.Error(t, SaveChannelCostPricings(7, []ChannelCostPricing{row, row}))
		})
	}
}

func TestUpstreamCostTokenSemantics(t *testing.T) {
	upstreamCostTestDB(t, "sqlite")
	for _, tc := range []struct {
		name   string
		prompt int
		values map[string]any
		want   [5]int
	}{
		{"inclusive", 1000, map[string]any{"cache_tokens": 200, "cache_write_tokens": 100}, [5]int{1400, 800, 40, 300, 2540}},
		{"anthropic", 700, map[string]any{"usage_semantic": "anthropic", "cache_tokens": 200, "cache_write_tokens": 100}, [5]int{1400, 800, 40, 300, 2540}},
		{"reliable total", 700, map[string]any{"input_tokens_total": 1000., "cache_tokens": 200., "cache_write_tokens": 100.}, [5]int{1400, 800, 40, 300, 2540}},
		{"ttl splits", 1000, map[string]any{"cache_tokens": 200, "cache_write_tokens": 100, "cache_creation_tokens_1h": 30, "cache_creation_tokens_12h": 20}, [5]int{1400, 800, 40, 530, 2770}},
		{"overlapping upstream prefixes", 100, map[string]any{"cache_tokens": 200, "cache_write_tokens": 100}, [5]int{0, 800, 40, 300, 1140}},
		{"legacy cached tokens not cache writes", 1000, map[string]any{"cached_tokens": 900}, [5]int{2000, 800, 0, 0, 2800}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{upstreamCostTokenPricing()}))
			other := NewLogOther()
			other.MergePublic(tc.values)
			log := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: tc.prompt, CompletionTokens: 100}
			applyLogUpstreamCost(log, other)
			assert.Equal(t, "recorded", log.UpstreamCostStatus)
			assert.Equal(t, tc.want, [5]int{log.UpstreamInputCost, log.UpstreamCompletionCost, log.UpstreamCacheReadCost, log.UpstreamCacheCreateCost, log.UpstreamCost})
		})
	}
}

func TestUpstreamCostMappingMissingNilAndZero(t *testing.T) {
	upstreamCostTestDB(t, "sqlite")
	row := upstreamCostTokenPricing()
	require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
	log := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 100}
	applyLogUpstreamCost(log, nil)
	assert.Equal(t, "recorded", log.UpstreamCostStatus)
	assert.Equal(t, 200, log.UpstreamCost)
	other := NewLogOther()
	other.SetPublic("upstream_model_name", "priced")
	log = &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "retail-alias", PromptTokens: 100}
	applyLogUpstreamCost(log, other)
	assert.Equal(t, "recorded", log.UpstreamCostStatus)
	assert.Equal(t, 200, log.UpstreamCost)
	other.SetPublic("upstream_model_name", "unpriced")
	log = &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 100}
	applyLogUpstreamCost(log, other)
	assert.Equal(t, "missing_pricing", log.UpstreamCostStatus)
	assert.Zero(t, log.UpstreamCost)
	row.OutputPrice = nil
	row.InputPrice = upstreamCostPrice(0)
	require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
	log = &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 100}
	applyLogUpstreamCost(log, nil)
	assert.Equal(t, "recorded", log.UpstreamCostStatus)
	assert.Zero(t, log.UpstreamCost)
	log.CompletionTokens = 1
	applyLogUpstreamCost(log, nil)
	assert.Equal(t, "missing_pricing", log.UpstreamCostStatus)
	row = upstreamCostTokenPricing()
	row.GroupRatio = 0
	require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
	log = &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 100}
	applyLogUpstreamCost(log, nil)
	assert.Equal(t, "recorded", log.UpstreamCostStatus)
	assert.Zero(t, log.UpstreamCost)
	historic := &Log{UpstreamCost: 123}
	assert.Empty(t, historic.UpstreamCostStatus)
	assert.Equal(t, 123, historic.UpstreamCost)
	require.NoError(t, DB.Migrator().DropTable(&ChannelCostPricing{}))
	log = &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced"}
	applyLogUpstreamCost(log, nil)
	assert.Equal(t, "error", log.UpstreamCostStatus)
}

func TestUpstreamCostExpressions(t *testing.T) {
	upstreamCostTestDB(t, "sqlite")
	for _, tc := range []struct {
		name, expr, status string
		want               [6]int
	}{
		{"same len tier", `len <= 900 ? tier("short", p * 1 + c * 2 + cr * .1 + cc * 1) : tier("long", p * 4 + c * 12 + cr * .4 + cc * 6)`, "recorded", [6]int{2800, 1200, 80, 600, 0, 4680}},
		{"unpriced cache merges into p", `tier("base",p*2+c*8)`, "recorded", [6]int{1400, 800, 400, 200, 0, 2800}},
		{"fixed trace", `len <= 1000 ? tier("fixed",fixed(.01)) : tier("token",p*2)`, "recorded", [6]int{0, 0, 0, 0, 10000, 10000}},
		{"request", `param("fast") == true ? tier("fast",p*6) : tier("base",p*2)`, "unsupported", [6]int{}},
		{"clock", `hour("UTC") < 10 ? tier("early",p*1) : tier("base",p*2)`, "unsupported", [6]int{}},
		{"unreachable clock", `false ? hour("UTC") : p*2`, "unsupported", [6]int{}},
		{"media", `tier("image",img*2+p*1)`, "unsupported", [6]int{}},
		{"nonlinear", `tier("bad",p*c)`, "unsupported", [6]int{}},
		{"token condition", `p < 900 ? tier("small",p*1) : tier("large",p*2)`, "unsupported", [6]int{}},
		{"offset", `tier("bad",p*2+100)`, "unsupported", [6]int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := upstreamCostTokenPricing()
			row.BillingMode = "tiered_expr"
			row.Expression = tc.expr
			require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
			other := NewLogOther()
			other.MergePublic(map[string]any{"cache_tokens": 200, "cache_write_tokens": 100, "model_ratio": 999, "group_ratio": 999})
			log := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 1000, CompletionTokens: 100}
			applyLogUpstreamCost(log, other)
			assert.Equal(t, tc.status, log.UpstreamCostStatus)
			assert.Equal(t, tc.want, [6]int{log.UpstreamInputCost, log.UpstreamCompletionCost, log.UpstreamCacheReadCost, log.UpstreamCacheCreateCost, log.UpstreamOtherCost, log.UpstreamCost})
			assert.NotEmpty(t, log.UpstreamCostPricing)
		})
	}
}

func TestUpstreamCostExpressionCacheNormalization(t *testing.T) {
	upstreamCostTestDB(t, "sqlite")
	for _, tc := range []struct {
		name, expression string
		prompt           int
		values           map[string]any
		total            int
	}{
		{"anthropic", `tier("base",p*2+c*8+cr*.2+cc*3)`, 700, map[string]any{"usage_semantic": "anthropic", "cache_tokens": 200, "cache_write_tokens": 100}, 2540},
		{"ttl prices", `tier("base",p*2+c*8+cr*.2+cc*3+cc1h*6+cc12h*10)`, 1000, map[string]any{"cache_tokens": 200, "cache_write_tokens": 100, "cache_creation_tokens_1h": 30, "cache_creation_tokens_12h": 20}, 2770},
		{"ttl merged", `tier("base",p*2+c*8+cr*.2+cc*3)`, 1000, map[string]any{"cache_tokens": 200, "cache_write_tokens": 100, "cache_creation_tokens_1h": 30, "cache_creation_tokens_12h": 20}, 2654},
		{"ttl input fallback", `tier("base",p*2+c*8+cr*.2)`, 1000, map[string]any{"cache_tokens": 200, "cache_write_tokens": 100, "cache_creation_tokens_1h": 30, "cache_creation_tokens_12h": 20}, 2516},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := upstreamCostTokenPricing()
			row.BillingMode = "tiered_expr"
			row.Expression = tc.expression
			require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
			other := NewLogOther()
			other.MergePublic(tc.values)
			log := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: tc.prompt, CompletionTokens: 100}
			applyLogUpstreamCost(log, other)
			assert.Equal(t, "recorded", log.UpstreamCostStatus)
			assert.Equal(t, tc.total, log.UpstreamCost)
			assert.Equal(t, log.UpstreamCost, log.UpstreamInputCost+log.UpstreamCompletionCost+log.UpstreamCacheReadCost+log.UpstreamCacheCreateCost)
		})
	}
}

func TestUpstreamCostOverlappingCacheExpression(t *testing.T) {
	upstreamCostTestDB(t, "sqlite")
	row := upstreamCostTokenPricing()
	row.BillingMode = "tiered_expr"
	row.Expression = `tier("base",p*2+c*8)`
	require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
	other := NewLogOther()
	other.MergePublic(map[string]any{"cache_tokens": 200, "cache_write_tokens": 100})
	log := &Log{Type: LogTypeConsume, ChannelId: 7, ModelName: "priced", PromptTokens: 100, CompletionTokens: 100}
	applyLogUpstreamCost(log, other)
	assert.Equal(t, "unsupported", log.UpstreamCostStatus, "overlapping merged token categories cannot produce an accurate split")
	assert.Zero(t, log.UpstreamCost)
}

func TestUpstreamCostRecordersAndVisibility(t *testing.T) {
	db := upstreamCostTestDB(t, "sqlite")
	row := ChannelCostPricing{ModelName: "fixed", BillingMode: "fixed", FixedPrice: upstreamCostPrice(.01), GroupRatio: 2, Source: "manual"}
	require.NoError(t, SaveChannelCostPricings(7, []ChannelCostPricing{row}))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("username", "cost-user")
	RecordConsumeLog(c, 17, RecordConsumeLogParams{ChannelId: 7, ModelName: "fixed", Quota: 0, TokenId: 3})
	RecordTaskBillingLog(RecordTaskBillingLogParams{UserId: 17, LogType: LogTypeConsume, ChannelId: 7, ModelName: "fixed", Quota: 0})
	RecordTaskBillingLog(RecordTaskBillingLogParams{UserId: 17, LogType: LogTypeRefund, ChannelId: 7, ModelName: "fixed", Quota: 100})
	var logs []*Log
	require.NoError(t, db.Order("id").Find(&logs).Error)
	require.Len(t, logs, 3)
	assert.Equal(t, "recorded", logs[0].UpstreamCostStatus)
	assert.Equal(t, 10000, logs[0].UpstreamOtherCost)
	assert.Equal(t, 10000, logs[0].UpstreamCost)
	assert.Zero(t, logs[0].Quota)
	assert.Equal(t, "unsupported", logs[1].UpstreamCostStatus)
	assert.Zero(t, logs[1].UpstreamCost)
	assert.NotEmpty(t, logs[1].UpstreamCostPricing)
	assert.Empty(t, logs[2].UpstreamCostStatus)
	assert.Zero(t, logs[2].UpstreamCost)
	adminJSON, err := common.Marshal(logs[0])
	require.NoError(t, err)
	assert.Contains(t, string(adminJSON), "upstream_cost_pricing")
	userLogs, err := GetLogByTokenId(3)
	require.NoError(t, err)
	require.Len(t, userLogs, 1)
	projected, err := common.Marshal(userLogs[0])
	require.NoError(t, err)
	assert.NotContains(t, string(projected), "upstream_cost")
	assert.NotContains(t, string(projected), "upstream_input_cost")
	count := 0
	require.NoError(t, StreamUserLogs(context.Background(), 17, LogFilter{}, func(log *Log) error {
		count++
		data, err := common.Marshal(log)
		if err != nil {
			return err
		}
		assert.NotContains(t, string(data), "upstream_cost")
		assert.NotContains(t, string(data), "upstream_input_cost")
		return nil
	}))
	assert.Equal(t, 3, count)
}

func TestUpstreamCostHiddenFromUserLogs(t *testing.T) {
	logs := []*Log{{UpstreamInputCost: 71, UpstreamCompletionCost: 19, UpstreamCacheReadCost: 5, UpstreamCacheCreateCost: 9, UpstreamOtherCost: 11, UpstreamCost: 115, UpstreamCostStatus: "recorded", UpstreamCostPricing: "secret"}}
	formatUserLogs(logs, 0)
	data, err := common.Marshal(logs[0])
	require.NoError(t, err)
	var projected map[string]any
	require.NoError(t, common.Unmarshal(data, &projected))
	for _, key := range []string{"upstream_input_cost", "upstream_completion_cost", "upstream_cache_read_cost", "upstream_cache_create_cost", "upstream_other_cost", "upstream_cost", "upstream_cost_status", "upstream_cost_pricing"} {
		assert.NotContains(t, projected, key)
	}
	assert.Zero(t, logs[0].UpstreamCost)
	assert.Empty(t, logs[0].UpstreamCostPricing)
}
