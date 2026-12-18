package controller

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

var mcpProbes = struct {
	sync.Mutex
	last map[int]time.Time
}{last: make(map[int]time.Time)}

// Manual probes cannot change channel availability. Only the scheduled worker
// can opt into automatic handling, with the same per-channel allowlist.
func RunMCPProbe(ctx context.Context, cfg service.MCPConfig, id int, scheduled bool) (MCPProbeResult, error) {
	if !slices.Contains(cfg.Channels, id) {
		return MCPProbeResult{}, errors.New("channel not allowed")
	}
	if !mcpProbes.TryLock() {
		return MCPProbeResult{}, errors.New("another probe is running")
	}
	defer mcpProbes.Unlock()
	if time.Since(mcpProbes.last[id]) < time.Minute {
		return MCPProbeResult{}, errors.New("channel recently probed")
	}
	mcpProbes.last[id] = time.Now()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return ProbeMCPChannel(ctx, id, cfg.Owner, scheduled && cfg.AutoManage)
}

// Keep a separate task type so older nodes cannot interpret an allowlisted
// inspection as a request to test every channel during a rolling upgrade.
type mcpInspectionHandler struct{ cfg service.MCPConfig }

func (mcpInspectionHandler) Type() string              { return "mcp_inspection" }
func (h mcpInspectionHandler) Interval() time.Duration { return h.cfg.Interval }
func (mcpInspectionHandler) NewPayload() any           { return nil }
func (h mcpInspectionHandler) Enabled() bool {
	return h.cfg.Interval > 0 && !operation_setting.GetMonitorSetting().AutoTestChannelEnabled && h.cfg.ScheduledOwner() != nil
}

func (h mcpInspectionHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	summary, err := h.runInspection(ctx)
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, summary, err)
		return
	}
	finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusSucceeded, summary, nil)
}

func (h mcpInspectionHandler) runInspection(ctx context.Context) (channelTestSummary, error) {
	var summary channelTestSummary
	if h.cfg.Interval <= 0 {
		return summary, errors.New("MCP inspection disabled")
	}
	var runErr error
	for _, id := range h.cfg.Channels {
		if ctx.Err() != nil {
			return summary, ctx.Err()
		}
		owner := h.cfg.ScheduledOwner()
		if owner == nil || operation_setting.GetMonitorSetting().AutoTestChannelEnabled {
			return summary, errors.New("MCP inspection no longer authorized")
		}
		active, err := model.GetActiveSystemTask(model.SystemTaskTypeChannelTest)
		if err != nil || active != nil {
			return summary, errors.New("cannot confirm exclusive channel test")
		}
		result, err := RunMCPProbe(ctx, h.cfg, id, true)
		params := model.AuditFields{"channel_id": id, "previous_status": result.PreviousStatus, "status": result.Status, "latency_ms": result.LatencyMS}
		if err != nil {
			params["probe_error"] = true
		}
		if result.Skipped {
			params["skip_reason"] = result.SkipReason
		}
		model.RecordAuditLog(nil, model.AuditLog{
			UserId: owner.Id, Username: owner.Username, ActorRole: owner.Role,
			Category: model.AuditCategoryAccessToken, TokenRef: h.cfg.Fingerprint, AuthMethod: "scheduled",
			Action: "mcp.inspection", Success: err == nil && result.OK,
			Other: model.AuditOther{Op: &model.AuditOperation{Action: "mcp.inspection", Params: params}},
		})
		if err != nil {
			runErr = errors.New("one or more MCP probes could not run")
			continue
		}
		if result.Skipped {
			continue
		}
		summary.Tested++
		if result.OK {
			summary.Succeeded++
		} else {
			summary.Failed++
		}
		if result.Status != result.PreviousStatus {
			if result.Status == common.ChannelStatusAutoDisabled {
				summary.Disabled++
			} else if result.Status == common.ChannelStatusEnabled {
				summary.Enabled++
			}
		}
	}
	return summary, runErr
}
