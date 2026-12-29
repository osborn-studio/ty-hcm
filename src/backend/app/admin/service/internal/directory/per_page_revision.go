// 列表筛掉旧修订，保留核权和计数所需的全体当前单据。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// pageVersions 用已读原单的当前序号分组，避免在另一个时点重查原单。
func pageVersions(ids []int64, cases map[int64]*ent.HcmCase) predicate.HcmRevision {
	groups := map[int32][]int64{}
	for _, id := range ids {
		if c := cases[id]; c != nil {
			groups[c.CurrentNo] = append(groups[c.CurrentNo], id)
		}
	}
	// 缺少匹配原单时只返回空集。
	if len(groups) == 0 {
		return r.CaseIDIn()
	}
	var pairs []predicate.HcmRevision
	for no, keys := range groups {
		pairs = append(pairs, r.And(r.RevisionNo(no), r.CaseIDIn(keys...)))
	}
	return r.Or(pairs...)
}

// pageApprovalColumns 工作台需对冻结快照、当前步骤及历史受理逐项核验。
func pageApprovalColumns() []string {
	return []string{r.FieldID, r.FieldCaseID, r.FieldRevisionNo, r.FieldVersion, r.FieldPreviousID,
		r.FieldOwnerMemberID, r.FieldOwnerBindingID, r.FieldSubjectKey, r.FieldBusinessDate, r.FieldFormKey,
		r.FieldPayload, r.FieldFlowRuleID, r.FieldSnapshot, r.FieldSubmittedAt, r.FieldSubmitterBindingID,
		r.FieldAcceptNo, r.FieldApprovalState, r.FieldCurrentStep, r.FieldCreatedAt, r.FieldUpdatedAt, r.FieldTenantID, r.FieldBookID}
}
