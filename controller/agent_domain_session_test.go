package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAgentDomainSessionApprovalLifecycle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous })
	require.NoError(t, db.AutoMigrate(&model.AgentDomain{}, &model.AffRebateRate{}))
	require.NoError(t, db.Create(&model.AffRebateRate{UserId: 7, RatePercent: 10}).Error)
	site := model.AgentDomain{AgentUserId: 7, Domain: "old.example.com", Status: 1, SessionOriginApproved: true}
	require.NoError(t, db.Create(&site).Error)

	router := gin.New()
	router.POST("/domain", func(c *gin.Context) { c.Set("id", 7); SaveAgentDomain(c) })
	router.POST("/domain/:id/approval", AdminApproveAgentDomainSession)
	post := func(path, body string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code)
		return res.Body.String()
	}
	readSite := func() model.AgentDomain {
		t.Helper()
		var result model.AgentDomain
		require.NoError(t, db.First(&result, site.Id).Error)
		return result
	}

	require.Contains(t, post("/domain", `{"domain":"old.example.com","system_name":"Updated"}`), `"success":true`)
	require.True(t, readSite().SessionOriginApproved)
	require.Equal(t, "Updated", readSite().SystemName)
	require.Contains(t, post("/domain", `{"domain":"new.example.com"}`), `"success":true`)
	require.Equal(t, "new.example.com", readSite().Domain)
	require.False(t, readSite().SessionOriginApproved)
	require.Contains(t, post("/domain/"+strconv.Itoa(site.Id)+"/approval", `{"domain":"old.example.com"}`), `"success":false`)
	require.False(t, readSite().SessionOriginApproved)
}
