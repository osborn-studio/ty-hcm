// 两条人事规则发布路径与送审共用固定节点，超出约定的节点一律拒绝。
package flow

import (
	"errors"
	"slices"
)

var (
	ErrMissingReceiptStep = errors.New("跨店缺少接收店确认")    // 有终审但没有接收。
	ErrRepublishPersonnel = errors.New("需要重新发布人事审批规则") // 已淘汰的分级规则。
)

// PersonnelForms 返回固定人事表单的稳定键，供动作目录统一枚举。
func PersonnelForms() []string {
	return []string{"entry", "exit", "history", "resolution", "secondment", "term", "transfer"}
}

// PersonnelActions 两种可能跨店的表单可配置接收和终审，其余表单只允许终审。
func PersonnelActions(form string, count int) ([]string, error) {
	switch form {
	case "transfer", "secondment":
		if count == 2 {
			return []string{"receive", "approve"}, nil
		}
	case "entry", "term", "exit", "resolution", "history", "profile":
		// 这些表单没有接收店。
	default:
		return nil, ErrInvalid
	}
	if count != 1 {
		return nil, ErrInvalid
	}
	return []string{"approve"}, nil
}

// PersonnelNodes 仅在新送审时按锁内核实的门店关系裁出实际步骤，返回独立副本。
func PersonnelNodes(form string, nodes []Node, cross bool) ([]Node, error) {
	actions, err := PersonnelActions(form, len(nodes))
	if err != nil {
		return nil, ErrRepublishPersonnel
	}
	// 旧复核节点不能因为本单同店而被直接忽略。
	for i, n := range nodes {
		if n.Code != actions[i] || n.Action != actions[i] {
			return nil, ErrRepublishPersonnel
		}
	}
	if cross && len(nodes) != 2 {
		return nil, ErrMissingReceiptStep
	}
	if !cross {
		nodes = nodes[len(nodes)-1:]
	}
	return slices.Clone(nodes), nil
}
