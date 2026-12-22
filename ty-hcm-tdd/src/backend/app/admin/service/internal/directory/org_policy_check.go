// 只有独立政策和组织引用同时核清，才允许用当日直接保存路径。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// directRule 在模拟写入以前核对真实父链和当日已有下级。
func (x *orgRequest) directRule(ctx context.Context, a *api.OrgApproval) (orgPolicy, bool) {
	if a.EffectiveOn != x.today || x.source == nil || len(x.used) == 0 && x.source.Reviewer == x.key {
		return orgPolicy{}, false
	}
	nodes, err := orgperiod.At(x.rows, x.root, x.today)
	if err != nil {
		return orgPolicy{}, false
	}
	target := x.protectedTarget(nodes, a)
	path, err := orgperiod.Path(nodes, target)
	if err != nil {
		return orgPolicy{}, false
	}
	q := policyQuery{TenantID: x.Actor.TenantID, BookID: x.Actor.BookID, Path: path, At: x.Now, Actor: x.key, Action: a.Action, Fields: x.intent.Fields}
	p, ok := matchOrgPolicy(x.source.Policies, q)
	return p, ok && x.unprotected(ctx, target)
}

// hasChild 已停用或仅将来生效的组织不能作为当日已有下级。
func hasChild(nodes map[uint32]orgperiod.Node, parent uint32) bool {
	for _, n := range nodes {
		if n.ParentID == parent && n.Status == "ON" {
			return true
		}
	}
	return false
}

// completeFacts 缺失的来源无法证明不存在引用。
func (s *orgSource) completeFacts() bool {
	if s == nil {
		return false
	}
	f := s.Facts
	return f.Rules != nil && f.Assignments != nil && f.Postings != nil && f.References != nil && f.Costs != nil
}

// unprotected 同日政策不能越过在用规则、任职、预约、费用、岗位与授权。
func (x *orgRequest) unprotected(ctx context.Context, id uint32) bool {
	if !x.source.completeFacts() || x.source.inUse(map[uint32]string{id: x.today}) {
		return false
	}
	if x.reserved(id) {
		return false
	}
	q := orgactivation.Query{TenantID: x.Actor.TenantID, At: x.Now}
	if orgactivation.CanDisable(ctx, x.Tx.Client(), q, id) != nil {
		return false
	}
	return x.noRoutes(ctx, id) && x.noGrants(ctx, id)
}

// noRoutes 目标已有正式流程时保持独立审批，避免与已冻结申请并行发布。
func (x *orgRequest) noRoutes(ctx context.Context, id uint32) bool {
	keys := []string{}
	for _, act := range []string{"CREATE", "UPDATE", "MOVE", "MERGE", "DISABLE"} {
		keys = append(keys, workKey(act, id))
	}
	used, err := x.Tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(int64(x.Actor.TenantID)), hcmflowrule.RuleKeyIn(keys...)).Exist(ctx)
	return err == nil && !used
}

// acceptPolicy 政策保留自身来源编号、独立签认人和版本，不生成个人审批记录。
func (x *orgRequest) acceptPolicy(ctx context.Context, p orgPolicy) error {
	if !x.write {
		return errOrgTrial
	}
	if x.decision.Route != "DIRECT" {
		return ErrConflict
	}
	if err := x.user.Access.ReviewOrg(x.Actor, x.proof, true); err != nil {
		return err
	}
	x.review.Approval.ApprovalId = x.input.ApprovalId
	evidence := orgEvidence("POLICY", p.Version, p.Approver, p.Evidence, x.key, x.review.Approval.Reason)
	return x.publishEvidence(ctx, evidence)
}

// noGrants 按原稳定号检查当前及未来未撤销的角色范围与个人直授。
func (x *orgRequest) noGrants(ctx context.Context, id uint32) bool {
	tenant, key := int64(x.Actor.TenantID), fmt.Sprint(id)
	used, err := x.Tx.HcmMemberScope.Query().Where(hcmmemberscope.TenantID(tenant), hcmmemberscope.ScopeKey(key), hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.ValidUntilGT(x.Now)).Exist(ctx)
	if used || err != nil {
		return false
	}
	used, err = x.Tx.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(tenant), hcmdirectgrant.ScopeKey(key), hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.ValidUntilGT(x.Now)).Exist(ctx)
	return !used && err == nil
}

// protectedTarget 首个下级、根及非普通新增不适用政策。
func (x *orgRequest) protectedTarget(nodes map[uint32]orgperiod.Node, a *api.OrgApproval) uint32 {
	target := a.OrgId
	if a.Action == "CREATE" {
		if a.Kind != "DEPARTMENT" || a.LeaderId != 0 || !hasChild(nodes, a.ParentId) {
			return 0
		}
		target = a.ParentId
	} else if a.Action != "UPDATE" || target == x.root {
		return 0
	}
	return target
}

// reserved 识别预约、责任主体、已有外部核准。
func (x *orgRequest) reserved(id uint32) bool {
	for _, n := range x.rows {
		if (n.ID == id || n.ParentID == id) && n.From > x.today {
			return true
		}
	}
	for _, r := range x.source.Facts.Rules {
		if r.OrgID == id {
			return true
		}
	}
	for _, a := range x.approvals {
		if a.OrgId == id || a.MergeId == id || a.ParentId == id && a.Code == x.intent.Change.Code {
			return true
		}
	}
	return false
}
