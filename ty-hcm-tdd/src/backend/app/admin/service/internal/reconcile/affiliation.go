// 复用目录的企业、成员和组织稳定编号，在冻结快照内核对成员的实际岗位归属。
package reconcile

import (
	"context"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// affiliationConflicts 在一条合并查询内批量核对组织上级、岗位所属和成员当前归属。
func affiliationConflicts(ctx context.Context, db *ent.Client) ([]Key, error) {
	q := memberReferences(time.Now().UTC())
	// 岗位所属和组织上级均指向本企业的组织。根组织没有上级。
	p, o := directoryRows(position.Table), directoryRows(orgunit.Table)
	p.Where(missingReference(p, position.FieldOrgUnitID, orgunit.Table))
	o.Where(sql.And(sql.NotNull(o.C(orgunit.FieldParentID)), missingReference(o, orgunit.FieldParentID, orgunit.Table)))
	q.UnionAll(p).UnionAll(o)
	// 只读出稳定编号，查询失败不能解释为无冲突。
	var keys []Key
	err := db.Tenant.Query().Modify(func(s *sql.Selector) {
		s.Select("table", "id").From(q.As("directory_conflicts"))
	}).Scan(ctx, &keys)
	return keys, err
}

// memberReferences 组织、岗位、角色的关联主体及引用目标都须属于同一企业。
func memberReferences(now time.Time) *sql.Selector {
	j, m, r := directoryRows(membershipposition.Table), directoryRows(membershiporgunit.Table), directoryRows(membershiprole.Table)
	// 分别按岗位和组织核对，两个关联的成员编号相同也不能替代成员所属企业检查。
	j.Where(sql.And(currentLink(j, now), sql.Or(missingMember(j), sql.NotExists(matchingOrg(j, now)))))
	m.Where(sql.And(currentLink(m, now), sql.Or(missingMember(m), missingReference(m, membershiporgunit.FieldOrgUnitID, orgunit.Table))))
	// 当前与已预约的成员角色均须本企业拥有，不以账套分配的存在为前提。
	r.Where(sql.And(sql.In(r.C(membershiprole.FieldStatus), membershiprole.StatusActive, membershiprole.StatusPending),
		sql.Or(missingMember(r), missingReference(r, membershiprole.FieldRoleID, role.Table))))
	// 成员和所属账号必须指向同一企业，防止整组关联被统一接到另一企业。
	person := directoryRows(membership.Table)
	person.Where(sql.Or(missingReference(person, membership.FieldUserID, user.Table), legacyMismatch(person)))
	return j.UnionAll(m).UnionAll(r).UnionAll(person)
}

// legacyMismatch 原单归属字段允许为空。若仍在使用，两项均存在时岗位必须属于所填组织。
func legacyMismatch(s *sql.Selector) *sql.Predicate {
	org, job := s.C(membership.FieldOrgUnitID), s.C(membership.FieldPositionID)
	q := reference(s, membership.FieldPositionID, position.Table)
	q.Where(sql.And(sql.EQ(q.C(position.FieldStatus), position.StatusOn),
		sql.Or(sql.IsNull(org), sql.ColumnsEQ(q.C(position.FieldOrgUnitID), org))))
	// 独立关联不替代原成员字段的核对，也不从单项字段反推另一项。
	return sql.And(sql.EQ(s.C(membership.FieldStatus), membership.StatusActive), sql.Or(
		sql.And(sql.NotNull(org), missingReference(s, membership.FieldOrgUnitID, orgunit.Table)),
		sql.And(sql.NotNull(job), sql.NotExists(q))))
}

// missingMember 三类成员关系共享的成员编号必须在本租户中有效。
func missingMember(s *sql.Selector) *sql.Predicate {
	return missingReference(s, membershiporgunit.FieldMembershipID, membership.Table)
}

// currentLink 两类成员关联沿用目录的有效区间，生效时刻包含，截止时刻不包含。
func currentLink(s *sql.Selector, now time.Time) *sql.Predicate {
	start, end := s.C(membershiporgunit.FieldStartAt), s.C(membershiporgunit.FieldEndAt)
	return sql.And(sql.IsNull(s.C(membershiporgunit.FieldDeletedAt)), sql.EQ(s.C(membershiporgunit.FieldStatus), membershiporgunit.StatusActive),
		sql.Or(sql.IsNull(start), sql.LTE(start, now)), sql.Or(sql.IsNull(end), sql.GT(end, now)))
}

// matchingOrg 任意一条同企业同成员的有效组织关联均可承接该岗位。
func matchingOrg(s *sql.Selector, now time.Time) *sql.Selector {
	p := sql.Table(position.Table).As("job")
	m := sql.Table(membershiporgunit.Table).As("assigned")
	q := sql.Select(m.C(membershiporgunit.FieldID)).From(m).Join(p).On(m.C(membershiporgunit.FieldOrgUnitID), p.C(position.FieldOrgUnitID))
	// 岗位与组织不能由其他企业或其他成员的同名记录补足。
	return q.Where(sql.And(currentLink(q, now), sql.IsNull(p.C(position.FieldDeletedAt)), sql.EQ(p.C(position.FieldStatus), position.StatusOn),
		sql.ColumnsEQ(p.C(position.FieldID), s.C(membershipposition.FieldPositionID)),
		sql.ColumnsEQ(p.C(position.FieldTenantID), s.C(membershipposition.FieldTenantID)),
		sql.ColumnsEQ(m.C(membershiporgunit.FieldTenantID), s.C(membershipposition.FieldTenantID)),
		sql.ColumnsEQ(m.C(membershiporgunit.FieldMembershipID), s.C(membershipposition.FieldMembershipID))))
}

// directoryRows 表名来自 Ent 元数据，按目录通用字段过滤软删除，只输出定位键。
func directoryRows(table string) *sql.Selector {
	b := sql.Dialect(dialect.Postgres)
	row := b.Table(table).As("src")
	return b.Select().From(row).Where(sql.IsNull(row.C(orgunit.FieldDeletedAt))).
		AppendSelectExprAs(sql.ExprFunc(func(b *sql.Builder) { b.Arg(table) }), "table").
		AppendSelectExprAs(sql.ExprFunc(func(b *sql.Builder) { b.Ident(row.C(orgunit.FieldID)) }), "id")
}

// missingReference 同名通用字段来自 Ent 目录模型。外部企业或已删除的对象不能承接归属。
func missingReference(s *sql.Selector, column, table string) *sql.Predicate {
	return sql.NotExists(reference(s, column, table))
}

// reference 供目录关联与原单归属字段复用同一租户边界。
func reference(s *sql.Selector, column, table string) *sql.Selector {
	o := sql.Table(table).As("owner")
	q := sql.Select(o.C(orgunit.FieldID)).From(o).Where(sql.And(
		sql.IsNull(o.C(orgunit.FieldDeletedAt)), sql.ColumnsEQ(o.C(orgunit.FieldID), s.C(column)),
		sql.ColumnsEQ(o.C(orgunit.FieldTenantID), s.C(orgunit.FieldTenantID))))
	// 仅停用的下级组织或停用岗位可保留停用组织。有效成员关联也必须指向启用组织。
	if table == orgunit.Table {
		q.Where(sql.Or(sql.EQ(o.C(orgunit.FieldStatus), orgunit.StatusOn), sql.EQ(s.C(orgunit.FieldStatus), orgunit.StatusOff)))
	}
	return q
}
