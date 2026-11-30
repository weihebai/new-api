package model

import (
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ChannelCostPricing stores upstream USD prices independently of retail pricing.
type ChannelCostPricing struct {
	ChannelId           int      `json:"channel_id" gorm:"primaryKey;autoIncrement:false"`
	ModelName           string   `json:"model_name" gorm:"primaryKey;type:varchar(255);autoIncrement:false"`
	BillingMode         string   `json:"billing_mode" gorm:"type:varchar(32)"`
	InputPrice          *float64 `json:"input_price"`
	OutputPrice         *float64 `json:"output_price"`
	CacheReadPrice      *float64 `json:"cache_read_price"`
	CacheCreatePrice    *float64 `json:"cache_create_price"`
	CacheCreate1hPrice  *float64 `json:"cache_create_1h_price" gorm:"column:cache_create_1h_price"`
	CacheCreate12hPrice *float64 `json:"cache_create_12h_price" gorm:"column:cache_create_12h_price"`
	FixedPrice          *float64 `json:"fixed_price"`
	Expression          string   `json:"expression" gorm:"type:text"`
	GroupRatio          float64  `json:"group_ratio"`
	Source              string   `json:"source" gorm:"type:varchar(32)"`
	SourceURL           string   `json:"source_url" gorm:"type:text"`
	UpstreamGroup       string   `json:"upstream_group" gorm:"type:varchar(255)"`
	UpdatedAt           int64    `json:"updated_at" gorm:"autoUpdateTime"`
}

func (ChannelCostPricing) TableName() string { return "channel_cost_pricings" }

func ValidateChannelCostPricing(row ChannelCostPricing) error {
	if row.ChannelId <= 0 {
		return fmt.Errorf("channel_id must be positive")
	}
	if strings.TrimSpace(row.ModelName) == "" || len(row.ModelName) > 255 {
		return fmt.Errorf("model_name must contain 1 to 255 bytes")
	}
	if row.GroupRatio < 0 || math.IsNaN(row.GroupRatio) || math.IsInf(row.GroupRatio, 0) {
		return fmt.Errorf("group_ratio must be finite and nonnegative")
	}
	for _, price := range []*float64{row.InputPrice, row.OutputPrice, row.CacheReadPrice, row.CacheCreatePrice, row.CacheCreate1hPrice, row.CacheCreate12hPrice, row.FixedPrice} {
		if price != nil && (*price < 0 || math.IsNaN(*price) || math.IsInf(*price, 0)) {
			return fmt.Errorf("upstream prices must be finite and nonnegative")
		}
	}
	switch row.BillingMode {
	case "token":
		if row.InputPrice == nil && row.OutputPrice == nil && row.CacheReadPrice == nil && row.CacheCreatePrice == nil && row.CacheCreate1hPrice == nil && row.CacheCreate12hPrice == nil {
			return fmt.Errorf("at least one upstream token price is required")
		}
	case "fixed":
		if row.FixedPrice == nil {
			return fmt.Errorf("fixed_price is required for fixed billing")
		}
	case "tiered_expr":
		if strings.TrimSpace(row.Expression) == "" {
			return fmt.Errorf("expression is required for tiered_expr billing")
		}
		if _, err := billingexpr.CompileFromCache(row.Expression); err != nil {
			return fmt.Errorf("invalid upstream expression: %w", err)
		}
	default:
		return fmt.Errorf("unsupported billing_mode %q", row.BillingMode)
	}
	return nil
}

// SaveChannelCostPricings validates the complete batch before atomically upserting.
// Omitted channels inherit channelID; a conflicting channel is never rewritten.
func SaveChannelCostPricings(channelID int, rows []ChannelCostPricing) error {
	if channelID <= 0 {
		return fmt.Errorf("channel_id must be positive")
	}
	normalized := make([]ChannelCostPricing, len(rows))
	seen := make(map[string]bool, len(rows))
	for i, row := range rows {
		if row.ChannelId != 0 && row.ChannelId != channelID {
			return fmt.Errorf("pricing channel_id does not match channel")
		}
		row.ChannelId = channelID
		row.ModelName = strings.TrimSpace(row.ModelName)
		if err := ValidateChannelCostPricing(row); err != nil {
			return fmt.Errorf("pricing %q: %w", row.ModelName, err)
		}
		if seen[row.ModelName] {
			return fmt.Errorf("duplicate upstream pricing for model %q", row.ModelName)
		}
		seen[row.ModelName] = true
		row.UpdatedAt = common.GetTimestamp()
		normalized[i] = row
	}
	if len(normalized) == 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}, {Name: "model_name"}},
			DoUpdates: clause.AssignmentColumns([]string{"billing_mode", "input_price", "output_price", "cache_read_price", "cache_create_price", "cache_create_1h_price", "cache_create_12h_price", "fixed_price", "expression", "group_ratio", "source", "source_url", "upstream_group", "updated_at"}),
		}).CreateInBatches(&normalized, 100).Error
	})
}

func GetChannelCostPricings(channelID int) ([]ChannelCostPricing, error) {
	if channelID <= 0 {
		return nil, fmt.Errorf("channel_id must be positive")
	}
	rows := make([]ChannelCostPricing, 0)
	err := DB.Where("channel_id = ?", channelID).Order("model_name asc").Find(&rows).Error
	return rows, err
}
