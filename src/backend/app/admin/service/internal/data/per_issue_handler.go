// 登记已受理的发单使用公共原单排他和经办凭据，不重复创建另一份办理稿。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// reserveEntry 首发取得在办并按本次修订记录经办，登记重放不会再次调用。
func (v EntryIssue) reserveEntry(ctx context.Context, tx *ent.Tx) error {
	a := v.Registration
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(a.Tenant)), d.BookID(a.Book), d.CaseID(a.Case), d.RevisionID(v.Revision)).Only(ctx)
	if err != nil {
		return err
	}
	owner, err := v.handler(ctx, tx)
	if err != nil {
		return err
	}
	// 与原办理流程共用稳定业务键，不按登录名或请求号排他。
	if err = perstore.ReserveDocket(ctx, tx, row); err != nil {
		return err
	}
	p := perstore.DocketParticipant{Docket: row, CommandID: a.Command, Actor: owner, Role: "HANDLER"}
	return p.Add(ctx, tx)
}

// handler 由实际成员核对本次绑定，不以登记人姓名或请求中的身份作证。
func (v EntryIssue) handler(ctx context.Context, tx *ent.Tx) (flow.Actor, error) {
	a := v.Registration
	member, err := tx.Membership.Query().Where(m.TenantID(a.Tenant), m.ID(a.Issuer), m.UserIDGT(0), m.StatusEQ(m.StatusActive), m.DeletedAtIsNil(),
		m.Or(m.StartAtIsNil(), m.StartAtLTE(a.At)), m.Or(m.EndAtIsNil(), m.EndAtGT(a.At))).Only(ctx)
	if err != nil {
		return flow.Actor{}, err
	}
	row, err := tx.HcmPersonBinding.Query().Where(b.ID(v.Binding), b.UserID(int64(*member.UserID)), b.EndedAtIsNil(), b.BoundAtLTE(a.At)).Only(ctx)
	if err != nil {
		return flow.Actor{}, err
	}
	// 本人不能充当经办。
	if row.PersonKey == a.Subject {
		return flow.Actor{}, roles.ErrForbidden
	}
	return flow.Actor{MemberID: a.Issuer, BindingID: v.Binding, PersonKey: row.PersonKey}, nil
}
