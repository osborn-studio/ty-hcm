// 授权锁中的写入复核必须检测未投影到期版本。
package orgactivation_test

import (
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"testing"
	"time"
)

// TestCheck 仅到期且未应用的节点阻止继续写入，其他企业隔离。
func TestCheck(t *testing.T) {
	f := setup(t)
	tenant := f.q.TenantID
	expect(t, orgactivation.Check(f.ctx, f.db, tenant), nil)
	id := f.db.OrgUnit.Create().SetTenantID(tenant).SetName("预约").SetStatus("OFF").SaveX(f.ctx).ID
	version := f.revision(id, f.q.Root, 1).SaveX(f.ctx)
	expect(t, orgactivation.Check(f.ctx, f.db, tenant), nil)
	// 同一行推进至当天生效，数据库时钟可识别。
	f.db.HcmOrgVersion.UpdateOne(version).SetValidFrom(f.day(0)).SetEffectiveAt(f.q.At).ExecX(f.ctx)
	expect(t, orgactivation.Check(f.ctx, f.db, tenant), orgactivation.ErrConflict)
	expect(t, orgactivation.Check(f.ctx, f.db, tenant+1), nil)
	f.db.HcmOrgVersion.UpdateOne(version).SetAppliedAt(time.Now()).ExecX(f.ctx)
	expect(t, orgactivation.Check(f.ctx, f.db, tenant), nil)
}
