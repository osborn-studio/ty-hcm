// Package scopeproof 仅回读已登录成员的数据范围，不代替具体业务的功能、字段或审批鉴权。
package scopeproof

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/orgscope"
)

// Key 的所有字段均来自已认证的会话和服务端时钟。
type Key struct {
	BookID       int64                            // 当前会话已选账套，旧装配为零。
	Choice       interface{ Current(int64) bool } // 整合模式在事务中复核是否仍为本人当前选择。
	TenantID     uint32                           // 企业
	UserID       uint32                           // 当前账号
	MembershipID uint32                           // 本次登录对应的成员关系
	Epoch        int64                            // 认证时的账号代次
	At           time.Time                        // 事务对应的核验时刻
}

// reader 只在同一次只读事务内有效。
type reader struct {
	direct        []*ent.HcmDirectGrant        // 当前身份的独立直授
	personal      []Row                        // 通过全部条件的直授范围
	denied        blocked                      // 角色与个人明确拒绝的并集
	ctx           context.Context              // 已核实会话的系统视图
	db            *ent.Client                  // 当前事务
	k             Key                          // 账号与成员
	binding       int64                        // 当前人员关联
	end           time.Time                    // 身份最早失效时刻
	expiry        *time.Time                   // 同次复核取得的企业失效时刻
	book          *ent.HcmBook                 // 唯一有效账套
	zone          *time.Location               // 当前读取期间核过的账套时区
	roleNames     map[int64]string             // 已启用角色
	roleEnds      map[int64]*time.Time         // 平台成员角色截止
	assignments   map[int64]*ent.HcmAssignment // 当前分配
	organizations *orgscope.View               // 企业组织历史和本次允许核验的账套映射
}

// loadOrganizations 本人范围与选账候选共用同一企业日历和归属变更。
func (s *reader) loadOrganizations(books []int64) error {
	q := orgscope.Query{TenantID: s.k.TenantID, At: s.k.At, Books: books}
	v, err := orgscope.Load(s.ctx, s.db, q)
	s.organizations = v
	return err
}

// subject 以同一个核验时刻读取身份和角色。任何一步不能确认均不展示。
func subject(ctx context.Context, db *ent.Client, k Key) (*reader, error) {
	s, err := principal(ctx, db, k)
	if err != nil || s == nil {
		return nil, err
	}
	if ok, err := s.selectBook(); err != nil || !ok {
		return nil, err
	}
	return s, nil
}

// principal 在同一事务中验证账号、人员及有效角色，供候选和单账套共用。
func principal(ctx context.Context, db *ent.Client, k Key) (*reader, error) {
	if db == nil || ctx == nil || !k.validPrincipal() {
		return nil, nil
	}
	s := &reader{ctx: ctx, db: db, k: k}
	if ok, err := s.verifyMember(true); err != nil || !ok {
		return nil, err
	}
	// 平台关系与具体分配分别检查。
	if err := s.loadDirect(); err != nil {
		return nil, err
	}
	if err := s.verifyRoles(); err != nil || len(s.roleNames) == 0 && len(s.direct) == 0 {
		return nil, err
	}
	return s, nil
}

// accountFacts 同一条成员查询内核实账号、代次和企业，登录与办理事务分别执行。
func (s *reader) accountFacts(q *sql.Selector) {
	u, e, t := sql.Table(user.Table), sql.Table(hcmaccountepoch.Table), sql.Table(tenant.Table)
	q.Join(u).On(q.C(membership.FieldUserID), u.C(user.FieldID))
	q.Join(e).On(e.C(hcmaccountepoch.FieldID), u.C(user.FieldID))
	q.Join(t).On(t.C(tenant.FieldID), q.C(membership.FieldTenantID))
	q.Where(sql.And(sql.EQ(u.C(user.FieldTenantID), s.k.TenantID), sql.IsNull(u.C(user.FieldDeletedAt)),
		sql.EQ(u.C(user.FieldStatus), user.StatusNormal), sql.EQ(e.C(hcmaccountepoch.FieldVersion), s.k.Epoch),
		sql.Or(sql.IsNull(u.C(user.FieldLockedUntil)), sql.LTE(u.C(user.FieldLockedUntil), s.k.At))))
	q.Where(sql.And(sql.EQ(t.C(tenant.FieldStatus), tenant.StatusOn), sql.IsNull(t.C(tenant.FieldDeletedAt)),
		sql.Or(sql.IsNull(t.C(tenant.FieldExpiredAt)), sql.GT(t.C(tenant.FieldExpiredAt), s.k.At))))
	q.AppendSelect(t.C(tenant.FieldExpiredAt))
}

// validPrincipal 只接受已登录会话提供的身份和代次。
func (k Key) validPrincipal() bool {
	return k.TenantID != 0 && k.UserID != 0 && k.MembershipID != 0 && k.Epoch > 0 && !k.At.IsZero()
}

// activeMembers 本人和团队使用同一成员有效期，仍在各自事务中重新读取。
func (s *reader) activeMembers() *ent.MembershipQuery {
	k := s.k
	return s.db.Membership.Query().Where(membership.TenantID(k.TenantID), membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(k.At)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(k.At)))
}

// verifyMember 团队入口只复核登录，个人还必须具有唯一绑定。
func (s *reader) verifyMember(withBinding bool) (bool, error) {
	var members []struct {
		ID        uint32     // 成员编号
		Binding   int64      // 个人实名绑定
		EndAt     *time.Time `json:"end_at"`     // 成员失效时刻
		ExpiredAt *time.Time `json:"expired_at"` // 企业失效时刻
	}
	q := s.activeMembers().Where(membership.UserID(s.k.UserID)).Limit(2).
		Select(membership.FieldID, membership.FieldEndAt).Modify(s.accountFacts)
	if withBinding {
		q.Modify(func(q *sql.Selector) { s.bindingFacts(q) })
	}
	// 不接受多条有效成员或绑定。
	if err := q.Scan(s.ctx, &members); err != nil || len(members) != 1 || members[0].ID != s.k.MembershipID {
		return false, err
	}
	s.binding, s.expiry = members[0].Binding, members[0].ExpiredAt
	s.end = earliest(time.Time{}, members[0].EndAt, s.expiry)
	return true, nil
}

// bindingFacts 使用未结束且已到生效时刻的绑定，保留歧义行。
func (s *reader) bindingFacts(q *sql.Selector) *sql.SelectTable {
	b := sql.Table(hcmpersonbinding.Table)
	q.Join(b).On(b.C(hcmpersonbinding.FieldUserID), q.C(membership.FieldUserID))
	q.Where(sql.And(sql.LTE(b.C(hcmpersonbinding.FieldBoundAt), s.k.At), sql.IsNull(b.C(hcmpersonbinding.FieldEndedAt))))
	q.SetDistinct(false).AppendSelectAs(b.C(hcmpersonbinding.FieldID), "binding")
	return b
}

// earliest 忽略没有设置的上限，找到实际最早截止时刻。
func earliest(end time.Time, times ...*time.Time) time.Time {
	// 调用处在读取有效范围前已检查过生效时间。
	for _, t := range times {
		if t != nil && !t.IsZero() && (end.IsZero() || t.Before(end)) {
			end = *t
		}
	}
	return end
}
