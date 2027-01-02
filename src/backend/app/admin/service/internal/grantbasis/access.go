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

// Verified 只有受控安装在正式目录和整企清点都通过后，或者在正式目录上开通全新企业时，才能写下验收记录。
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
			b.WriteString("(")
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
		WriteString(") o(tenant_id,book_id,id,member_id,binding_id,kind,at) WHERE " + accessDecision + ")")
}

// verifiedTenant 同时核对正式保护和本企业的安装验收，不以其他企业的验收代替。
const verifiedTenant = installed + " AND EXISTS (SELECT FROM hcm_event WHERE " + Verified + " AND tenant_id="

// Inventory 按业务表的企业筛选已验收或待验收的记录，避免未验收任务占满处理批次。
func Inventory(verified bool) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if s.Dialect() != dialect.Postgres {
			s.Where(sql.ExprP("?", !verified))
			return
		}
		s.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("(" + verifiedTenant).Ident(s.C("tenant_id")).WriteString(")) = ").Arg(verified)
		}))
	}
}

// accessDecision 正式企业照常核权。兼容期只对受截止影响的人逐项核实其他工作，不能凭独立管理或未知来源放行。
const accessDecision = "CASE WHEN " + verifiedTenant + "o.tenant_id) THEN (" + Qualified + " OR " + FirstAdmin +
	") WHEN " + overduePerson + " THEN " + qualifiedWork + " ELSE true END"

// overduePerson 按成员当前实名绑定找全同企业工作，包括尚未清点、没有任何来源链接的原件。
// 数据库约束只允许旧档直接指向同企业有效根。这里只比较根，授权证明仍逐项核验工作原人。
const overduePerson = `EXISTS (
 SELECT FROM sys_memberships m JOIN hcm_person_binding a ON a.user_id=m.user_id AND a.ended_at IS NULL
 JOIN hcm_per_person p ON (p.tenant_id,p.person_key)=(m.tenant_id,a.person_key)
 JOIN hcm_per_person owner ON owner.tenant_id=p.tenant_id AND coalesce(owner.canonical_id,owner.id)=coalesce(p.canonical_id,p.id)
 JOIN hcm_per_employment j ON (j.tenant_id,j.person_id)=(owner.tenant_id,owner.id)
 JOIN hcm_per_exit_current x ON (x.tenant_id,x.employment_id)=(j.tenant_id,j.id)
 JOIN hcm_book z ON (z.tenant_id,z.id)=(x.tenant_id,x.book_id)
 WHERE (m.tenant_id,m.id)=(o.tenant_id,o.member_id) AND x.closed_at IS NULL
 AND (x.cut_at<=o.at OR x.last_day<(o.at AT TIME ZONE z.time_zone)::date))`

// CurrentWorkLink 停权判断同一授权是否尚有其他可用工作，须精确匹配链接，不能借同一原件的另一条依据。
func CurrentWorkLink(at time.Time) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("EXISTS (SELECT FROM (SELECT src.*,").Arg(at).
				WriteString("::timestamptz AS at FROM (" + workOriginals + ") src) o WHERE o.tenant_id=").Ident(s.C("tenant_id")).
				WriteString(" AND o.book_id=").Ident(s.C("book_id")).WriteString(" AND o.id=").Ident(s.C("grant_row_id")).
				WriteString(" AND o.kind=").Ident(s.C("kind")).WriteString(" AND " + basisIdentity + " AND b.access_link_id=").
				Ident(s.C("id")).WriteString(" AND b.state='WORK' AND " + working + "))")
		}))
	}
}

// workOriginals 三类原件各自取真实成员与绑定，不能用链接上的同号记录替代。
const workOriginals = `SELECT tenant_id,book_id,id,'ASSIGNMENT' AS kind,membership_id AS member_id,binding_id FROM hcm_assignment
 UNION ALL SELECT tenant_id,book_id,id,'DIRECT_GRANT',membership_id,binding_id FROM hcm_direct_grant
 UNION ALL SELECT tenant_id,book_id,id,'DELEGATION',delegate_member_id,delegate_binding_id FROM hcm_delegation`
