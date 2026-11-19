package model

import (
	"strconv"
	"strings"

	"gorm.io/gorm/clause"
)

// ChannelCostRatio 记录某渠道某模型的上游成本倍率（拉取或手工录入）。
type ChannelCostRatio struct {
	ChannelId int     `json:"channel_id" gorm:"primaryKey;autoIncrement:false"`
	ModelName string  `json:"model_name" gorm:"primaryKey;type:varchar(255);autoIncrement:false"`
	CostRatio float64 `json:"cost_ratio"`
	Source    string  `json:"source" gorm:"type:varchar(32);default:'manual'"`
	UpdatedAt int64   `json:"updated_at" gorm:"autoUpdateTime"`
}

func (ChannelCostRatio) TableName() string { return "channel_cost_ratios" }

func ChannelCostKey(channelId int, modelName string) string {
	return strconv.Itoa(channelId) + ":" + modelName
}

func GetChannelCostRatios() ([]ChannelCostRatio, error) {
	var rows []ChannelCostRatio
	err := DB.Order("channel_id asc, model_name asc").Find(&rows).Error
	return rows, err
}

func GetChannelCostMap() (map[string]float64, error) {
	rows, err := GetChannelCostRatios()
	if err != nil {
		return nil, err
	}
	costs := make(map[string]float64, len(rows))
	for _, row := range rows {
		costs[ChannelCostKey(row.ChannelId, row.ModelName)] = row.CostRatio
	}
	return costs, nil
}

func SetChannelCostRatio(channelId int, modelName string, costRatio float64, source string) error {
	modelName = strings.TrimSpace(modelName)
	if channelId <= 0 || modelName == "" {
		return nil
	}
	row := ChannelCostRatio{
		ChannelId: channelId,
		ModelName: modelName,
		CostRatio: costRatio,
		Source:    source,
	}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel_id"}, {Name: "model_name"}},
		DoUpdates: clause.AssignmentColumns([]string{"cost_ratio", "source", "updated_at"}),
	}).Create(&row).Error
}

func DeleteChannelCostRatio(channelId int, modelName string) error {
	return DB.Where("channel_id = ? AND model_name = ?", channelId, modelName).
		Delete(&ChannelCostRatio{}).Error
}
