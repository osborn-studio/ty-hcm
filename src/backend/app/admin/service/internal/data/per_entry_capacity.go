// 发单与送审、到岗共用已核准安排。只传递免占引用，说明在原企业的资料仓储内处理。
package data

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryCapacity 定位本次原单获准的岗位与用工安排，不接收明文免占原因。
type EntryCapacity struct {
	Doc      *ent.HcmPerDocket // 当前锁内原单
	Offer    int64             // 本次发单的密封安排
	Relation string            // 草稿的用工类型
	Position string            // 实际核准岗位
	Group    string            // 工资组
	Start    string            // 入职业务日
}

// Exemption 仅准许同一原单核准的劳务免占，原单外不带出原因。
func (q EntryCapacity) Exemption(ctx context.Context, tx *ent.Tx, r SecretRepo) (int64, error) {
	v, err := q.terms(ctx, tx, r)
	if err != nil || v.Capacity != "EXEMPT" {
		return 0, err
	}
	if err = r.EntryMaterials(q.Doc.TenantID, "EXEMPT_REASON"); err != nil {
		return 0, err
	}
	return q.Offer, nil
}

// PrepareReason 原单仍在办理时锁定核准安排，人员建档后只允许在同一事务密封其免占说明。
func (q EntryCapacity) PrepareReason(ctx context.Context, tx *ent.Tx, r SecretRepo, command int64) (func(int64) (*int64, error), error) {
	v, err := q.terms(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if v.Capacity != "EXEMPT" || command <= 0 {
		return nil, roles.ErrConflict
	}
	// 只携带已核准的用途和说明，调用方不能替换原文或切换事务。
	use := issuedUse(q.Doc, command, "EXEMPT_REASON")
	reason := v.Reason
	return func(person int64) (*int64, error) {
		if person <= 0 || use.Person != 0 && use.Person != person {
			return nil, roles.ErrConflict
		}
		use.Person = person
		return r.writeExemptReason(ctx, tx, use, reason)
	}, nil
}

// writeExemptReason 免占说明单独密封，工资安排整件不能作为说明引用。
func (r SecretRepo) writeExemptReason(ctx context.Context, tx *ent.Tx, use SecretUse, reason string) (*int64, error) {
	body := []byte(reason)
	defer clear(body)
	ref, err := r.Write(ctx, tx, SecretWrite{Use: use, Item: "EXEMPT_REASON", Plain: body})
	if err != nil {
		return nil, err
	}
	return &ref.ID, nil
}

// terms 旧核准单可能未保存字段清单，仍要逐项匹配发单选择。
func (q EntryCapacity) terms(ctx context.Context, tx *ent.Tx, r SecretRepo) (per.IssueTerms, error) {
	v, err := q.readOffer(ctx, tx, r)
	if err != nil {
		return per.IssueTerms{}, err
	}
	if !v.ValidCapacity() || !q.matches(v) {
		return per.IssueTerms{}, roles.ErrConflict
	}
	return v, nil
}

// readOffer 用途与密文都必须仍可读取。
func (q EntryCapacity) readOffer(ctx context.Context, tx *ent.Tx, r SecretRepo) (per.IssueTerms, error) {
	var v per.IssueTerms
	if err := r.EntryMaterials(q.Doc.TenantID, "OFFER"); err != nil {
		return v, err
	}
	row, err := q.lockedOffer(ctx, tx, r)
	if err != nil {
		return v, err
	}
	body, err := r.Keys.verify(row)
	defer clear(body)
	if err != nil {
		return per.IssueTerms{}, roles.ErrConflict
	}
	return decodeOffer(body)
}

// lockedOffer 对应同一企业、原单、本人和独立保留用途，失效或被换版的引用一律拒绝。
func (q EntryCapacity) lockedOffer(ctx context.Context, tx *ent.Tx, r SecretRepo) (*ent.HcmPerSecret, error) {
	d := q.Doc
	use, err := offerUse(ctx, tx.Client(), d, q.Offer)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, roles.ErrConflict
		}
		return nil, err
	}
	// 原件与发起记录在同一企业及原单，不能挪用另一人的原因。
	row, err := tx.HcmPerSecret.Query().Where(s.ID(q.Offer), s.TenantID(d.TenantID), s.CaseID(d.CaseID), s.Item("OFFER"), s.PurgedAtIsNil()).ForShare().Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, roles.ErrConflict
		}
		return nil, err
	}
	req := SecretRead{Ref: reference(row), Scope: use.ScopeKey, Book: d.BookID}
	if _, err = r.Uses.current(ctx, tx, req); err != nil {
		return nil, err
	}
	return row, nil
}

// matches 避免另一岗位、工作日或雇主借用免占安排。
func (q EntryCapacity) matches(v per.IssueTerms) bool {
	a := v.Arrangement
	return a.Company == q.Doc.CompanyKey && a.Store == fmt.Sprint(q.Doc.OrgID) && a.Relation == q.Relation && a.Position == q.Position && a.Start == q.Start && v.PayGroup == q.Group
}
