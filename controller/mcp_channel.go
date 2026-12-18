package controller

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

type MCPProbeResult struct {
	ChannelID      int    `json:"channel_id"`
	OK             bool   `json:"ok"`
	LatencyMS      int64  `json:"latency_ms"`
	PreviousStatus int    `json:"previous_status"`
	Status         int    `json:"status"`
	Skipped        bool   `json:"skipped"`
	SkipReason     string `json:"skip_reason,omitempty"`
}

func ProbeMCPChannel(ctx context.Context, channelID, ownerID int, automatic bool) (MCPProbeResult, error) {
	result := MCPProbeResult{ChannelID: channelID}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if channelID <= 0 || ownerID <= 0 {
		return result, errors.New("invalid channel or owner")
	}
	channel, err := model.GetChannelById(channelID, true)
	if err != nil {
		return result, errors.New("channel unavailable")
	}
	result.PreviousStatus, result.Status = channel.Status, channel.Status
	owner, err := model.GetUserCache(ownerID)
	if err != nil || owner.Role != common.RoleRootUser || owner.Status != common.UserStatusEnabled {
		return result, errors.New("owner unavailable")
	}
	switch {
	case channel.Status == common.ChannelStatusManuallyDisabled:
		result.SkipReason = "manual_disabled"
	case automatic && channel.ChannelInfo.IsMultiKey:
		result.SkipReason = "multi_key"
	case automatic && len(selectChannelsForAutomaticTest([]*model.Channel{channel}, operation_setting.GetMonitorSetting().ChannelTestMode)) == 0:
		result.SkipReason = "monitor_mode"
	}
	if result.SkipReason != "" {
		result.Skipped = true
		return result, nil
	}
	snapshot := *channel
	start := time.Now()
	probe := runChannelProbe(ctx, channel, ownerID, "", "", shouldUseStreamForAutomaticChannelTest(channel), false)
	result.LatencyMS = time.Since(start).Milliseconds()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.OK = probe.localErr == nil && probe.newAPIError == nil
	if !automatic {
		return result, nil
	}
	next := snapshot.Status
	reason := ""
	slow := common.ChannelDisableThreshold > 0 && float64(result.LatencyMS) > common.ChannelDisableThreshold*1000
	if snapshot.GetAutoBan() {
		switch {
		case snapshot.Status == common.ChannelStatusEnabled && (service.ShouldDisableChannel(probe.newAPIError) || (result.OK && slow && common.AutomaticDisableChannelEnabled)):
			next = common.ChannelStatusAutoDisabled
			reason = "Automatic channel probe failed"
			if slow && result.OK {
				reason = "Channel response time exceeded threshold"
			}
		case result.OK && !slow && service.ShouldEnableChannel(probe.newAPIError, snapshot.Status):
			next = common.ChannelStatusEnabled
		}
	}
	if next != snapshot.Status || result.OK {
		changed, err := model.ApplyChannelProbe(ctx, &snapshot, next, reason, result.LatencyMS)
		if err != nil {
			return result, errors.New("channel status update failed")
		}
		if changed && next == common.ChannelStatusAutoDisabled {
			service.CloseActiveWebSocketsForChannel(channelID, service.ChannelDisabledCloseReason)
		}
	}
	current, err := model.GetChannelById(channelID, false)
	if err != nil {
		return result, errors.New("channel unavailable")
	}
	result.Status = current.Status
	return result, nil
}
