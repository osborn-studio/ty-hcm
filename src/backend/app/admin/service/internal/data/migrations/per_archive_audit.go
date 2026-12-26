// 旧事实只按数据库内的类别合计，不把快照内容、附件引用或个人资料传出。
package migrations

import (
	"context"
	"database/sql"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// sourceRows8 保留不可变签发引用。无法验明的混件与快照一律不推断已核。
const sourceRows8 = `WITH source(kind,id,digest) AS (
 SELECT 'ARTIFACT',id,digest FROM hcm_per_artifact WHERE tenant_id=$1 AND state<>'CLEANED'
 UNION ALL SELECT 'FILE',id,content_digest FROM hcm_file_ref
 WHERE tenant_id=$1 AND left(slot_key,4)='PER_' AND removed_at IS NULL
 UNION ALL SELECT 'ITEM',id,digest FROM hcm_per_item WHERE tenant_id=$1
 UNION ALL SELECT 'SLICE',id,row_digest FROM hcm_per_slice WHERE tenant_id=$1
 -- 已迁出仍要有原件摘要和可追溯凭据，清除结果不能复活。
), pending AS (
 SELECT kind FROM source a WHERE NOT EXISTS (
 SELECT FROM hcm_per_archive_map m JOIN hcm_per_secret s ON s.tenant_id=m.tenant_id AND s.id=m.secret_id
 WHERE m.tenant_id=$1 AND m.row_id=a.id AND m.object_kind=a.kind AND m.original_digest=a.digest
 AND m.proof_ref<>'' AND s.digest=a.digest AND s.person_id IS NOT NULL
 AND ((m.state='MOVED' AND s.erase_state='SEALED' AND s.cipher IS NOT NULL)
 OR (m.state='CLEARED' AND s.erase_state='PURGED' AND s.purged_at IS NOT NULL)))
 -- 未核冻结快照绝不改写，未知内容必须留在隔离区。
 UNION ALL SELECT 'IMMUTABLE' FROM hcm_revision r JOIN hcm_case c ON (c.tenant_id,c.id)=(r.tenant_id,r.case_id)
 WHERE r.tenant_id=$1 AND c.business_code='PER' AND (coalesce(r.snapshot,'{}')<>'{}' OR r.payload<>'{}')
 UNION ALL SELECT 'ISOLATED' FROM hcm_per_archive_map WHERE tenant_id=$1 AND state NOT IN ('MOVED','CLEARED')
 UNION ALL SELECT 'BATCH' FROM hcm_per_batch WHERE tenant_id=$1 AND criteria ?| array['criteriaRef','sourceRef']
)
SELECT kind,count(*) FROM pending GROUP BY kind`

// archiveGaps8 所有来源共享一个企业过滤条件。只返回有差异的类别。
func archiveGaps8(ctx context.Context, tx *sql.Tx, tenant int64) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, sourceRows8, tenant)
	if err != nil {
		return nil, errPERGate
	}
	defer cleanup.Finish(rows.Close)
	gaps := make(map[string]int64)
	// 只遍历集合结果，不在循环内查询。
	for rows.Next() {
		var key string
		var n int64
		if rows.Scan(&key, &n) != nil {
			return nil, errPERGate
		}
		gaps[key] = n
	}
	return gaps, rows.Err()
}
