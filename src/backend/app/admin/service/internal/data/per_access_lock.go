// 雇佣清退涉及的成员未必是员工本人。锁前一次发现全部直接授权、分配和委托双方。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
)

// accessAccounts 按雇佣的有效来源查真实授权编号，分表核查以免同号误认。
func (s *PERApprovalScope) accessAccounts(ctx context.Context, tx *ent.Tx) error {
	if len(s.employments) == 0 {
		return nil
	}
	// PostgreSQL 的 CURRENT_TIMESTAMP 固定为事务起点。两轮发现都预锁预约结束的来源，锁内再按实际时刻判断。
	rows, err := tx.HcmPerAccessLink.Query().Where(l.TenantID(s.Tenant), l.EmploymentIDIn(s.employments...), func(q *sql.Selector) {
		q.Where(sql.Or(sql.IsNull(q.C(l.FieldEndedAt)), sql.GT(q.C(l.FieldEndedAt), sql.Expr("CURRENT_TIMESTAMP"))))
	}).
		Select(l.FieldKind, l.FieldGrantRowID).All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	// 类型和编号共同标识来源。
	ids := map[string][]int64{}
	for _, r := range rows {
		ids[r.Kind] = append(ids[r.Kind], r.GrantRowID)
	}
	if err = s.grantMembers(ctx, tx, ids); err != nil {
		return err
	}
	return s.delegateMembers(ctx, tx, ids["DELEGATION"])
}

// delegateMembers 原委托和受托人都可能需要失效会话。
func (s *PERApprovalScope) delegateMembers(ctx context.Context, tx *ent.Tx, ids []int64) error {
	delegates, err := tx.HcmDelegation.Query().Where(g.TenantID(s.Tenant), g.IDIn(ids...)).Order(ent.Asc(g.FieldID)).
		Select(g.FieldPrincipalMemberID, g.FieldDelegateMemberID).All(ctx)
	for _, r := range delegates {
		s.members = append(s.members, uint32(r.PrincipalMemberID), uint32(r.DelegateMemberID))
	}
	return err
}

// grantMembers 身份取自授权记录，未开通账号的员工不虚构绑定。
func (s *PERApprovalScope) grantMembers(ctx context.Context, tx *ent.Tx, ids map[string][]int64) error {
	rows, err := tx.HcmAssignment.Query().Where(a.TenantID(s.Tenant), a.IDIn(ids["ASSIGNMENT"]...)).Order(ent.Asc(a.FieldID)).
		Select(a.FieldMembershipID).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		s.members = append(s.members, uint32(r.MembershipID))
	}
	// 直授可能与角色分配由不同成员持有。
	direct, err := tx.HcmDirectGrant.Query().Where(d.TenantID(s.Tenant), d.IDIn(ids["DIRECT_GRANT"]...)).Order(ent.Asc(d.FieldID)).
		Select(d.FieldMembershipID).All(ctx)
	for _, r := range direct {
		s.members = append(s.members, uint32(r.MembershipID))
	}
	return err
}

// addMembers 按成员稳定次序批量查账号，权限有效性由原业务锁内再次审核。
func (s *PERApprovalScope) addMembers(ctx context.Context, tx *ent.Tx, users []uint32) ([]uint32, error) {
	if len(s.members) == 0 {
		return users, nil
	}
	rows, err := tx.Membership.Query().Where(m.TenantID(uint32(s.Tenant)), m.IDIn(s.members...)).Order(ent.Asc(m.FieldID)).Select(m.FieldUserID).All(ctx)
	for _, row := range rows {
		if row.UserID != nil {
			users = append(users, *row.UserID)
		}
	}
	return users, err
}
