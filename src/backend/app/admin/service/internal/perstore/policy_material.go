// 材料和比对政策只记录业务规则，不接收实际人员或密封件原文。
package perstore

import (
	"encoding/hex"
	"slices"

	"go-wind-admin/app/admin/service/internal/roles"
)

// validArea 所有白名单子类都要记清批准来源。
func (a policyArea) validArea() bool {
	return a.SchemaVersion == 1 && a.Business == "PER" && keys(a.Company, a.Basis, a.Subtype)
}

// materialPolicy 保留模板列名和签认版本，不接受实际的业务行或资料原文。
type materialPolicy struct {
	policyArea            // 核准范围
	Columns      []string `json:"columns"`      // 模板列顺序
	CheckVersion int64    `json:"checkVersion"` // 校验版
	Signature    string   `json:"signature"`    // 模板签认摘要
}

// parseMaterial 模板与比对规则使用不相交的白名单，不能跨类借用参数。
func parseMaterial(kind string, raw []byte) (policySpec, error) {
	if kind == "MATCH" {
		var m struct {
			policyArea           // 授权来源
			Type          string `json:"type"`          // 证件分类
			Normalization string `json:"normalization"` // 规范化规则版
			Marker        int64  `json:"markerVersion"` // 核准标记版本
		}
		if decode(raw, &m) != nil || !m.validArea() || !keys(m.Type, m.Normalization) || m.Marker < 1 {
			return policySpec{}, roles.ErrInvalid
		}
		return policySpec{policyArea: m.policyArea}, nil
	}
	var t materialPolicy
	if decode(raw, &t) != nil || !t.validTemplate() {
		return policySpec{}, roles.ErrInvalid
	}
	return policySpec{policyArea: t.policyArea}, nil
}

// validTemplate 缺列、重名、未签认和结构不明均不能办理。
func (t materialPolicy) validTemplate() bool {
	if !t.validArea() || !slices.Contains([]string{"ENTRY", "HISTORY"}, t.Subtype) || len(t.Columns) == 0 || t.CheckVersion < 1 {
		return false
	}
	sum, err := hex.DecodeString(t.Signature)
	if err != nil || len(sum) != 32 {
		return false
	}
	// 列名以原顺序保存，逐个拒绝重复和空列。
	seen := make(map[string]bool)
	for _, col := range t.Columns {
		if !keys(col) || seen[col] {
			return false
		}
		seen[col] = true
	}
	return true
}
