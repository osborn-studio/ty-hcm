// 同一时点一次读取成员、账号、代次和有效绑定，保留重复行以拒绝歧义。
package scopeproof

import (
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// staffRow 候选只取姓名和身份依据，不读账户凭据。
type staffRow struct {
	ID       uint32     // 成员编号
	UserID   uint32     `json:"user_id"` // 账号
	EndAt    *time.Time `json:"end_at"`  // 成员截止
	Binding  int64      // 当前绑定
	Person   string     // 自然人
	Epoch    int64      // 账号代次
	Realname *string    // 显示姓名
}

// staff 同账号多成员或多绑定都导致多行，不能任取其一。
func (x *teamReader) staff() error {
	var rows []staffRow
	err := x.activeMembers().Where(membership.UserIDGT(0)).Select(membership.FieldID, membership.FieldUserID, membership.FieldEndAt).Modify(x.candidates).Scan(x.ctx, &rows)
	if err != nil {
		return err
	}
	counts := map[uint32]int{}
	for _, m := range rows {
		counts[m.UserID]++
	}
	// 空人员标识也参与计数，不能提前过滤而隐藏重复绑定。
	x.out.Members = map[uint32]*Colleague{}
	x.readers = map[int64]*reader{}
	for _, m := range rows {
		if counts[m.UserID] == 1 && m.Person != "" {
			x.member(m)
		}
	}
	return nil
}

// candidates 先限制同企业账号，只有启用、未锁定且代次有效的账号才可指派。
func (x *teamReader) candidates(q *sql.Selector) {
	u, e := sql.Table(user.Table), sql.Table(hcmaccountepoch.Table)
	q.Join(u).On(q.C(membership.FieldUserID), u.C(user.FieldID))
	q.Join(e).On(e.C(hcmaccountepoch.FieldID), u.C(user.FieldID))
	q.Where(sql.And(sql.EQ(u.C(user.FieldTenantID), x.k.TenantID), sql.IsNull(u.C(user.FieldDeletedAt)),
		sql.EQ(u.C(user.FieldStatus), user.StatusNormal), sql.GT(e.C(hcmaccountepoch.FieldVersion), 0),
		sql.Or(sql.IsNull(u.C(user.FieldLockedUntil)), sql.LTE(u.C(user.FieldLockedUntil), x.k.At))))
	q.AppendSelect(u.C(user.FieldRealname)).AppendSelectAs(e.C(hcmaccountepoch.FieldVersion), "epoch")
	b := x.bindingFacts(q)
	q.AppendSelectAs(b.C(hcmpersonbinding.FieldPersonKey), "person")
}

// member 每名候选独立保留账号代次与成员截止。
func (x *teamReader) member(m staffRow) {
	v := &Colleague{UserID: m.UserID, MembershipID: m.ID, BindingID: m.Binding, Person: m.Person}
	if m.Realname != nil {
		v.Name = *m.Realname
	}
	k := Key{TenantID: x.k.TenantID, BookID: x.k.BookID, UserID: m.UserID, MembershipID: m.ID, Epoch: m.Epoch, At: x.k.At}
	x.readers[int64(m.ID)] = &reader{ctx: x.ctx, db: x.db, k: k, binding: m.Binding, book: x.book, zone: x.bookZone(), organizations: x.organizations,
		end: earliest(time.Time{}, x.expiry, m.EndAt), roleNames: map[int64]string{}, roleEnds: map[int64]*time.Time{}, assignments: map[int64]*ent.HcmAssignment{}}
	x.out.Members[m.ID] = v
}
