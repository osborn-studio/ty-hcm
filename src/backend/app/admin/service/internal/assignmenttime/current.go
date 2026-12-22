// Package assignmenttime 统一登录、成员目录和本人查询的角色生效口径。
package assignmenttime

import (
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// Current 直接约束查询，确保分页、计数和角色名称使用同一时刻。账套传零时仅筛选候选角色。
func Current(at time.Time, book int64) predicate.MembershipRole {
	return func(s *sql.Selector) {
		status, start, end := s.C(membershiprole.FieldStatus), s.C(membershiprole.FieldStartAt), s.C(membershiprole.FieldEndAt)
		active := sql.EQ(status, membershiprole.StatusActive)
		scheduled := sql.And(sql.EQ(status, membershiprole.StatusPending), sql.NotNull(start), sql.LTE(start, at))
		// 保留尚未接入业务分配的基础角色，受保护管理员登入后仍由管理账套独立验权。
		legacy := sql.Not(sql.Exists(assignments(s)))
		if book == 0 {
			legacy = sql.Or(legacy, protectedAdmin(s))
		}
		s.Where(sql.And(sql.IsNull(s.C(membershiprole.FieldDeletedAt)),
			sql.Or(sql.IsNull(start), sql.LTE(start, at)), sql.Or(sql.IsNull(end), sql.GT(end, at)),
			sql.Or(sql.And(active, legacy), sql.And(sql.Or(sql.EQ(status, membershiprole.StatusActive), scheduled), effective(s, at, book)))))
	}
}

// assignments 匹配同企业的成员角色。查历史时不限定账套，避免其他账套的投影变成全局角色。
func assignments(s *sql.Selector) *sql.Selector {
	a := sql.Table(hcmassignment.Table)
	return sql.Select(a.C(hcmassignment.FieldID)).From(a).Where(sql.And(
		sql.ColumnsEQ(a.C(hcmassignment.FieldTenantID), s.C(membershiprole.FieldTenantID)),
		sql.ColumnsEQ(a.C(hcmassignment.FieldMembershipID), s.C(membershiprole.FieldMembershipID)),
		sql.ColumnsEQ(a.C(hcmassignment.FieldRoleID), s.C(membershiprole.FieldRoleID))))
}

// effective 必须存在覆盖当前时刻的同一条分配，合并后的平台时间窗不能填补中间空档。
func effective(s *sql.Selector, at time.Time, book int64) *sql.Predicate {
	q := assignments(s)
	revoked := q.C(hcmassignment.FieldRevokedAt)
	q.Where(sql.And(sql.LTE(q.C(hcmassignment.FieldValidFrom), at), sql.GT(q.C(hcmassignment.FieldValidUntil), at),
		sql.Or(sql.IsNull(revoked), sql.GT(revoked, at))))
	if book > 0 {
		q.Where(sql.EQ(q.C(hcmassignment.FieldBookID), book))
	}
	return sql.Exists(q)
}

// protectedAdmin 保留受限登录的识别条件，管理分配失效时仍需显示未分配状态。
func protectedAdmin(s *sql.Selector) *sql.Predicate {
	r := sql.Table(role.Table)
	return sql.Exists(sql.Select(r.C(role.FieldID)).From(r).Where(sql.And(
		sql.ColumnsEQ(r.C(role.FieldID), s.C(membershiprole.FieldRoleID)),
		sql.ColumnsEQ(r.C(role.FieldTenantID), s.C(membershiprole.FieldTenantID)),
		sql.EQ(r.C(role.FieldCode), "platform:admin"), sql.EQ(r.C(role.FieldIsProtected), true))))
}
