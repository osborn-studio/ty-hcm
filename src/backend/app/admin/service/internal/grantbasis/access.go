// 统一核权在原账套事务内逐项验证来源。兼容期不依据缺少关联撤销原平台权限。
package grantbasis

import (
	"context"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
)

// Verified 只有受控安装在正式目录和整企清点都通过后才能写下验收记录。
const Verified = `event_code='PER_GRANTS_VERIFIED' AND object_key='0011' AND actor_key='PER_INSTALL'
 AND book_id IS NULL AND command_id IS NULL AND outcome='COMPLETED'`

// installed 还要证明当前数据库处于正式保护阶段，不能借恢复的事件或旧入口开关启用。
const installed = `EXISTS(SELECT FROM pg_constraint WHERE conrelid=to_regclass('hcm_per_grant_basis')
 AND conname='ck_basis7_link' AND convalidated)`

// Required 缺证的新授权只能在兼容阶段暂记待核。
func Required(ctx context.Context, db *ent.Client, tenant int64) (bool, error) {
	return db.HcmEvent.Query().Where(ev.TenantID(tenant), func(s *sql.Selector) {
		if s.Dialect() != dialect.Postgres {
			s.Where(sql.False())
			return
		}
		s.Where(sql.ExprP(Verified + " AND " + installed))
	}).Exist(ctx)
}

// Allowed 用于个人及批量授权投影。显式拒绝另由原拒绝链处理。
func Allowed(kind string, at time.Time) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if s.Dialect() != dialect.Postgres {
			return
		}
		s.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("(NOT (" + installed + " AND EXISTS (SELECT FROM hcm_event WHERE " + Verified + " AND tenant_id=").
				Ident(s.C("tenant_id")).WriteString(")) OR ")
			// 由原件类型固定表名、键名与获授权角色，业务值全部绑定。
			project(b, s, kind, at)
			b.WriteString(")")
		}))
	}
}

// Scope 使用分配的来源限制允许项，保留同角色的拒绝规则。
const Scope = "MEMBER_SCOPE"

// project 仅构造固定类别的原件投影，未知类别失效。
func project(b *sql.Builder, s *sql.Selector, kind string, at time.Time) {
	table, key, columns := "hcm_assignment", "id", "membership_id,binding_id"
	switch kind {
	case Scope:
		key, kind = "assignment_id", Assignment
	case Direct:
		table = "hcm_direct_grant"
		b.Ident(s.C("effect")).WriteString("='DENY' OR ")
	case Delegation:
		table, columns = "hcm_delegation", "delegate_member_id,delegate_binding_id"
	case Assignment:
	default:
		b.WriteString("false")
		return
	}
	// 只准受保护的首管沿用没有绑定的原批准。
	b.WriteString("EXISTS (SELECT FROM (SELECT tenant_id,book_id,id," + columns + ",").Arg(kind).WriteString("::text,").
		Arg(at).WriteString("::timestamptz FROM " + table + " AS src WHERE src.id=").Ident(s.C(key)).
		WriteString(") o(tenant_id,book_id,id,member_id,binding_id,kind,at) WHERE " + Qualified + " OR " + FirstAdmin + ")")
}
