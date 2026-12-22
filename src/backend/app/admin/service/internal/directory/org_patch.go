// 只将差异字段合入真实生效版本，禁止从客户端复制原始品牌、岗位、编码和上级。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"slices"
)

// resolveIntent 新增可指定负责人，已有组织只接受明确的局部修改。
func (x *orgRequest) resolveIntent(a *api.OrgApproval) error {
	q := x.intent
	if structural(a.Action) {
		return x.riskIntent(a)
	}
	if a.Action == "UPDATE" {
		x.mask = q.Fields
		return x.patch(a, q.Fields, q.ClearLeader)
	}
	if a.Action != "CREATE" || a.OrgId != 0 || a.ParentId == 0 || a.MergeId != 0 || q.ClearLeader {
		return ErrInvalid
	}
	fields := []string{"name", "code"}
	if a.LeaderId != 0 {
		fields = append(fields, "leaderId")
	}
	if !sameFieldSet(q.Fields, fields) || !orgText(a.Name) || !orgText(a.Code) || !draftText(a.Name, 100) || !draftText(a.Code, 64) {
		return ErrInvalid
	}
	return nil
}

// patch 生效日只解析一次，已过期、同日冲突和未来预约均由原版本服务复核。
func (h orgHistory) patch(a *api.OrgApproval, fields []string, clearLeader bool) error {
	if a.OrgId == 0 || a.ParentId != 0 || a.MergeId != 0 || a.Kind != "" || a.Code != "" || a.Brand != "" {
		return ErrInvalid
	}
	nodes, err := orgperiod.At(h.rows, h.root, a.EffectiveOn)
	n := nodes[a.OrgId]
	if err != nil || n.Status != "ON" {
		return ErrConflict
	}
	if !validPatch(a, n, fields, clearLeader) {
		return ErrInvalid
	}
	a.ParentId, a.Kind, a.Code, a.Brand = n.ParentID, n.Kind, n.Code, n.Brand
	if !slices.Contains(fields, "name") {
		a.Name = n.Name
	}
	if !slices.Contains(fields, "leaderId") {
		a.LeaderId = n.LeaderID
	}
	return nil
}

// validPatch 禁止重复字段、未勾选夹带、零值隐式清空或无变化的提交。
func validPatch(a *api.OrgApproval, n orgperiod.Node, fields []string, clearLeader bool) bool {
	name, leader := slices.Contains(fields, "name"), slices.Contains(fields, "leaderId")
	if !allowedPolicyUse("UPDATE", fields) && !sameFieldSet(fields, []string{"name", "leaderId"}) {
		return false
	}
	if name && (!orgText(a.Name) || !draftText(a.Name, 100) || a.Name == n.Name) || !name && a.Name != "" {
		return false
	}
	if !leader {
		return !clearLeader && a.LeaderId == 0
	}
	return clearLeader == (a.LeaderId == 0) && a.LeaderId != n.LeaderID
}

// riskIntent 结构变更在组织页仅预演，不接入直接保存。
func (x *orgRequest) riskIntent(a *api.OrgApproval) error {
	if len(x.intent.Fields) != 0 || x.intent.ClearLeader || !x.source.completeFacts() {
		return ErrConflict
	}
	if a.Action != "MOVE" {
		x.mask = []string{"status"}
	}
	return x.structure(a)
}
