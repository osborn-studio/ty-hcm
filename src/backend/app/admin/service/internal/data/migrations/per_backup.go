// 旧件回执与物理隔离状态分开核实，不打开已迁出的原件。
package migrations

import (
	"errors"
	"os"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// retiredObjects8 以历史业务键回查，登记缺失或存储设施不受支持也视为未证明清除。
const retiredObjects8 = `WITH source(kind,id,file_id,digest) AS (
 SELECT 'FILE',id,file_id,content_digest FROM hcm_file_ref WHERE tenant_id=$1
 UNION ALL SELECT 'ARTIFACT',id,file_id,digest FROM hcm_per_artifact WHERE tenant_id=$1
)
SELECT coalesce(f.file_guid,'') FROM hcm_per_archive_map m
 LEFT JOIN source a ON (a.kind,a.id,a.digest)=(m.object_kind,m.row_id,m.original_digest)
 LEFT JOIN files f ON f.tenant_id=m.tenant_id AND f.id=a.file_id AND f.content_hash=a.digest AND f.provider='LOCAL'
 WHERE m.tenant_id=$1 AND m.object_kind IN ('FILE','ARTIFACT') AND m.state IN ('MOVED','CLEARED')
 UNION ALL SELECT b.criteria->>'sourceRef' FROM hcm_per_batch b WHERE b.tenant_id=$1 AND ` + cleanedExport8

// restoreGaps 一次性读取受控定位键，只传出未核清的总数。
func (s workGapScan8) restoreGaps() error {
	rows, err := s.tx.QueryContext(s.ctx, retiredObjects8, s.tenant)
	if err != nil {
		return errPERGate
	}
	defer cleanup.Finish(rows.Close)
	f := archiveFile8{root: os.Getenv("PLAT_PER_MATERIAL_DIR")}
	// 循环只做本地文件元数据核验，禁止逐件读取正文和另行查库。
	for rows.Next() {
		if rows.Scan(&f.key) != nil || s.ctx.Err() != nil {
			return errPERGate
		}
		if !f.absent() {
			s.gaps["RESTORE"]++
		}
	}
	return rows.Err()
}

// absent 目录失联、错误键、链接及无权限均不能认定为不存在。
func (f archiveFile8) absent() bool {
	root, err := f.open()
	if err != nil {
		return false
	}
	defer cleanup.Finish(root.Close)
	_, err = root.Lstat(f.key)
	return errors.Is(err, os.ErrNotExist)
}
