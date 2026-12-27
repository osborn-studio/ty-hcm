// 扩展现有审批取键集合。接手时历史审批和核对来源不能在锁内逆序补锁。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
)

// participantKeys 在统一账号阶段收齐原单及改期的全部历史经办、同名方与审批人。
func (s *PERApprovalScope) participantKeys(ctx context.Context, tx *ent.Tx) error {
	roles, err := tx.HcmPerInvolvement.Query().Where(i.TenantID(s.Tenant), i.RevisionIDIn(s.revisions...)).Order(ent.Asc(i.FieldID)).Select(i.FieldBindingID, i.FieldRoleBindingID).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range roles {
		s.bindings = append(s.bindings, r.BindingID, r.RoleBindingID)
	}
	return s.reviewKeys(ctx, tx)
}

// reviewKeys 取历史核对人的绑定和涉及的档案号。
func (s *PERApprovalScope) reviewKeys(ctx context.Context, tx *ent.Tx) error {
	rows, err := tx.HcmPerReview.Query().Where(v.TenantID(s.Tenant), v.RevisionIDIn(s.revisions...)).Order(ent.Asc(v.FieldID)).
		Select(v.FieldID, v.FieldBindingID, v.FieldCheckBindingID, v.FieldCandidateID).All(ctx)
	if err != nil {
		return err
	}
	// 同一复核的经办、核对人及候选人须一并纳入锁序。
	for _, r := range rows {
		s.reviews = append(s.reviews, r.ID)
		s.bindings = append(s.bindings, r.BindingID)
		if r.CheckBindingID != nil {
			s.bindings = append(s.bindings, *r.CheckBindingID)
		}
		if r.CandidateID != nil {
			s.people = append(s.people, *r.CandidateID)
		}
	}
	return s.reviewBindings(ctx, tx)
}

// reviewBindings 旧池关闭人同样须锁定平台身份。
func (s *PERApprovalScope) reviewBindings(ctx context.Context, tx *ent.Tx) error {
	if len(s.reviews) == 0 {
		return nil
	}
	rows, err := tx.HcmPerTaskPool.Query().Where(p.TenantID(s.Tenant), p.ReviewIDIn(s.reviews...), p.ClosedAtIsNil()).
		Order(ent.Asc(p.FieldID)).Select(p.FieldBindingID).All(ctx)
	for _, r := range rows {
		s.bindings = append(s.bindings, r.BindingID)
	}
	return err
}

// lockParticipants 锁现有参与、核对和来源后再进入占用阶段。尚不存在的行由企业锁保护。
func (s *PERApprovalScope) lockParticipants(ctx context.Context, tx *ent.Tx) error {
	_, err := tx.HcmPerInvolvement.Query().Where(i.TenantID(s.Tenant), i.RevisionIDIn(s.revisions...)).Order(ent.Asc(i.FieldID)).ForUpdate().IDs(ctx)
	if err != nil || len(s.reviews) == 0 {
		return err
	}
	_, err = tx.HcmPerReview.Query().Where(v.TenantID(s.Tenant), v.IDIn(s.reviews...)).Order(ent.Asc(v.FieldID)).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	_, err = tx.HcmPerTaskPool.Query().Where(p.TenantID(s.Tenant), p.ReviewIDIn(s.reviews...)).Order(ent.Asc(p.FieldID)).ForUpdate().IDs(ctx)
	return err
}
