package model

import (
	"context"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestGetMCPActivity(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector = sqlite.Open(":memory:")
			versionSQL := "SELECT version()"
			switch dialect {
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			case "sqlite":
				versionSQL = "SELECT sqlite_version()"
			}
			previousDB, previousLog := DB, LOG_DB
			t.Cleanup(func() { DB, LOG_DB = previousDB, previousLog })
			for _, table := range []any{&User{}, &Log{}} {
				db, err := gorm.Open(driver, &gorm.Config{})
				require.NoError(t, err)
				sqlDB, err := db.DB()
				require.NoError(t, err)
				sqlDB.SetMaxOpenConns(1)
				t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
				require.NoError(t, db.Migrator().CreateTable(table))
				t.Cleanup(func() { assert.NoError(t, db.Migrator().DropTable(table)) })
				if _, ok := table.(*User); ok {
					DB = db
				} else {
					LOG_DB = db
				}
			}
			var version string
			require.NoError(t, DB.Raw(versionSQL).Scan(&version).Error)
			t.Logf("database: %s", version)
			require.NoError(t, DB.Migrator().CreateTable(&Channel{}))
			t.Cleanup(func() { assert.NoError(t, DB.Migrator().DropTable(&Channel{})) })
			counts, err := GetMCPChannelCounts(t.Context())
			require.NoError(t, err)
			assert.Equal(t, map[int]int64{}, counts)
			require.NoError(t, DB.Create(&[]Channel{
				{Status: common.ChannelStatusEnabled}, {Status: common.ChannelStatusEnabled},
				{Status: common.ChannelStatusAutoDisabled}, {Status: common.ChannelStatusManuallyDisabled},
			}).Error)
			counts, err = GetMCPChannelCounts(t.Context())
			require.NoError(t, err)
			assert.Equal(t, map[int]int64{1: 2, 2: 1, 3: 1}, counts)
			users := []User{
				{Username: "before", AffCode: "a", CreatedAt: 99},
				{Username: "start", AffCode: "b", CreatedAt: 100},
				{Username: "deleted", AffCode: "c", CreatedAt: 199},
				{Username: "end", AffCode: "d", CreatedAt: 200},
			}
			require.NoError(t, DB.Create(&users).Error)
			require.NoError(t, DB.Delete(&users[2]).Error)
			require.NoError(t, LOG_DB.Create(&[]Log{
				{CreatedAt: 99, Type: LogTypeConsume, UserId: 9},
				{CreatedAt: 100, Type: LogTypeConsume, UserId: 1},
				{CreatedAt: 101, Type: LogTypeConsume, UserId: 1},
				{CreatedAt: 102, Type: LogTypeConsume, UserId: 2, TokenId: 7, TokenName: "Model test"},
				{CreatedAt: 103, Type: LogTypeConsume, UserId: 3, TokenName: "Model test"},
				{CreatedAt: 104, Type: LogTypeConsume, UserId: 0},
				{CreatedAt: 105, Type: LogTypeRefund, UserId: 4},
				{CreatedAt: 199, Type: LogTypeError, UserId: 5},
				{CreatedAt: 200, Type: LogTypeError, UserId: 6},
			}).Error)
			got, err := GetMCPActivity(t.Context(), 100, 200)
			require.NoError(t, err)
			data, err := common.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, `{"new_users":2,"active_users":2,"requests":4,"errors":1}`, string(data))
			empty, err := GetMCPActivity(t.Context(), 201, 300)
			require.NoError(t, err)
			assert.Equal(t, MCPActivity{}, empty)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err = GetMCPActivity(ctx, 100, 200)
			assert.ErrorIs(t, err, context.Canceled)
			_, err = GetMCPChannelCounts(ctx)
			assert.ErrorIs(t, err, context.Canceled)
		})
	}
}
