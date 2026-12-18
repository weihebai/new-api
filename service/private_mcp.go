package service

import (
	"encoding/hex"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type MCPConfig struct {
	Owner            int
	Fingerprint      string
	ProbeFingerprint string
	Channels         []int
	Interval         time.Duration
	AutoManage       bool
	Daily            bool
}

func PrivateMCPConfig() MCPConfig {
	owner := common.GetEnvOrDefault("MCP_OWNER_ID", 0)
	fingerprint := strings.ToLower(os.Getenv("MCP_TOKEN_SHA256"))
	if digest, err := hex.DecodeString(fingerprint); owner <= 0 || err != nil || len(digest) != 32 {
		return MCPConfig{}
	}
	cfg := MCPConfig{Owner: owner, Fingerprint: fingerprint, Daily: common.GetEnvOrDefaultBool("MCP_DAILY_REPORT", false)}
	var channels []int
	for raw := range strings.SplitSeq(os.Getenv("MCP_CHANNEL_IDS"), ",") {
		id, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || id <= 0 || len(channels) >= 100 || slices.Contains(channels, id) {
			return cfg
		}
		channels = append(channels, id)
	}
	cfg.Channels = channels
	key := strings.ToLower(os.Getenv("MCP_PROBE_KEY_SHA256"))
	if digest, err := hex.DecodeString(key); err == nil && len(digest) == 32 && key != fingerprint {
		cfg.ProbeFingerprint = key
	}
	if minutes := common.GetEnvOrDefault("MCP_INSPECTION_MINUTES", 0); minutes >= 5 && minutes <= 1440 {
		cfg.Interval = time.Duration(minutes) * time.Minute
		cfg.AutoManage = common.GetEnvOrDefaultBool("MCP_AUTO_MANAGE", false)
	}
	return cfg
}

func (cfg MCPConfig) Allows(id, role, status int, scopes []string) bool {
	return cfg.Owner > 0 && id == cfg.Owner && role == common.RoleRootUser && status == common.UserStatusEnabled &&
		len(scopes) == 3 && slices.Contains(scopes, "ops:read") && slices.Contains(scopes, "channel:read") && slices.Contains(scopes, "log:read")
}

// Scheduled work has no inbound request. Recheck the pinned grant and account
// against current storage before each operation, including after queue delays.
func (cfg MCPConfig) ScheduledOwner() *model.User {
	token, err := model.FindUserAccessTokenByHash(cfg.Fingerprint)
	if err != nil || token == nil || token.UserId != cfg.Owner || token.ExpiresAt <= common.GetTimestamp() {
		return nil
	}
	user, err := model.GetUserById(cfg.Owner, false)
	if err != nil || !cfg.Allows(user.Id, user.Role, user.Status, token.GetScopes()) {
		return nil
	}
	return user
}
