// 冻结窗口按企业核对旧值来源链与现行记录，只读计数，不读业务原文。
package migrations

import (
	"context"
	"database/sql"
	"fmt"
)

// workGapScan8 承载一次企业核对的事务与差异表，六类核对共用。
type workGapScan8 struct {
	ctx    context.Context  // 核对使用的上下文
	tx     *sql.Tx          // 调用方持有的事务，只读使用，不提交
	tenant int64            // 本次核对的企业
	gaps   map[string]int64 // 仅登记非零差异的类别计数
}

// workGaps8 按企业集合核实原权限、参与链、预约、现行段岗位与编制、旧日交接回执，只回传每类缺项或冲突数。
func workGaps8(ctx context.Context, tx *sql.Tx, tenant int64) (map[string]int64, error) {
	gaps := map[string]int64{}
	scan := workGapScan8{ctx: ctx, tx: tx, tenant: tenant, gaps: gaps}
	// 先核来源链：原权限、参与链与预约。
	if err := scan.source(); err != nil {
		return nil, err
	}
	// 再核现行记录：现行段岗位、编制容量与逐日交接回执。
	if err := scan.record(); err != nil {
		return nil, err
	}
	return gaps, nil
}

// add 执行一条按企业聚合的集合查询，只回传计数，零值不登记。
func (s workGapScan8) add(key, query string) error {
	var n int64
	// 参数绑定企业，只读计数，不读取业务原文，也不带出实名信息。
	if err := s.tx.QueryRowContext(s.ctx, query, s.tenant).Scan(&n); err != nil {
		return fmt.Errorf("人事旧值核对 %s: %w", key, err)
	}
	// 只登记非零差异。
	if n > 0 {
		s.gaps[key] = n
	}
	return nil
}

// source 核对来源链三类，每类一条集合查询，不在循环中查库。
func (s workGapScan8) source() error {
	// 原权限与授权依据。
	if err := s.add("ACCESS", workAccessGaps8); err != nil {
		return err
	}
	// 经办与批准参与链。
	if err := s.add("PARTICIPANT", workParticipantGaps8); err != nil {
		return err
	}
	// 号段预约。
	return s.add("RESERVATION", workReservationGaps8)
}

// record 核对现行记录三类，每类一条集合查询，不在循环中查库。
func (s workGapScan8) record() error {
	// 现行段的岗位版本。
	if err := s.add("POST", workPostGaps8); err != nil {
		return err
	}
	// 现行段的编制容量。
	if err := s.add("CAPACITY", workCapacityGaps8); err != nil {
		return err
	}
	// 编制单位按当前占用和预留一起核。
	if err := s.add("SEAT", workSeats8); err != nil {
		return err
	}
	// 逐日交接与回执。
	return s.add("DAILY_RECEIPT", workDailyGaps8)
}

// workAccessGaps8 有效链接的原授权行缺失、没有工作依据，依据超出已结束链接或来源类别不符，逐行各计一条。
const workAccessGaps8 = `SELECT count(*) FROM (
 SELECT l.id FROM hcm_per_access_link l
 WHERE l.tenant_id=$1 AND l.ended_at IS NULL AND NOT EXISTS (
  SELECT 1 FROM hcm_assignment a
   WHERE l.kind='ASSIGNMENT' AND (a.tenant_id,a.book_id,a.id)=(l.tenant_id,l.book_id,l.grant_row_id)
  UNION ALL SELECT 1 FROM hcm_direct_grant g
   WHERE l.kind='DIRECT_GRANT' AND (g.tenant_id,g.book_id,g.id)=(l.tenant_id,l.book_id,l.grant_row_id)
  UNION ALL SELECT 1 FROM hcm_delegation d
   WHERE l.kind='DELEGATION' AND (d.tenant_id,d.book_id,d.id)=(l.tenant_id,l.book_id,l.grant_row_id))
 UNION ALL
 -- 在用的授权链接必须仍有工作依据。
 SELECT l.id FROM hcm_per_access_link l
 WHERE l.tenant_id=$1 AND l.ended_at IS NULL AND NOT EXISTS (
  SELECT 1 FROM hcm_per_grant_basis b
   WHERE b.tenant_id=l.tenant_id AND b.book_id=l.book_id AND b.access_link_id=l.id AND b.grant_row_id=l.grant_row_id AND b.state='WORK' AND b.end_at IS NULL)
 UNION ALL
 SELECT b.id FROM hcm_per_grant_basis b LEFT JOIN hcm_per_access_link l ON l.tenant_id=b.tenant_id AND l.id=b.access_link_id
 WHERE b.tenant_id=$1 AND b.state='WORK' AND b.end_at IS NULL
  AND (l.id IS NULL OR l.ended_at IS NOT NULL OR l.book_id<>b.book_id OR l.grant_row_id<>b.grant_row_id
   OR b.kind<>'WORK' OR btrim(b.proof_ref)='' OR (b.source_key<>l.kind AND NOT (` + linkedGrant8 + `)))
) gap`

// linkedGrant8 保留旧类别键。多工作来源按原授权类别和雇佣号精确核对，绑定还须属于原授权的成员。
const linkedGrant8 = `b.source_key=l.kind||'.'||l.employment_id::text AND EXISTS (
 SELECT FROM hcm_person_binding x JOIN sys_memberships m ON m.user_id=x.user_id AND m.tenant_id=l.tenant_id
 WHERE x.id=b.binding_id AND x.bound_at<=b.start_at AND (x.ended_at IS NULL OR b.start_at<x.ended_at)
 AND CASE l.kind
  WHEN 'ASSIGNMENT' THEN EXISTS (SELECT FROM hcm_assignment a WHERE
    (a.tenant_id,a.book_id,a.id,a.membership_id)=(l.tenant_id,l.book_id,l.grant_row_id,m.id))
  WHEN 'DIRECT_GRANT' THEN EXISTS (SELECT FROM hcm_direct_grant g WHERE
    (g.tenant_id,g.book_id,g.id,g.membership_id,g.binding_id)=(l.tenant_id,l.book_id,l.grant_row_id,m.id,x.id))
  WHEN 'DELEGATION' THEN EXISTS (SELECT FROM hcm_delegation d WHERE
    (d.tenant_id,d.book_id,d.id,d.delegate_member_id,d.delegate_binding_id)=(l.tenant_id,l.book_id,l.grant_row_id,m.id,x.id))
  ELSE false END)`

// workParticipantGaps8 原单根必须可追，单一接手或同人批准都不算完整经办与批准证据。
const workParticipantGaps8 = `WITH RECURSIVE root AS (
 SELECT c.id,c.tenant_id,c.id AS root_id,0 AS depth FROM hcm_case c
 WHERE c.correction_of_id IS NULL AND c.tenant_id=$1
 UNION ALL
 SELECT k.id,k.tenant_id,r.root_id,r.depth+1 FROM hcm_case k JOIN root r ON k.correction_of_id=r.id AND k.tenant_id=r.tenant_id)
SELECT count(*) FROM (
 SELECT r.id FROM hcm_revision r JOIN hcm_case c ON (c.tenant_id,c.book_id,c.id)=(r.tenant_id,r.book_id,r.case_id)
 WHERE r.tenant_id=$1 AND c.business_code='PER' AND r.approval_state='APPROVED' AND NOT EXISTS (
  -- 经办与批准都落在同一修订，并按实际人、参与人和被代理人排除自批。
  SELECT FROM hcm_per_involvement i JOIN hcm_per_involvement a
   ON (a.tenant_id,a.book_id,a.case_id,a.revision_id)=(i.tenant_id,i.book_id,i.case_id,i.revision_id)
   WHERE (i.tenant_id,i.book_id,i.case_id,i.revision_id)=(r.tenant_id,r.book_id,r.case_id,r.id)
    AND i.role_code='HANDLER' AND a.role_code='APPROVER'
    AND i.role_member_id<>a.role_member_id AND i.role_binding_id<>a.role_binding_id
    AND NOT (ARRAY[i.actor_key,i.principal_key,i.role_person_key,i.role_principal_key]
     && ARRAY[a.actor_key,a.principal_key,a.role_person_key,a.role_principal_key]))
 UNION ALL
 SELECT i.id FROM hcm_per_involvement i LEFT JOIN root x ON (x.tenant_id,x.id)=(i.tenant_id,i.case_id)
 WHERE i.tenant_id=$1 AND (x.id IS NULL OR x.root_id IS DISTINCT FROM i.root_case_id)
) gap`

// workReservationGaps8 未结束的保留找不到号段，或受理序超出号段已核上界，预约占用与余量对不上，逐行各计一条。
const workReservationGaps8 = `SELECT count(*) FROM hcm_per_number_hold h
 LEFT JOIN hcm_per_series s ON (s.tenant_id,s.id)=(h.tenant_id,h.series_id)
 WHERE h.tenant_id=$1 AND h.ended_at IS NULL AND (s.id IS NULL OR h.accept_seq>s.last_seq OR h.generation<>s.generation)`

// workPostGaps8 同一公司、雇主、账套和岗位的有效版本可以相接，重叠版本不能靠并集合并消除。
const workPostGaps8 = `SELECT count(*) FROM hcm_per_segment s
 JOIN hcm_per_employment e ON (e.tenant_id,e.id)=(s.tenant_id,s.employment_id)
 WHERE s.tenant_id=$1 AND s.kind='PRIMARY' AND s.replaced_by IS NULL AND NOT EXISTS (
  SELECT FROM (
   SELECT p.company_key,daterange(p.valid_from,p.valid_until,'[)') AS span,
    lag(daterange(p.valid_from,p.valid_until,'[)')) OVER (ORDER BY p.valid_from,p.id) AS prior
   FROM hcm_per_post_version p WHERE p.tenant_id=s.tenant_id AND p.employer_key=e.employer_key
   AND p.book_id=s.origin_book_id AND p.quota_key=s.quota_key AND p.location_key=s.worksite_key
   AND p.org_id=s.org_id AND p.position_key=s.position_key AND p.replaced_by IS NULL
   AND daterange(p.valid_from,p.valid_until,'[)') && daterange(s.valid_from,s.valid_until,'[)')
  ) v HAVING count(DISTINCT v.company_key)=1 AND ` + continuousVersions8 + `)`

// workCapacityGaps8 按同公司同岗同额度核覆盖，逐片数量和单位另由 workSeats8 核对。
const workCapacityGaps8 = `SELECT count(*) FROM hcm_per_segment s
 JOIN hcm_per_employment e ON (e.tenant_id,e.id)=(s.tenant_id,s.employment_id)
 WHERE s.tenant_id=$1 AND s.kind='PRIMARY' AND s.replaced_by IS NULL AND NOT EXISTS (
  SELECT FROM (
   SELECT daterange(c.valid_from,c.valid_until,'[)') AS span,
    lag(daterange(c.valid_from,c.valid_until,'[)')) OVER (ORDER BY c.valid_from,c.id) AS prior
   FROM hcm_per_capacity c WHERE c.tenant_id=s.tenant_id AND c.company_key=e.employer_key
   AND c.quota_key=s.quota_key AND c.org_id=s.org_id AND c.position_key=s.position_key AND c.superseded_by IS NULL
   AND daterange(c.valid_from,c.valid_until,'[)') && daterange(s.valid_from,s.valid_until,'[)')
  ) v HAVING ` + continuousVersions8 + `)`

// continuousVersions8 相邻两版不能重叠，并集须覆盖完整任职期，无界末段也要有无界版本。
const continuousVersions8 = `bool_and(v.prior IS NULL OR NOT (v.prior && v.span))
 AND range_agg(v.span) @> daterange(s.valid_from,s.valid_until,'[)')`

// workDailyGaps8 已确认逐日交接没有同事项的成功回执计一条，声明区间内每个缺证日各计一条，不按前后日推断。
const workDailyGaps8 = `SELECT
 (SELECT count(*) FROM hcm_per_handoff h
  WHERE h.tenant_id=$1 AND h.format_code='PER_DAY' AND h.state='CONFIRMED' AND NOT EXISTS (
   SELECT 1 FROM hcm_per_delivery d WHERE d.tenant_id=h.tenant_id AND d.book_id=h.book_id AND d.followup_id=h.followup_id
    AND d.kind='HANDOFF' AND d.state='SUCCESS' AND d.instruction_key=h.instruction_key AND d.revision_id=h.revision_id
    AND btrim(d.target_ref)<>'' AND btrim(d.receipt_key)<>'' AND btrim(d.receipt_ref)<>'' AND d.receipt_ref=h.receipt_ref
    -- 若有原始登记，目标必须一致。逐项目标和编号组合只能命中本次投递。
    AND NOT EXISTS (SELECT FROM hcm_per_evidence e WHERE e.tenant_id=d.tenant_id AND e.followup_id=d.followup_id
     AND e.proof_kind='REGISTER' AND (e.book_id,e.revision_id,e.basis->>'target') IS DISTINCT FROM (d.book_id,d.revision_id,d.target_ref))
    AND NOT EXISTS (SELECT FROM hcm_per_delivery r WHERE r.tenant_id=d.tenant_id AND r.target_ref=d.target_ref
     AND r.receipt_key=d.receipt_key AND r.id<>d.id)))
 +(SELECT count(*) FROM hcm_per_followup f
   CROSS JOIN LATERAL generate_series(f.from_day::timestamp,(f.until_day-1)::timestamp,interval '1 day') AS gap(missing)
   WHERE f.tenant_id=$1 AND f.routing='WORK' AND f.employment_id IS NOT NULL
    AND f.from_day IS NOT NULL AND f.until_day IS NOT NULL AND NOT EXISTS (
     SELECT 1 FROM hcm_per_handoff h WHERE h.tenant_id=f.tenant_id AND h.employment_id=f.employment_id
      AND h.book_id=f.book_id AND h.followup_id=f.id
      AND h.format_code='PER_DAY' AND h.state='CONFIRMED' AND h.period_key=to_char(gap.missing::date,'"D"YYYYMMDD')))`

// workSeats8 对所有有效的旧预留及实占按日期边界合计。无核定单位或无法还原的旧号先隔离。
const workSeats8 = `WITH live AS (
 SELECT id,quota_key,unit_key,valid_from,valid_until FROM hcm_per_seat
 WHERE tenant_id=$1 AND superseded_by IS NULL AND state IN ('HELD','USED')
), caps AS (
 SELECT quota_key,limit_count,valid_from,valid_until FROM hcm_per_capacity
 WHERE tenant_id=$1 AND superseded_by IS NULL
), days AS (
 SELECT quota_key,valid_from AS day FROM live
 UNION SELECT quota_key,valid_from FROM caps
 UNION SELECT quota_key,valid_until FROM caps WHERE valid_until IS NOT NULL
), used AS (
 -- 起止边界上逐片核对，不按整月或最大容量推算。
 SELECT d.quota_key,d.day,count(*) AS taken FROM days d JOIN live l ON l.quota_key=d.quota_key
 AND daterange(l.valid_from,l.valid_until,'[)') @> d.day GROUP BY d.quota_key,d.day
)
SELECT count(*) FROM live l WHERE EXISTS (
 SELECT 1 FROM used u LEFT JOIN caps c ON c.quota_key=u.quota_key AND daterange(c.valid_from,c.valid_until,'[)') @> u.day
 WHERE u.quota_key=l.quota_key AND daterange(l.valid_from,l.valid_until,'[)') @> u.day
 AND (c.limit_count IS NULL OR u.taken>c.limit_count OR l.unit_key !~ '^U?[1-9][0-9]*$'
 OR substring(l.unit_key from '[0-9]+$')::numeric>c.limit_count))`
