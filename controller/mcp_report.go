package controller

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
)

type MCPReport struct {
	Date           string            `json:"date"`
	Timezone       string            `json:"timezone"`
	Activity       model.MCPActivity `json:"activity"`
	Enabled        int64             `json:"currently_enabled"`
	ManualDisabled int64             `json:"currently_manually_disabled"`
	AutoDisabled   int64             `json:"currently_auto_disabled"`
}

func mcpReportWindow(now time.Time) (time.Time, time.Time) {
	local := now.In(time.FixedZone("UTC+8", 8*3600))
	end := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	return end.AddDate(0, 0, -1), end
}

func MCPDailyReport(ctx context.Context, now time.Time) (MCPReport, error) {
	start, end := mcpReportWindow(now)
	activity, err := model.GetMCPActivity(ctx, start.Unix(), end.Unix())
	if err != nil {
		return MCPReport{}, errors.New("daily activity query failed")
	}
	counts, err := model.GetMCPChannelCounts(ctx)
	if err != nil {
		return MCPReport{}, errors.New("channel status query failed")
	}
	return MCPReport{Date: start.Format(time.DateOnly), Timezone: "UTC+8", Activity: activity, Enabled: counts[common.ChannelStatusEnabled], ManualDisabled: counts[common.ChannelStatusManuallyDisabled], AutoDisabled: counts[common.ChannelStatusAutoDisabled]}, nil
}

type mcpDailyHandler struct{ cfg service.MCPConfig }

func (mcpDailyHandler) Type() string            { return "mcp_daily_report" }
func (mcpDailyHandler) Interval() time.Duration { return time.Minute }
func (mcpDailyHandler) NewPayload() any         { return nil }

func mcpReportDue(now time.Time, last int64) bool {
	_, today := mcpReportWindow(now)
	due := today.Add(9 * time.Hour)
	return !now.Before(due) && last < due.Unix()
}

func (h mcpDailyHandler) Enabled() bool {
	now := time.Now()
	if !h.cfg.Daily || !mcpReportDue(now, 0) {
		return false
	}
	latest, err := model.GetLatestSystemTask(h.Type())
	if err != nil || (latest != nil && !mcpReportDue(now, latest.CreatedAt)) {
		return false
	}
	return h.cfg.ScheduledOwner() != nil
}

func (h mcpDailyHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	err := h.send(ctx, time.Unix(task.CreatedAt, 0))
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, nil, err)
		return
	}
	// Task history is shared with other administrators. Never persist the report there.
	finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusSucceeded, nil, nil)
}

func (h mcpDailyHandler) send(ctx context.Context, now time.Time) error {
	if !h.cfg.Daily || h.cfg.ScheduledOwner() == nil {
		return errors.New("MCP report not authorized")
	}
	r, err := MCPDailyReport(ctx, now)
	if err != nil {
		return err
	}
	owner := h.cfg.ScheduledOwner()
	if ctx.Err() != nil || owner == nil {
		return errors.New("MCP report canceled")
	}
	s := owner.GetSetting()
	configured := false
	switch s.NotifyType {
	case "", dto.NotifyTypeEmail:
		configured = s.NotificationEmail != "" || owner.Email != ""
	case dto.NotifyTypeWebhook:
		configured = s.WebhookUrl != ""
	case dto.NotifyTypeBark:
		configured = s.BarkUrl != ""
	case dto.NotifyTypeGotify:
		configured = s.GotifyUrl != "" && s.GotifyToken != ""
	}
	if !configured {
		return errors.New("MCP report recipient not configured")
	}
	title := i18n.Translate(s.Language, i18n.MsgMCPReportTitle, map[string]any{"Date": r.Date})
	content := i18n.Translate(s.Language, i18n.MsgMCPReportContent, map[string]any{"New": r.Activity.NewUsers, "Active": r.Activity.ActiveUsers, "Requests": r.Activity.Requests, "Errors": r.Activity.Errors, "Enabled": r.Enabled, "Manual": r.ManualDisabled, "Auto": r.AutoDisabled})
	if err := service.NotifyUser(owner.Id, owner.Email, s, dto.NewNotify(h.Type(), title, content, nil)); err != nil {
		return errors.New("MCP report delivery failed")
	}
	return nil
}
