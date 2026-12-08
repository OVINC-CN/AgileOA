package cpctimelineUtils

import (
	"encoding/json"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/OVINC-CN/AgileOA/src/api/internal/apps/cpctimeline/cpctimelineModels"
)

// templateIDBatchSize 限制单次查询参数和临时结果集的大小。
const templateIDBatchSize = 1000

// LoadNodes 按模板定义顺序读取节点，供模板及人员时间线共用。
func LoadNodes(
	tx *gorm.DB,
	workspaceID string,
	templateID uint64,
) ([]cpctimelineModels.Node, error) {
	// 以子表保存的位置为唯一展示顺序来源，编号仅在异常重复位置时提供稳定排序。
	var records []cpctimelineModels.TemplateNode
	if err := tx.Where("workspace_id = ? AND timeline_template_id = ?", workspaceID, templateID).
		Order("position ASC, node_id ASC").Find(&records).Error; err != nil {
		return nil, err
	}
	nodes := make([]cpctimelineModels.Node, 0, len(records))
	for _, record := range records {
		node, err := decodeNode(record)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// LoadNodesByTemplateIDs 批量读取同空间内已去重的模板编号，按模板分组。
func LoadNodesByTemplateIDs(
	tx *gorm.DB, workspaceID string, templateIDs []uint64,
) (map[uint64][]cpctimelineModels.Node, error) {
	nodes := make(map[uint64][]cpctimelineModels.Node, len(templateIDs))
	for _, id := range templateIDs {
		nodes[id] = []cpctimelineModels.Node{}
	}

	// 各模板的节点按子表位置读取，重复位置按节点编号排序。
	for batch := range slices.Chunk(templateIDs, templateIDBatchSize) {
		var records []cpctimelineModels.TemplateNode
		if err := tx.Where("workspace_id = ? AND timeline_template_id IN ?", workspaceID, batch).
			Order("timeline_template_id ASC, position ASC, node_id ASC").
			Find(&records).Error; err != nil {
			return nil, err
		}
		for _, record := range records {
			node, err := decodeNode(record)
			if err != nil {
				return nil, err
			}
			id := record.TimelineTemplateID
			nodes[id] = append(nodes[id], node)
		}
	}
	return nodes, nil
}

func decodeNode(record cpctimelineModels.TemplateNode) (cpctimelineModels.Node, error) {
	node := cpctimelineModels.Node{
		NumericID:   record.NumericID,
		ID:          record.NodeID,
		Name:        record.Name,
		Description: record.Description,
		GroupName:   record.GroupName,
		IsBaseline:  record.IsBaseline,
		TimeFieldID: record.TimeFieldID,
	}
	if err := json.Unmarshal([]byte(record.FieldDefinitions), &node.Fields); err != nil {
		return node, fmt.Errorf("timeline node fields decoding failed: %w", err)
	}
	if err := json.Unmarshal([]byte(record.ValidationRules), &node.Rules); err != nil {
		return node, fmt.Errorf("timeline node rules decoding failed: %w", err)
	}
	return node, nil
}
