// Package orgactivation 在既有 Holo 组织树落实已核准且已到期的组织修订。
package orgactivation

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// Node 将数据库业务日原样还原到组织时段，审批依据不会出现在组织视图中。
func Node(r *ent.HcmOrgVersion) orgperiod.Node {
	if r == nil {
		return orgperiod.Node{}
	}
	n := orgperiod.Node{ID: uint32(r.OrgID), ParentID: optionalID(r.ParentID), LeaderID: optionalID(r.LeaderID),
		MergeID: optionalID(r.MergeID), Kind: r.Kind, Name: r.Name, Code: r.Code, Brand: r.Brand, Status: r.Status,
		From: r.ValidFrom.Format(time.DateOnly), Version: r.ID}
	// 空截止只表示长期生效。
	if r.ValidUntil != nil {
		n.Until = r.ValidUntil.Format(time.DateOnly)
	}
	return n
}

// optionalID 平台数据库引用允许空值，其余标识由范围约束保证正整数。
func optionalID(id *int64) uint32 {
	if id == nil {
		return 0
	}
	return uint32(*id)
}

// Type 原 Holo 目录保留通用组织类型，具体业务分类仅由版本表表达。
func Type(kind string) string {
	switch kind {
	case "GROUP", "SINGLE", "BRAND", "COMPANY":
		return "COMPANY"
	case "STORE":
		return "DIVISION"
	case "DEPARTMENT":
		return "DEPARTMENT"
	case "STALL":
		return "TEAM"
	default:
		return ""
	}
}
