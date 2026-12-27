// 只在原单的核准用途内还原两种已经密封的发单记录，审批、本人和执行共用。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// decodeOffer 区分旧发单的安排对象与本人开户时的扁平密封件，不接受两者拼接。
func decodeOffer(raw []byte) (per.IssueTerms, error) {
	var shape map[string]json.RawMessage
	if json.Unmarshal(raw, &shape) != nil {
		return per.IssueTerms{}, errSecret
	}
	if shape["Arrangement"] != nil {
		var v per.IssueTerms
		if shape["Employment"] != nil || json.Unmarshal(raw, &v) != nil {
			return per.IssueTerms{}, errSecret
		}
		return v, nil
	}
	// 本人直接开户时密封的是完整核准安排。
	var v per.EntryOffer
	if json.Unmarshal(raw, &v) != nil || v.Supervisor == "" {
		return per.IssueTerms{}, errSecret
	}
	return normalizedOffer(v)
}

// normalizedOffer 只核对原件内部字段，实际岗位和上级资格在当前业务日重新核准。
func normalizedOffer(v per.EntryOffer) (per.IssueTerms, error) {
	c := per.EntryCatalog{Company: v.Company, Store: v.Store, Position: v.Position, Department: v.Department, Worksite: v.Worksite, Eligible: []string{v.Supervisor},
		PayGroup: v.PayGroup, Currency: v.Currency, Unit: v.Unit, CanExempt: v.Employment == "LABOR"}
	signed, err := v.EntryTerms.Resolve(c)
	if err != nil || signed != v {
		return per.IssueTerms{}, errSecret
	}
	relation := v.Employment
	if relation == "FULL" {
		relation = "FULL_TIME"
	}
	// 工资及免占原因留在受控安排，不进入申请摘要的显示字段。
	a := per.EntryArrangement{Company: v.Company, Store: fmt.Sprint(v.Store), Position: v.Position, Department: v.Department, Location: v.Worksite,
		Supervisor: v.Supervisor, Relation: relation, Start: v.Start, TrialUntil: v.ProbationEnd, PayAmount: v.Amount, PayUnit: v.Unit, Currency: v.Currency}
	return per.IssueTerms{Arrangement: a, PayGroup: v.PayGroup, Currency: v.Currency, Unit: v.Unit, NoTrial: v.NoProbation, Capacity: v.Seat, Reason: v.ExemptReason}, nil
}

// Approved 业务数据来自原密文。已装入修订的选择逐项核对，首次装入也要求公司、日期、门店一致。
func (q EntryCapacity) Approved(ctx context.Context, tx *ent.Tx, r SecretRepo) (per.IssueTerms, error) {
	if tx == nil || !q.heldOffer() {
		return per.IssueTerms{}, roles.ErrConflict
	}
	v, err := q.readOffer(ctx, tx, r)
	if err != nil {
		return per.IssueTerms{}, err
	}
	a := v.Arrangement
	if a.Company != q.Doc.CompanyKey || a.Store != fmt.Sprint(q.Doc.OrgID) || a.Start != q.Doc.EffectiveOn.Format(time.DateOnly) || !v.ValidCapacity() {
		return per.IssueTerms{}, roles.ErrConflict
	}
	// 已提供选择时四项必须齐全，无旧字段后备值。
	if (q.Position != "" || q.Group != "" || q.Relation != "" || q.Start != "") && !q.matches(v) {
		return per.IssueTerms{}, roles.ErrConflict
	}
	return v, nil
}

// heldOffer 选择的密封安排必须仍属于当前入职原单。
func (q EntryCapacity) heldOffer() bool {
	var refs EntryRefs
	return q.Doc != nil && q.Doc.Kind == "ENTRY" && q.Doc.EffectiveOn != nil && q.Offer > 0 && json.Unmarshal(q.Doc.Form, &refs) == nil && refs.Offer == q.Offer
}
