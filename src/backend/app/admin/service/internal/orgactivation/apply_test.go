// 预约生效、并发重试及同一事务的审计版本。
package orgactivation_test

import (
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/directorychange"
)

// reserve 只预留稳定编号，预约日前不启用该节点。
func (f *fixture) reserve(name string, offset int) uint32 {
	at, err := f.start(offset)
	expect(f.t, err, nil)
	return f.db.OrgUnit.Create().SetTenantID(f.q.TenantID).SetName(name).SetStatus("OFF").SetStartAt(at).SaveX(f.ctx).ID
}

// start 从已核准企业时区换算预约时刻。
func (f *fixture) start(offset int) (time.Time, error) {
	loc, err := time.LoadLocation(f.q.Zone)
	if err != nil {
		return time.Time{}, err
	}
	return time.ParseInLocation(time.DateOnly, f.day(offset).Format(time.DateOnly), loc)
}

// apply 模拟先取企业锁再由外层决定提交或回滚。
func (f *fixture) apply(q orgactivation.Query) (orgactivation.Result, error) {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	expect(f.t, err, nil)
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.HcmTenantGuard.Query().ForUpdate().Only(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	if _, err = tx.Tenant.Query().ForUpdate().Only(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	// 成功后才由调用者执行提交。
	v, err := orgactivation.Apply(f.ctx, tx, q)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

// TestActivate 新增门店在当地零点才可用，两次同步只增加一个版本。
func TestActivate(t *testing.T) {
	f := setup(t)
	id := f.reserve("预约", 0)
	row := f.revision(id, f.q.Root, 0).SetName("生效门店").SetKind("STORE").SetLeaderID(f.actor).SaveX(f.ctx)
	before := f.q
	before.At = before.At.Add(-time.Nanosecond)
	result, err := f.apply(before)
	expect(t, err, nil)
	if result.Applied != 0 {
		t.Fatal("预约提前生效")
	}
	f.unapplied(row, id)
	// 同时到达的两个独立读取请求只允许一个投影生效。
	f.concurrentSync()
	f.active(row, id)
	expect(t, orgactivation.Check(f.ctx, f.db, f.q.TenantID), nil)
}

// concurrentSync 两份独立事务竞争同一企业版本。
func (f *fixture) concurrentSync() {
	f.t.Helper()
	done := make(chan error, 2)
	run := func() { done <- orgactivation.Sync(f.ctx, f.db, f.q.TenantID) }
	go run()
	go run()
	expect(f.t, <-done, nil)
	expect(f.t, <-done, nil)
}

// unapplied 核对未到期或本次办理失败时的原状态。
func (f *fixture) unapplied(row *ent.HcmOrgVersion, id uint32) {
	f.t.Helper()
	current := f.db.OrgUnit.GetX(f.ctx, id)
	if current.Status == nil || *current.Status != "OFF" || f.db.HcmOrgVersion.GetX(f.ctx, row.ID).AppliedAt != nil {
		f.t.Fatal("未获核准已改写原单位")
	}
	f.auditCount(0, 0)
}

// active 核对真实节点、原编号、负责人及实际投影时刻。
func (f *fixture) active(row *ent.HcmOrgVersion, id uint32) {
	f.t.Helper()
	n := f.db.OrgUnit.GetX(f.ctx, id)
	if n.Name == nil || *n.Name != "生效门店" || n.Status == nil || *n.Status != "ON" || n.Type == nil || *n.Type != "DIVISION" ||
		n.ParentID == nil || *n.ParentID != f.q.Root || n.LeaderID == nil || *n.LeaderID != uint32(f.actor) {
		f.t.Fatal("投影字段不完整")
	}
	if f.db.HcmOrgVersion.GetX(f.ctx, row.ID).AppliedAt == nil {
		f.t.Fatal("缺少实际应用时刻")
	}
	f.auditCount(1, 1)
}

// auditCount 按节点产生版本，整批只增加一次企业版本。
func (f *fixture) auditCount(count int, delta int64) {
	f.t.Helper()
	if f.db.HcmTenantGuard.GetX(f.ctx, int64(f.q.TenantID)).Version != f.guard+delta {
		f.t.Fatal("企业版本错误")
	}
	n := f.db.DirectoryChange.Query().Where(directorychange.Resource("org"), directorychange.Action("activate")).CountX(f.ctx)
	if n != count {
		f.t.Fatalf("节点审计数 %d，期望 %d", n, count)
	}
}
