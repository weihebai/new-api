package model

import (
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// AgentLevel 代理等级：决定一级/二级返利比例。
type AgentLevel struct {
	Id           int     `json:"id"`
	Name         string  `json:"name" gorm:"type:varchar(100)"`
	RatePercent  float64 `json:"rate_percent"`
	Rate2Percent float64 `json:"rate2_percent"`
	SortOrder    int     `json:"sort_order" gorm:"default:0"`
	CreatedAt    int64   `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt    int64   `json:"updated_at" gorm:"autoUpdateTime"`
}

// AgentDomain 代理绑定的专属域名（含品牌与测试额度预算）。
type AgentDomain struct {
	Id                    int    `json:"id"`
	Domain                string `json:"domain" gorm:"type:varchar(255);uniqueIndex"`
	AgentUserId           int    `json:"agent_user_id" gorm:"index"`
	SystemName            string `json:"system_name" gorm:"type:varchar(255)"`
	Logo                  string `json:"logo" gorm:"type:varchar(1024)"`
	Footer                string `json:"footer" gorm:"type:text"`
	HomeContent           string `json:"home_content" gorm:"type:text"`
	TestQuotaBudget       int    `json:"test_quota_budget"`
	TestQuotaUsed         int    `json:"test_quota_used"`
	Status                int    `json:"status" gorm:"default:1"`
	SessionOriginApproved bool   `json:"session_origin_approved" gorm:"not null;default:false"`
	CreatedAt             int64  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt             int64  `json:"updated_at" gorm:"autoUpdateTime"`
}

// TestQuotaGrant 测试额度发放流水。
type TestQuotaGrant struct {
	Id            int    `json:"id"`
	AgentDomainId int    `json:"agent_domain_id" gorm:"index"`
	AgentUserId   int    `json:"agent_user_id" gorm:"index"`
	TargetUserId  int    `json:"target_user_id" gorm:"index"`
	Quota         int    `json:"quota"`
	Remark        string `json:"remark" gorm:"type:varchar(255)"`
	CreatedAt     int64  `json:"created_at" gorm:"autoCreateTime"`
}

// RebateWithdrawRequest 返利提现申请。
type RebateWithdrawRequest struct {
	Id          int      `json:"id"`
	UserId      int      `json:"user_id" gorm:"index"`
	AmountQuota int      `json:"amount_quota"`
	FeePercent  *float64 `json:"fee_percent"`
	FeeQuota    *int     `json:"fee_quota"`
	PayoutQuota *int     `json:"payout_quota"`
	QrImage     string   `json:"qr_image" gorm:"type:text"`
	Status      string   `json:"status" gorm:"type:varchar(20);default:'pending'"`
	AdminRemark string   `json:"admin_remark" gorm:"type:varchar(255)"`
	PayoutProof string   `json:"payout_proof" gorm:"type:text"`
	CreatedAt   int64    `json:"created_at" gorm:"autoCreateTime"`
	HandledAt   int64    `json:"handled_at"`
}

func GrantAgentTestQuota(grant *TestQuotaGrant) (int, error) {
	if grant.Quota <= 0 || grant.Quota > common.MaxWalletQuota || grant.AgentUserId == grant.TargetUserId {
		return 0, common.NewMessage("Invalid parameters")
	}
	var domain AgentDomain
	err := DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&AgentDomain{}).
			Where("id = ? AND agent_user_id = ? AND status = 1", grant.AgentDomainId, grant.AgentUserId).
			Where("test_quota_budget - test_quota_used >= ?", grant.Quota).
			Update("test_quota_used", gorm.Expr("test_quota_used + ?", grant.Quota))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return common.NewMessage("Insufficient test quota budget")
		}
		if err := tx.Select("test_quota_budget", "test_quota_used").First(&domain, grant.AgentDomainId).Error; err != nil {
			return err
		}
		res = tx.Model(&User{}).Where("id = ? AND inviter_id = ? AND quota <= ?", grant.TargetUserId, grant.AgentUserId, common.MaxWalletQuota-grant.Quota).
			Update("quota", gorm.Expr("quota + ?", grant.Quota))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return common.NewMessage("Invalid parameters")
		}
		return tx.Create(grant).Error
	})
	if err != nil {
		return 0, err
	}
	syncCreditUserQuotaCache(grant.TargetUserId, grant.Quota, "agent test quota")
	return domain.TestQuotaBudget - domain.TestQuotaUsed, nil
}

func normalizeDomainHost(host string) string {
	host = strings.TrimSpace(host)
	if i := strings.IndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	return strings.ToLower(host)
}

var agentDomainMu sync.RWMutex
var agentDomainCache map[string]*AgentDomain
var agentDomainLoaded bool

// LoadAgentDomainCache 从数据库加载域名→代理映射缓存。
func LoadAgentDomainCache() error {
	var sites []AgentDomain
	if err := DB.Find(&sites).Error; err != nil {
		return err
	}
	m := make(map[string]*AgentDomain, len(sites))
	for i := range sites {
		s := sites[i]
		if s.Status == 1 {
			m[normalizeDomainHost(s.Domain)] = &s
		}
	}
	agentDomainMu.Lock()
	agentDomainCache = m
	agentDomainLoaded = true
	agentDomainMu.Unlock()
	return nil
}

// GetAgentDomainByHost 按访问域名返回代理域名配置（仅缓存，首次访问懒加载）。
func GetAgentDomainByHost(host string) *AgentDomain {
	agentDomainMu.RLock()
	loaded := agentDomainLoaded
	var site *AgentDomain
	if agentDomainCache != nil {
		site = agentDomainCache[normalizeDomainHost(host)]
	}
	agentDomainMu.RUnlock()
	if !loaded {
		_ = LoadAgentDomainCache()
		agentDomainMu.RLock()
		if agentDomainCache != nil {
			site = agentDomainCache[normalizeDomainHost(host)]
		}
		agentDomainMu.RUnlock()
	}
	return site
}

// GetAgentDomainByAgentUser 返回某代理绑定的域名。
func GetAgentDomainByAgentUser(agentUserId int) (*AgentDomain, error) {
	var d AgentDomain
	err := DB.Where("agent_user_id = ?", agentUserId).First(&d).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &d, nil
}

// SetUserAffRebateSharePercent 设置代理回馈被邀请人比例（0-50，保留其他字段）。
func SetUserAffRebateSharePercent(userId int, percent float64) error {
	percent = clampSharePercent(percent)
	res := DB.Model(&AffRebateRate{}).Where("user_id = ?", userId).Update("share_to_invitee_percent", percent)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return DB.Create(&AffRebateRate{UserId: userId, ShareToInviteePercent: percent}).Error
	}
	return nil
}

// SetUserAgentLevel 设置用户代理等级并写入对应一级返利比例（保留回馈比例）。
func SetUserAgentLevel(userId int, levelId int, ratePercent float64) error {
	res := DB.Model(&AffRebateRate{}).Where("user_id = ?", userId).Updates(map[string]any{
		"level_id":     levelId,
		"rate_percent": ratePercent,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return DB.Create(&AffRebateRate{UserId: userId, LevelId: levelId, RatePercent: ratePercent}).Error
	}
	return nil
}
