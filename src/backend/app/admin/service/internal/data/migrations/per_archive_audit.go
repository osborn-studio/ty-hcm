// 旧事实只按数据库内的类别合计，不把快照内容、附件引用或个人资料传出。
package migrations

import (
	"context"
	"database/sql"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// referenceDraft8SQL 只认旧版手工入职的空白草稿。反查原绑定和批准版本并逐字段重建，不忽略额外内容。
const referenceDraft8SQL = `SELECT FROM hcm_per_policy p JOIN hcm_person_binding b ON b.id=r.owner_binding_id
 WHERE r.approval_state='DRAFT' AND r.form_key='entry' AND r.form_version='1'
 AND p.tenant_id=r.tenant_id AND p.kind='APPROVAL' AND p.state IN ('LEGACY','CONFIRMED')
 AND p.policy_key=r.payload->>'Key' AND p.revision_no::text=r.payload->>'Version' AND btrim(p.approval_ref)<>''
 AND p.spec->>'bookId'=r.book_id::text AND p.spec->>'company'=c.company_key AND p.spec->>'store'=r.subject_key
 AND p.spec->>'fileDigest' ~ '^[a-f0-9]{64}$' AND r.payload->>'Object' ~ '^[A-Za-z0-9_.:-]{1,128}$'
 AND r.payload->>'Segment' ~ '^[A-Z2-7]{26}$'
 AND r.payload=jsonb_build_object('Owner',b.person_key,'Store',r.subject_key,'Object',r.payload->>'Object',
 'Key',p.policy_key,'Version',p.revision_no::text,'Digest',p.spec->>'fileDigest','Segment',r.payload->>'Segment','Data','{}'::jsonb)`

// cleanedExport8 只认原受理清单与已完成的清理。未知字段、跨批引用、共享文件都不能证明已清。
const cleanedExport8 = `b.kind IN ('EXPORT','PAYROLL') AND b.state IN ('COMPLETED','FAILED','EXPIRED')
 AND b.criteria ?& ARRAY['version','sourceRef','sourceVersion','criteriaDigest','authorization','scope','columns','dependencies']
 AND b.criteria - ARRAY['version','sourceRef','sourceVersion','criteriaDigest','authorization','scope','columns','dependencies']='{}'
 AND b.criteria->>'scope'=b.scope_digest AND EXISTS (
 SELECT FROM hcm_per_artifact a JOIN files f ON (f.tenant_id,f.id)=(a.tenant_id,a.file_id)
 WHERE (a.tenant_id,a.book_id,a.batch_id)=(b.tenant_id,b.book_id,b.id)
 AND a.kind='MANIFEST' AND a.state='CLEANED' AND a.archive_ref IS NULL AND a.expires_at<=now()
 AND a.manifest ?& ARRAY['version','count','authorization','dependencies']
 AND a.manifest - ARRAY['version','count','authorization','dependencies']='{}'
 AND a.manifest->>'authorization'=b.criteria->>'authorization'
 AND a.file_version=b.criteria->>'sourceVersion' AND a.digest=b.criteria->>'criteriaDigest'
 -- 确认清理凭据对应同一旧存储对象，再由恢复检查核实物理缺失。
 AND f.file_guid=b.criteria->>'sourceRef' AND f.content_hash=a.digest AND f.created_by=b.owner_id
 AND f.provider='LOCAL' AND f.extension='json' AND f.size>0 AND f.deleted_at IS NULL
 AND NOT EXISTS (SELECT FROM hcm_per_artifact other WHERE other.file_id=a.file_id AND other.id<>a.id)
 AND NOT EXISTS (SELECT FROM hcm_file_ref other WHERE other.file_id=a.file_id))`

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
 WHERE r.tenant_id=$1 AND c.business_code='PER' AND (coalesce(r.snapshot,'{}')<>'{}'
 OR (r.payload<>'{}' AND NOT EXISTS (` + referenceDraft8SQL + `)))
 UNION ALL SELECT 'ISOLATED' FROM hcm_per_archive_map WHERE tenant_id=$1 AND state NOT IN ('MOVED','CLEARED')
 UNION ALL SELECT 'BATCH' FROM hcm_per_batch b WHERE b.tenant_id=$1 AND b.criteria ?| array['criteriaRef','sourceRef']
 AND (` + cleanedExport8 + `) IS NOT TRUE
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
