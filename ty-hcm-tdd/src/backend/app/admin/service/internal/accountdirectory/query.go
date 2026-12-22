// 账号目录先在数据库内过滤和分页，避免逐账号探测范围。
package accountdirectory

import (
	"context"
	"strconv"
	"strings"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// baseQuery 核对启用账套后建立账号过滤查询。
func baseQuery(ctx context.Context, db *ent.Client, req request) (*ent.UserQuery, error) {
	scope := req.scope
	ok, err := db.HcmBook.Query().Where(hcmbook.ID(scope.BookID), hcmbook.TenantID(int64(scope.TenantID)), hcmbook.Status("ENABLED")).Exist(ctx)
	// 账套读取失败时不退化为其他范围。
	if err != nil {
		return nil, err
	}
	// 停用或异企账套统一视为非法范围。
	if !ok {
		return nil, ErrInvalid
	}
	q := db.User.Query().Where(user.TenantID(scope.TenantID), user.DeletedAtIsNil(),
		user.StatusIn(user.StatusNormal, user.StatusDisabled), currentMember(scope), currentEpoch(),
		singleEnterprise(scope), bookRelation(scope, true, false))
	applyFilter(q, req)
	return q, applyOwnership(ctx, db, q, scope)
}

// applyOwnership 多账套企业的未分配账号必须具有本账套归属证据。
func applyOwnership(ctx context.Context, db *ent.Client, q *ent.UserQuery, scope Scope) error {
	// 全企业管理人按企业成员关系管理账号，无需额外的当前账套创建记录。
	if scope.Shared {
		return nil
	}
	books, err := db.HcmBook.Query().Where(hcmbook.TenantID(int64(scope.TenantID)), hcmbook.Status("ENABLED")).Count(ctx)
	// 单账套可直接管理未分配成员，读取失败则交给调用方。
	if err != nil || books <= 1 {
		return err
	}
	ids, err := accountEventIDs(ctx, db, scope)
	// 归属证据读取失败时不返回账号。
	if err != nil {
		return err
	}
	q.Where(user.Or(user.IDIn(ids...), bookRelation(scope, false, true)))
	return nil
}

// accountEventIDs 批量读取本账套已完成的账号创建及管理依据。
func accountEventIDs(ctx context.Context, db *ent.Client, scope Scope) ([]uint32, error) {
	events, err := db.HcmEvent.Query().Where(hcmevent.TenantID(int64(scope.TenantID)), hcmevent.BookID(scope.BookID),
		hcmevent.EventCodeHasPrefix("ACCOUNT_"), hcmevent.Outcome("COMPLETED")).Select(hcmevent.FieldObjectKey).All(ctx)
	// 事件查询失败时不把缺失证据当作无归属。
	if err != nil {
		return nil, err
	}
	ids := make([]uint32, 0, len(events))
	// 只接受 account 加十进制账号标识的规范对象键。
	for _, event := range events {
		// 忽略不属于规范账号对象的事件键。
		if id, ok := eventAccountID(event.ObjectKey); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// eventAccountID 严格解析账号事件对象键。
func eventAccountID(key string) (uint32, bool) {
	// 非账号前缀不能证明账号归属。
	if !strings.HasPrefix(key, "account:") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(key, "account:"), 10, 32)
	return uint32(id), err == nil && id > 0
}

// bookRelation 选择或排除指定账套内当前及预约的分配、委托账号。
func bookRelation(scope Scope, other, present bool) predicate.User {
	return func(s *sql.Selector) {
		assignments, delegations := assignmentUsers(scope, other), delegationUsers(scope, other)
		// 归属判定接受本账套任一分配或委托。
		if present {
			s.Where(sql.Or(sql.In(s.C(user.FieldID), assignments), sql.In(s.C(user.FieldID), delegations)))
			return
		}
		s.Where(sql.And(sql.NotIn(s.C(user.FieldID), assignments), sql.NotIn(s.C(user.FieldID), delegations)))
	}
}

// relationScope 单账管理只允许本账套，共享管理排除企业不符、账套缺失或未启用的关系。
func relationScope(scope Scope, other bool, tenant, book string) *sql.Predicate {
	// 共享详情只做排除判定，服务端已核准当前企业所有启用账套。
	if scope.Shared {
		b := sql.Table(hcmbook.Table)
		enabled := sql.Select(b.C(hcmbook.FieldID)).From(b).Where(sql.And(
			sql.EQ(b.C(hcmbook.FieldTenantID), int64(scope.TenantID)), sql.EQ(b.C(hcmbook.FieldStatus), "ENABLED"),
		))
		return sql.Or(sql.NEQ(tenant, int64(scope.TenantID)), sql.NotIn(book, enabled))
	}
	match := sql.EQ(book, scope.BookID)
	// 单账排除判定只查找同企业其他账套。
	if other {
		match = sql.NEQ(book, scope.BookID)
	}
	return sql.And(sql.EQ(tenant, int64(scope.TenantID)), match)
}

// assignmentUsers 选择具有匹配账套有效或预约分配的成员账号。
func assignmentUsers(scope Scope, other bool) *sql.Selector {
	a := sql.Table(hcmassignment.Table)
	members := sql.Select(a.C(hcmassignment.FieldMembershipID)).From(a).Where(sql.And(
		relationScope(scope, other, a.C(hcmassignment.FieldTenantID), a.C(hcmassignment.FieldBookID)),
		sql.GT(a.C(hcmassignment.FieldValidUntil), scope.At),
		sql.Or(sql.IsNull(a.C(hcmassignment.FieldRevokedAt)), sql.GT(a.C(hcmassignment.FieldRevokedAt), scope.At)),
	))
	return memberUsers(members)
}

// delegationUsers 选择作为匹配账套委托或受托方的成员账号。
func delegationUsers(scope Scope, other bool) *sql.Selector {
	d, m := sql.Table(hcmdelegation.Table), sql.Table(membership.Table)
	conditions := sql.And(
		relationScope(scope, other, d.C(hcmdelegation.FieldTenantID), d.C(hcmdelegation.FieldBookID)),
		sql.GT(d.C(hcmdelegation.FieldValidUntil), scope.At),
		sql.Or(sql.IsNull(d.C(hcmdelegation.FieldRevokedAt)), sql.GT(d.C(hcmdelegation.FieldRevokedAt), scope.At)),
	)
	principal := sql.Select(d.C(hcmdelegation.FieldPrincipalMemberID)).From(d).Where(conditions)
	delegate := sql.Select(d.C(hcmdelegation.FieldDelegateMemberID)).From(d).Where(conditions)
	return sql.Select(m.C(membership.FieldUserID)).From(m).Where(sql.Or(
		sql.In(m.C(membership.FieldID), principal), sql.In(m.C(membership.FieldID), delegate),
	))
}

// memberUsers 将成员标识子查询映射为账号标识。
func memberUsers(members *sql.Selector) *sql.Selector {
	m := sql.Table(membership.Table)
	return sql.Select(m.C(membership.FieldUserID)).From(m).Where(sql.In(m.C(membership.FieldID), members))
}

// currentMember 只选择同企业当前有效的 ACTIVE 成员账号。
func currentMember(scope Scope) predicate.User {
	return func(s *sql.Selector) {
		m := sql.Table(membership.Table)
		sub := sql.Select(m.C(membership.FieldUserID)).From(m).Where(sql.And(
			sql.EQ(m.C(membership.FieldTenantID), int64(scope.TenantID)), sql.IsNull(m.C(membership.FieldDeletedAt)),
			sql.EQ(m.C(membership.FieldStatus), membership.StatusActive),
			sql.Or(sql.IsNull(m.C(membership.FieldStartAt)), sql.LTE(m.C(membership.FieldStartAt), scope.At)),
			sql.Or(sql.IsNull(m.C(membership.FieldEndAt)), sql.GT(m.C(membership.FieldEndAt), scope.At)),
		)).GroupBy(m.C(membership.FieldUserID)).Having(sql.EQ(sql.Count(m.C(membership.FieldID)), 1))
		s.Where(sql.In(s.C(user.FieldID), sub))
	}
}

// currentEpoch 要求账号具备明确的正数失效版本。
func currentEpoch() predicate.User {
	return func(s *sql.Selector) {
		e := sql.Table(hcmaccountepoch.Table)
		sub := sql.Select(hcmaccountepoch.FieldID).From(e).Where(sql.GT(e.C(hcmaccountepoch.FieldVersion), 0))
		s.Where(sql.In(s.C(user.FieldID), sub))
	}
}

// singleEnterprise 排除仍关联其他企业成员的账号，避免跨企业管理。
func singleEnterprise(scope Scope) predicate.User {
	return func(s *sql.Selector) {
		m := sql.Table(membership.Table)
		sub := sql.Select(m.C(membership.FieldUserID)).From(m).Where(sql.And(
			sql.NEQ(m.C(membership.FieldTenantID), int64(scope.TenantID)), sql.IsNull(m.C(membership.FieldDeletedAt)),
		))
		s.Where(sql.NotIn(s.C(user.FieldID), sub))
	}
}

// applyFilter 将文本、状态、角色及可选单账号条件下推到 SQL。
func applyFilter(q *ent.UserQuery, req request) {
	f, id, scope := req.filter, req.userID, req.scope
	// 详情查询附加单账号条件。
	if id > 0 {
		q.Where(user.ID(id))
	}
	// 文本同时匹配登录名和真实姓名。
	if f.Query != "" {
		q.Where(user.Or(user.UsernameContains(f.Query), user.RealnameContains(f.Query)))
	}
	// 状态筛选沿用已校验的账号状态。
	if f.Status != "" {
		q.Where(user.StatusEQ(user.Status(f.Status)))
	}
	// 角色筛选要求三段关系均有效。
	if f.RoleID > 0 {
		q.Where(withValidRole(scope, f.RoleID))
	}
}

// withValidRole 要求成员关联、平台角色和企业扩展同时有效。
func withValidRole(scope Scope, roleID uint32) predicate.User {
	return func(s *sql.Selector) {
		m, mr := sql.Table(membership.Table), sql.Table(membershiprole.Table)
		links := sql.Select(mr.C(membershiprole.FieldMembershipID)).From(mr).Where(sql.And(
			sql.EQ(mr.C(membershiprole.FieldTenantID), int64(scope.TenantID)), sql.EQ(mr.C(membershiprole.FieldRoleID), roleID),
			sql.In(mr.C(membershiprole.FieldRoleID), enabledRoles(scope)), sql.In(mr.C(membershiprole.FieldRoleID), enabledProfiles(scope)),
		))
		assignmenttime.Current(scope.At, scope.BookID)(links)
		users := sql.Select(m.C(membership.FieldUserID)).From(m).Where(sql.In(m.C(membership.FieldID), links))
		s.Where(sql.In(s.C(user.FieldID), users))
	}
}

// enabledRoles 选择本企业未删除且开启的平台角色。
func enabledRoles(scope Scope) *sql.Selector {
	r := sql.Table(role.Table)
	return sql.Select(r.C(role.FieldID)).From(r).Where(sql.And(
		sql.EQ(r.C(role.FieldTenantID), int64(scope.TenantID)), sql.IsNull(r.C(role.FieldDeletedAt)), sql.EQ(r.C(role.FieldStatus), role.StatusOn),
	))
}

// enabledProfiles 选择本企业启用且未归档的角色扩展。
func enabledProfiles(scope Scope) *sql.Selector {
	p := sql.Table(hcmroleprofile.Table)
	return sql.Select(hcmroleprofile.FieldID).From(p).Where(sql.And(
		sql.EQ(p.C(hcmroleprofile.FieldTenantID), int64(scope.TenantID)), sql.EQ(p.C(hcmroleprofile.FieldState), "ENABLED"),
		sql.IsNull(p.C(hcmroleprofile.FieldArchivedAt)),
	))
}

// readPage 用同一过滤查询计数，再按账号标识稳定分页。
func readPage(ctx context.Context, q *ent.UserQuery, f Filter) ([]*ent.User, int64, error) {
	total, err := q.Clone().Count(ctx)
	// 过滤计数失败时不查询当前页。
	if err != nil {
		return nil, 0, err
	}
	offset := int(f.Page-1) * int(f.PageSize)
	users, err := q.Order(ent.Asc(user.FieldID)).Offset(offset).Limit(int(f.PageSize)).
		Select(user.FieldID, user.FieldUsername, user.FieldRealname, user.FieldStatus).All(ctx)
	return users, int64(total), err
}
