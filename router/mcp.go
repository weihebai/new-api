package router

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func setPrivateMCPRouter(router *gin.Engine) {
	cfg := service.PrivateMCPConfig()
	if cfg.Owner == 0 {
		router.Any("/mcp", func(c *gin.Context) { c.AbortWithStatus(http.StatusNotFound) })
		return
	}
	readonly := mcpHTTPHandler(service.MCPConfig{})
	var probe http.Handler
	if cfg.ProbeFingerprint != "" {
		probe = mcpHTTPHandler(cfg)
	}
	group := router.Group("/mcp", middleware.GlobalAPIRateLimit(), middleware.PrivateMCPAuth(cfg, os.Getenv("MCP_TRUSTED_PROXY_IP")))
	group.Any("", func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Header("Allow", "POST")
			c.AbortWithStatus(http.StatusMethodNotAllowed)
			return
		}
		if probe != nil && c.GetBool("mcp_probe") {
			probe.ServeHTTP(c.Writer, c.Request)
			return
		}
		readonly.ServeHTTP(c.Writer, c.Request)
	})
}

func mcpHTTPHandler(cfg service.MCPConfig) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "new-api", Version: common.Version}, nil)
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(server, &mcp.Tool{Name: "channel_status", Description: "List stored channel status (1 enabled, 2 manually disabled, 3 automatically disabled), last test latency and balance. Zero timestamps mean unknown. No live probes.", Annotations: readonly}, mcpChannelStatus)
	mcp.AddTool(server, &mcp.Tool{Name: "model_activity", Description: "Recorded model performance buckets over the last 1–168 hours (default 24), busiest 100 models first. Empty results may mean metrics are disabled.", Annotations: readonly}, mcpModelActivity)
	mcp.AddTool(server, &mcp.Tool{Name: "recent_errors", Description: "Error log count and latest 50 error timestamps, models and channel IDs over the last 1–168 hours (default 24).", Annotations: readonly}, mcpRecentErrors)
	mcp.AddTool(server, &mcp.Tool{Name: "user_activity", Description: "Registrations, distinct consuming users, consumption and error log counts over 1–168 hours (default 24). Depends on log retention.", Annotations: readonly}, mcpUserActivity)
	mcp.AddTool(server, &mcp.Tool{Name: "daily_report", Description: "Yesterday's user and request totals (UTC+8) and current channel status counts. Does not send a notification.", Annotations: readonly}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		report, err := controller.MCPDailyReport(ctx, time.Now())
		return nil, report, err
	})
	if cfg.ProbeFingerprint != "" {
		mcp.AddTool(server, &mcp.Tool{Name: "probe_channel", Description: "Run one live upstream test on an allowed channel. May incur provider costs. Does not enable or disable channels."}, func(ctx context.Context, _ *mcp.CallToolRequest, in struct {
			ChannelID int `json:"channel_id"`
		}) (*mcp.CallToolResult, any, error) {
			result, err := controller.RunMCPProbe(ctx, cfg, in.ChannelID, false)
			return nil, result, err
		})
	}
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 64 << 10, PropagateRequestCancellation: true})
}

func mcpUserActivity(ctx context.Context, _ *mcp.CallToolRequest, in mcpWindow) (*mcp.CallToolResult, any, error) {
	start, end, err := in.bounds()
	if err != nil {
		return nil, nil, err
	}
	activity, err := model.GetMCPActivity(ctx, start, end)
	if err != nil {
		return nil, nil, errors.New("activity query failed")
	}
	return nil, gin.H{"start": start, "end_exclusive": end, "activity": activity}, nil
}

type mcpWindow struct {
	Hours *int `json:"hours,omitempty"`
}

func (w mcpWindow) bounds() (int64, int64, error) {
	hours := 24
	if w.Hours != nil {
		hours = *w.Hours
	}
	if hours < 1 || hours > 168 {
		return 0, 0, errors.New("hours must be between 1 and 168")
	}
	end := common.GetTimestamp()
	return end - int64(hours)*3600, end, nil
}

func mcpChannelStatus(_ context.Context, _ *mcp.CallToolRequest, in struct {
	Offset int `json:"offset,omitempty"`
}) (*mcp.CallToolResult, any, error) {
	if in.Offset < 0 || in.Offset > 1000000 {
		return nil, nil, errors.New("offset must be between 0 and 1000000")
	}
	channels, err := model.GetAllChannels(in.Offset, 101, false, true)
	if err != nil {
		return nil, nil, errors.New("channel query failed")
	}
	limit := min(len(channels), 100)
	rows := make([]gin.H, 0, limit)
	for _, ch := range channels[:limit] {
		rows = append(rows, gin.H{"id": ch.Id, "name": ch.Name, "status": ch.Status, "last_test_at": ch.TestTime, "latency_ms": ch.ResponseTime, "balance_usd": ch.Balance, "balance_updated_at": ch.BalanceUpdatedTime})
	}
	return nil, gin.H{"channels": rows, "has_more": len(channels) > 100}, nil
}

func mcpModelActivity(_ context.Context, _ *mcp.CallToolRequest, in mcpWindow) (*mcp.CallToolResult, any, error) {
	start, end, err := in.bounds()
	if err != nil {
		return nil, nil, err
	}
	rows, err := model.GetPerfMetricsSummaryAll(start, end, nil)
	if err != nil {
		return nil, nil, errors.New("metrics query failed")
	}
	slices.SortFunc(rows, func(a, b model.PerfMetricSummary) int {
		if a.RequestCount != b.RequestCount {
			return cmp.Compare(b.RequestCount, a.RequestCount)
		}
		return strings.Compare(a.ModelName, b.ModelName)
	})
	return nil, gin.H{"start": start, "end": end, "model_count": len(rows), "models": rows[:min(100, len(rows))]}, nil
}

func mcpRecentErrors(_ context.Context, _ *mcp.CallToolRequest, in mcpWindow) (*mcp.CallToolResult, any, error) {
	start, end, err := in.bounds()
	if err != nil {
		return nil, nil, err
	}
	logs, count, err := model.GetAllLogs(model.LogFilter{Type: model.LogTypeError, StartTimestamp: start, EndTimestamp: end}, 0, 50)
	if err != nil {
		return nil, nil, errors.New("error log query failed")
	}
	rows := make([]gin.H, 0, len(logs))
	for _, entry := range logs {
		rows = append(rows, gin.H{"created_at": entry.CreatedAt, "channel_id": entry.ChannelId, "model_name": entry.ModelName})
	}
	return nil, gin.H{"start": start, "end": end, "total": count, "errors": rows}, nil
}
