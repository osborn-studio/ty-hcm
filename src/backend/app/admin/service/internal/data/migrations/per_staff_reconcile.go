// 旧名册与永久号主、现行主号和受理序的只读集合对账。
package migrations

import (
	"context"
	"database/sql"
)

// staffGapsQuery8 仅读取稳定键和受理序，不读取名册原文或实名资料。
const staffGapsQuery8 = `WITH roots AS (
 -- 永久人员根保留历史键，合并后只解析当前根。
 SELECT tenant_id,id,person_key,coalesce(canonical_id,id) AS root_id
 FROM hcm_per_person WHERE tenant_id=$1
), matched AS (
 -- 同号必须同公司且原册与号主的当前根一致，历史冲突不自动推断。
 SELECT l.id AS line_id,o.id AS owner_id,o.company_key,op.root_id
 FROM hcm_per_import_line l
 JOIN hcm_per_staff_owner o ON o.tenant_id=l.tenant_id
  AND o.company_key=l.company_key AND o.staff_no=l.staff_no
 JOIN roots rp ON rp.tenant_id=l.tenant_id AND rp.person_key=l.subject_key
 JOIN roots op ON op.tenant_id=o.tenant_id AND op.person_key=o.subject_key
 WHERE l.tenant_id=$1 AND l.staff_no IS NOT NULL AND rp.root_id=op.root_id
), owners AS (
 -- 工作主号与独立认领的历史号都必须有同公司、同根的首位号主。
 SELECT o.id,o.company_key,o.staff_no,r.root_id FROM hcm_per_staff_owner o
 JOIN roots r ON r.person_key=o.subject_key
 WHERE o.tenant_id=$1 AND btrim(o.proof_key)<>'' AND btrim(o.staff_no)<>''
), numbers AS (
 SELECT i.id,o.id AS owner_id,r.root_id,daterange(i.valid_from,i.valid_until,'[)') AS span
 FROM hcm_per_identifier i JOIN roots r ON r.id=i.person_id
 LEFT JOIN owners o ON (o.root_id,o.company_key,o.staff_no)=(r.root_id,i.namespace,i.value_key)
 AND btrim(i.proof_ref)<>''
 WHERE i.tenant_id=$1 AND i.kind='STAFF' AND i.replaced_by IS NULL
), jobs AS (
 -- 即使没有进入导入原册，也必须从每份真实雇佣反查，不给纯历史标识虚构工作。
 SELECT e.id,r.root_id,e.employer_key AS company_key,daterange(e.valid_from,e.valid_until,'[)') AS span
 FROM hcm_per_employment e JOIN roots r ON r.id=e.person_id WHERE e.tenant_id=$1
), uses AS (
 -- 按当时的根保存原主号，比较时才归并。替代修订和别号不证明现行覆盖。
 SELECT u.id,u.owner_id,u.company_key,u.role,u.employment_id,u.identifier_id,r.root_id,
 daterange(u.valid_from,u.valid_until,'[)') AS span FROM hcm_per_staff_use u
 JOIN roots r ON r.id=u.person_id AND r.tenant_id=u.tenant_id
 WHERE u.tenant_id=$1 AND u.replaced_by IS NULL AND u.role IN ('WORK','COMPANY')
), eligible AS (
 SELECT u.* FROM uses u JOIN owners o ON (o.id,o.root_id,o.company_key)=(u.owner_id,u.root_id,u.company_key)
 WHERE (u.identifier_id IS NULL OR EXISTS (
 SELECT FROM numbers i WHERE i.id=u.identifier_id AND i.owner_id=u.owner_id AND i.root_id=u.root_id AND i.span @> u.span))
 AND NOT EXISTS (
 -- 同一工作或同根同公司的重叠记录均须人工复核。
 SELECT FROM uses v WHERE u.id<>v.id AND u.role=v.role AND u.span && v.span AND
 ((u.role='WORK' AND u.employment_id=v.employment_id)
 OR (u.role='COMPANY' AND (u.root_id,u.company_key)=(v.root_id,v.company_key))))
), covered AS (
 -- 版本可相接，首末端须与雇佣一致，不接纳超期或有缺口的主号。
 SELECT j.id FROM jobs j JOIN eligible u ON (u.employment_id,u.company_key,u.root_id)=(j.id,j.company_key,j.root_id)
 WHERE u.role='WORK' GROUP BY j.id,j.span HAVING range_agg(u.span)=datemultirange(j.span)
), use_gaps AS (
 SELECT m.line_id FROM matched m WHERE NOT EXISTS (
  SELECT FROM eligible u WHERE u.owner_id=m.owner_id AND u.company_key=m.company_key AND u.root_id=m.root_id
  AND ((u.role='COMPANY' AND upper_inf(u.span)) OR (u.role='WORK' AND u.employment_id IN (SELECT id FROM covered))))
 UNION ALL SELECT j.id FROM jobs j WHERE NOT EXISTS (SELECT FROM covered c WHERE c.id=j.id)
 UNION ALL
 -- 一份工作使用过的号码不替代同根同公司的独立返聘主号。
 SELECT j.root_id FROM jobs j WHERE NOT EXISTS (
  SELECT FROM eligible u WHERE (u.root_id,u.company_key)=(j.root_id,j.company_key)
   AND u.role='COMPANY' AND u.employment_id IS NULL AND upper_inf(u.span))
 GROUP BY j.root_id,j.company_key
), accept_gaps AS (
 -- 原册号主必须有本公司的已用受理记录，可选旧单号不作为猜测依据。
 SELECT m.line_id FROM matched m WHERE NOT EXISTS (
  SELECT 1 FROM hcm_per_number_hold h JOIN hcm_per_series s
   ON s.tenant_id=h.tenant_id AND s.id=h.series_id AND s.company_key=m.company_key
  WHERE h.tenant_id=$1 AND h.owner_id=m.owner_id AND h.state='USED'
 )
), ordered AS (
 -- 真实受理时刻和唯一受理号共同决定次序，重复受理号也须隔离。
 SELECT h.id,h.series_id,h.accept_seq,
  row_number() OVER(PARTITION BY h.series_id ORDER BY h.accepted_at,h.accept_no,h.id) AS expected_seq,
  count(*) OVER(PARTITION BY h.series_id,h.accept_no) AS same_no
 FROM hcm_per_number_hold h WHERE h.tenant_id=$1
), accept_conflicts AS (
 SELECT id FROM ordered WHERE accept_seq<>expected_seq OR same_no>1
)
SELECT
 (SELECT count(*) FROM hcm_per_import_line WHERE tenant_id=$1 AND staff_no IS NULL),
 (SELECT count(*) FROM hcm_per_import_line l WHERE l.tenant_id=$1 AND l.staff_no IS NOT NULL
  AND NOT EXISTS(SELECT 1 FROM matched m WHERE m.line_id=l.id))+(SELECT count(*) FROM numbers WHERE owner_id IS NULL),
 (SELECT count(*) FROM use_gaps),
 (SELECT count(*) FROM accept_gaps)+(SELECT count(*) FROM accept_conflicts),
 -- 最后受理序只对照原受理记录，已核发号上界另与原计数器核对。
 (SELECT count(*) FROM hcm_per_series s LEFT JOIN hcm_per_counter c
 ON (c.tenant_id,c.id)=(s.tenant_id,s.counter_id) WHERE s.tenant_id=$1 AND
 (c.id IS NULL OR s.verified_max<greatest(s.max_issued,c.next_value-1)
 OR s.last_seq<>coalesce((SELECT max(h.accept_seq) FROM hcm_per_number_hold h
 WHERE h.tenant_id=s.tenant_id AND h.series_id=s.id),0)))`

// staffGaps8 在一次事务内按企业返回非零差异，不提交或修改任何数据。
func staffGaps8(ctx context.Context, tx *sql.Tx, tenant int64) (map[string]int64, error) {
	var roster, owner, use, accept, water int64
	err := tx.QueryRowContext(ctx, staffGapsQuery8, tenant).Scan(&roster, &owner, &use, &accept, &water)
	if err != nil {
		return nil, err
	}
	gaps := make(map[string]int64)
	// 仅返回实际缺项或冲突，空企业自然得到空集合。
	for key, count := range map[string]int64{"ROSTER": roster, "STAFF_OWNER": owner, "STAFF_USE": use, "ACCEPT_ORDER": accept, "SERIES_WATERMARK": water} {
		if count > 0 {
			gaps[key] = count
		}
	}
	return gaps, nil
}
