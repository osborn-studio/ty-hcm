// 错误工作簿也须单独核权并记录真实领取。
package directory

import (
	"context"
	"crypto/rand"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportReport 在锁外打开文件，返回前重核原件、原受理、访问者与期限。
func (s SelfAccess) ImportReport(ctx context.Context, q *api.PersonnelImportQueryRequest) (*api.PersonnelImportFileReply, error) {
	var obj perstore.MaterialObject
	lookup := func(x *importSession) error { return x.report(q.RequestId, &obj) }
	if err := s.fileWork(ctx, q.ObjectId, false, lookup); err != nil {
		return nil, err
	}
	raw, err := obj.Bytes()
	if err != nil {
		// 读取后把磁盘摘要同原件复核。
		return nil, err
	}
	if err = s.fileWork(ctx, q.ObjectId, true, lookup); err != nil {
		return nil, err
	}
	return importFile("预检错误.xlsx", raw), nil
}

// report 第一次读取元数据，第二次确认完全一致再落审计。
func (x *importSession) report(key string, obj *perstore.MaterialObject) error {
	if store, ok := x.access.matchStore(x.object, "import_download"); !ok || store != x.store {
		return roles.ErrForbidden
	}
	cmd, err := x.findImport(key)
	if err != nil {
		return err
	}
	// 重验当前账套下的原受理。
	b, err := x.batch(cmd)
	if err != nil {
		return err
	}
	if !x.Now.Before(b.ExpiresAt) || x.Guard != b.SnapshotVersion {
		return roles.ErrConflict
	}
	return x.checkReport(key, obj, b)
}

// checkReport 未生成报告或已被清理的内容不可下载。
func (x *importSession) checkReport(key string, obj *perstore.MaterialObject, b *ent.HcmPerBatch) error {
	a, err := x.artifact(b, "REPORT")
	if err != nil {
		return err
	}
	m, err := x.locate(a)
	if err != nil {
		return err
	}
	// 首次定位和二次确认使用完全相同的对象。
	if obj.Key == "" {
		*obj = m
		return nil
	}
	if *obj != m {
		return roles.ErrConflict
	}
	return x.auditReport(key, m.Digest)
}

// auditReport 文件摘要绑定到本次已授权的领取动作。
func (x *importSession) auditReport(key, sum string) error {
	q := x.request("PER_REPORT", rand.Text(), x.objectKey(), []string{key, sum})
	q.ActionCode = "PER_REPORT"
	cmd, err := x.record(q, "REPORT", "COMPLETED")
	if err != nil {
		return err
	}
	_, err = x.log(cmd, x.objectKey(), workLog{Receipt: sum})
	return err
}
