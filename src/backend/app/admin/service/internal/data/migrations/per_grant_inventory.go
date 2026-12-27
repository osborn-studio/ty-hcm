// 冻结试算对照原平台三类授权。旧链接的详细差异继续由 ACCESS 报告。
package migrations

import (
	"context"
	"database/sql"
	"strings"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// grantOrigins8 当前与预约原件都要清点，早于生效起点已被撤销的不再提供资格。
const grantOrigins8 = `WITH originals AS (
 SELECT tenant_id,book_id,id,'ASSIGNMENT' AS kind,membership_id AS member_id,binding_id,
  valid_from,least(valid_until,revoked_at) AS until_at,NULL::bigint AS principal,NULL::bigint AS upstream,true AS positive
 FROM hcm_assignment WHERE tenant_id=$1
 UNION ALL SELECT tenant_id,book_id,id,'DIRECT_GRANT',membership_id,binding_id,
  valid_from,least(valid_until,revoked_at),NULL,NULL,effect='ALLOW'
 FROM hcm_direct_grant WHERE tenant_id=$1
 UNION ALL SELECT tenant_id,book_id,id,'DELEGATION',delegate_member_id,delegate_binding_id,
  valid_from,least(valid_until,revoked_at),principal_member_id,principal_binding_id,true
 FROM hcm_delegation WHERE tenant_id=$1
), live AS (
 SELECT *,greatest(valid_from,transaction_timestamp()) AS at FROM originals
 WHERE until_at>greatest(valid_from,transaction_timestamp())
), checked AS (
 SELECT o.*,(` + grantbasis.Qualified + ` OR ` + grantbasis.FirstAdmin + `) AS known
 FROM live o JOIN hcm_book z ON (z.tenant_id,z.id)=(o.tenant_id,o.book_id)
)`

// grantGaps8 原件无依据、未决、受托上游失效各按原件计一处，不能以同号异表或他账抵消。
const grantGaps8 = grantOrigins8 + `
 SELECT count(*) FROM (
 SELECT l.id FROM live l LEFT JOIN checked v ON (l.kind,l.id)=(v.kind,v.id)
 WHERE v.known IS NOT TRUE OR (v.kind='DELEGATION' AND NOT EXISTS (
  SELECT FROM checked a JOIN hcm_person_binding p ON p.id=a.binding_id JOIN hcm_person_binding d ON d.id=v.binding_id
  WHERE (a.book_id,a.member_id,a.binding_id)=(v.book_id,v.principal,v.upstream)
  AND a.known AND a.positive AND a.kind<>'DELEGATION' AND p.person_key<>d.person_key
  AND a.valid_from<=v.at AND v.at<a.until_at AND (p.ended_at IS NULL OR p.ended_at>v.at)))
 UNION ALL
 -- 仍有尚未解释的孤立或额外待核原件也不能放行。已结束的历史证明不改变。
 SELECT b.id FROM hcm_per_grant_basis b
 LEFT JOIN checked o ON (o.book_id,o.id,o.kind)=(b.book_id,b.grant_row_id,b.source_key)
 WHERE b.tenant_id=$1 AND (b.end_at IS NULL OR b.end_at>transaction_timestamp()) AND b.state<>'WORK'
 AND ((o.known AND b.state='PENDING') OR NOT EXISTS (
 SELECT FROM originals a WHERE (a.book_id,a.id,a.kind)=(b.book_id,b.grant_row_id,b.source_key)))
 ) gaps`

// markGrants 仅在受控升级通过最终目录验收后一次记录。已安装的旧版先重核，兼容账号仍能补证。
func (p PERPermit) markGrants(ctx context.Context, tx *sql.Tx) error {
	ids := make([]int64, len(p.Before.Tenants))
	for i, v := range p.Before.Tenants {
		ids[i] = v.Tenant
	}
	// 未经清点的旧版企业只能在没有差异后获标。已有的验收记录不重复写。
	const start = `INSERT INTO hcm_event(tenant_id,trace_id,actor_key,object_key,event_code,outcome,details)
 SELECT t.id,gen_random_uuid()::text,'PER_INSTALL','0011','PER_GRANTS_VERIFIED','COMPLETED','{}'
 FROM unnest($1::bigint[]) t(id)
 WHERE NOT EXISTS(SELECT FROM hcm_event e WHERE e.tenant_id=t.id AND ` + grantbasis.Verified + `)`
	query := start
	if p.Before.Stage == "0011" {
		query += " AND (" + strings.ReplaceAll(grantGaps8, "$1", "t.id") + ")=0"
	}
	_, err := tx.ExecContext(ctx, query, pq.Array(ids))
	return err
}
