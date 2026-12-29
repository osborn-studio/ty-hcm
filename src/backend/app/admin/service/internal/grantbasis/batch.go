// 个人及委托没有首管例外。拆开来源与截止子查询，保持同一条语句的数据库快照。
package grantbasis

import (
	"context"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// DirectRows 本人和团队均按原顺序返回，显式拒绝不受来源缺失影响。
func DirectRows(ctx context.Context, q *ent.HcmDirectGrantQuery, at time.Time) ([]*ent.HcmDirectGrant, error) {
	rows, err := q.Modify(basisFacts(Direct, at)).All(ctx)
	if err != nil {
		return nil, err
	}
	return supported(rows)
}

// Delegates 受托人按委托原件上的成员和绑定核验。
func Delegates(ctx context.Context, q *ent.HcmDelegationQuery, at time.Time) ([]*ent.HcmDelegation, error) {
	rows, err := q.Modify(basisFacts(Delegation, at)).All(ctx)
	if err != nil {
		return nil, err
	}
	return supported(rows)
}

// evidenceRow 只读取本条语句的两个来源投影。
type evidenceRow interface {
	Value(string) (ent.Value, error)
}

// supported 兼容期未逾期为零，正式验收允许独立或工作来源，兼容期逾期仅认工作。
func supported[T evidenceRow](rows []T) ([]T, error) {
	out := rows[:0]
	for _, r := range rows {
		need, err := level(r, "need_basis")
		if err != nil {
			return nil, err
		}
		proof, err := level(r, "live_basis")
		if err != nil {
			return nil, err
		}
		// 两份投影来自同一原件，不跨授权拼接。
		if proof >= need {
			out = append(out, r)
		}
	}
	return out, nil
}

// level 缺失或异常值不能默认为允许。
func level(r evidenceRow, key string) (int64, error) {
	raw, err := r.Value(key)
	if err != nil {
		return 0, err
	}
	n, ok := raw.(int64)
	if !ok || n < 0 || n > 2 {
		return 0, ErrSource
	}
	return n, nil
}

// basisFacts 子查询只使用原件列，测试用非 PostgreSQL 模式沿用原逻辑。
func basisFacts(kind string, at time.Time) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if s.Dialect() != dialect.Postgres {
			s.AppendSelectExprAs(sql.Raw("0"), "need_basis").AppendSelectExprAs(sql.Raw("0"), "live_basis")
			return
		}
		// 分开规划，避免工作、逾期和首管关系参与同一轮多表连接排序。
		s.AppendSelectExprAs(fact(s, kind, at, needBasis), "need_basis")
		s.AppendSelectExprAs(fact(s, kind, at, liveBasis), "live_basis")
	}
}

// fact 关联外层当前行，避免按原件主键再次访问当前表。
func fact(s *sql.Selector, kind string, at time.Time, expr string) sql.Querier {
	return sql.ExprFunc(func(b *sql.Builder) {
		member, binding := "membership_id", "binding_id"
		if kind == Delegation {
			member, binding = "delegate_member_id", "delegate_binding_id"
		}
		b.WriteString("(SELECT ")
		// 原拒绝不依赖正面凭据，缺少凭据不能移除拒绝。
		if kind == Direct && expr == needBasis {
			b.WriteString("CASE WHEN ").Ident(s.C("effect")).WriteString("='DENY' THEN 0 ELSE " + expr + " END")
		} else {
			b.WriteString(expr)
		}
		b.WriteString(" FROM (SELECT ").Ident(s.C("tenant_id")).Comma().Ident(s.C("book_id")).Comma().Ident(s.C("id")).Comma().
			Ident(s.C(member)).Comma().Ident(s.C(binding)).Comma().Arg(kind).WriteString("::text,").Arg(at).
			WriteString("::timestamptz) o(tenant_id,book_id,id,member_id,binding_id,kind,at))")
	})
}

// needBasis 验收与截止取当前企业。各段按成员、归并根和雇佣逐级核实。
const needBasis = "CASE WHEN " + verifiedTenant + "o.tenant_id) THEN 1 WHEN " + lateMember + " THEN 2 ELSE 0 END"

// lateMember 分层检索，用 OFFSET 0 隔开三组关联，限制单次规划的连接顺序组合。
const lateMember = `EXISTS (
 SELECT FROM sys_memberships m JOIN hcm_person_binding a ON a.user_id=m.user_id AND a.ended_at IS NULL
 JOIN hcm_per_person p ON (p.tenant_id,p.person_key)=(m.tenant_id,a.person_key)
 WHERE (m.tenant_id,m.id)=(o.tenant_id,o.member_id) AND EXISTS (
 SELECT FROM hcm_per_person owner JOIN hcm_per_employment j ON (j.tenant_id,j.person_id)=(owner.tenant_id,owner.id)
 WHERE owner.tenant_id=p.tenant_id AND coalesce(owner.canonical_id,owner.id)=coalesce(p.canonical_id,p.id)
 AND EXISTS (SELECT FROM hcm_per_exit_current x JOIN hcm_book z ON (z.tenant_id,z.id)=(x.tenant_id,x.book_id)
 WHERE (x.tenant_id,x.employment_id)=(j.tenant_id,j.id) AND x.closed_at IS NULL
 AND (x.cut_at<=o.at OR x.last_day<(o.at AT TIME ZONE z.time_zone)::date) OFFSET 0) OFFSET 0))`

// liveBasis 工作凭据优先，不能因独立来源排在前面漏掉同原件的有效工作。
const liveBasis = "CASE WHEN " + basisIdentity + " AND b.state='WORK' AND " + liveWork +
	" OFFSET 0) THEN 2 WHEN " + basisIdentity + " AND b.state='INDEPENDENT' AND b.source_key=o.kind AND b.access_link_id IS NULL OFFSET 0) THEN 1 ELSE 0 END"

// liveWork 先核实同笔命令和精确来源，再按雇佣主键查有效工作与截止。
const liveWork = `EXISTS (
 SELECT FROM hcm_per_access_link l JOIN hcm_command c ON (c.tenant_id,c.book_id,c.id)=(l.tenant_id,l.book_id,l.command_id)
 WHERE (l.tenant_id,l.book_id,l.grant_row_id,l.kind,l.id)=(o.tenant_id,o.book_id,o.id,o.kind,b.access_link_id)
 AND b.source_key IN (l.kind,l.kind||'.'||l.employment_id::text) AND l.proof_ref=b.proof_ref
 AND (l.ended_at IS NULL OR l.ended_at>o.at) AND EXISTS (
 SELECT FROM hcm_per_employment j JOIN hcm_per_person p ON (p.tenant_id,p.id,p.person_key)=(j.tenant_id,j.person_id,a.person_key)
 JOIN hcm_book z ON (z.tenant_id,z.id)=(j.tenant_id,j.origin_book_id)
 WHERE (j.tenant_id,j.id)=(l.tenant_id,l.employment_id) AND p.state='ACTIVE' AND p.canonical_id IS NULL AND btrim(j.relation_proof)<>''
 AND daterange(j.valid_from,j.valid_until,'[)') @> (o.at AT TIME ZONE z.time_zone)::date
 AND NOT EXISTS (SELECT FROM hcm_per_exit_current x WHERE (x.tenant_id,x.employment_id)=(j.tenant_id,j.id)
 AND x.closed_at IS NULL AND (x.cut_at<=o.at OR x.last_day<(o.at AT TIME ZONE z.time_zone)::date) OFFSET 0) OFFSET 0) OFFSET 0)`
