// 使用真实审批执行核对锁期，登记类别与处理方均不决定锁的作用范围。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017LockBusiness 同一转正表单的两种登记均服从异动锁，调动同时受专用锁和异动锁约束。
func TestPER0017LockBusiness(t *testing.T) {
	for _, kind := range []string{"TERM", "MOVE"} {
		t.Run("转正登记"+kind, func(t *testing.T) {
			a := regularize0017(t, true, kind)
			a.lock(t)
			a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
			a.blocked(t, approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK")))
		})
	}
	// 反向不能扩大专用锁的范围。
	t.Run("异动锁拦调动", func(t *testing.T) { sameStoreBlock0017(t, "MOVE") })
	t.Run("调动锁不拦转正", allowRegularization0017)
	t.Run("入职锁不拦离职", func(t *testing.T) {
		a := exit0017(t)
		a.lockBusiness(t, "ENTRY", a.day)
		a.dispatchExit0017(t, a.ready)
	})
}

// allowRegularization0017 不能凭不相干的锁登记受阻，原日派发应正常生效。
func allowRegularization0017(t *testing.T) {
	a := move0017(t)
	a.lockBusiness(t, "TRANSFER", a.day)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "BLOCK"), 409)
	if got := approvalConfirm(t, a.officer, entryAction(a.ready, "DISPATCH")); got["execution"] != "APPLIED" {
		t.Fatal("调动专用锁阻碍了转正", got["execution"])
	}
}

// TestPER0017LegacyLock 未知旧锁在改写期间内必须受阻，其他公司、已撤锁和相邻锁不能进入证据。
func TestPER0017LegacyLock(t *testing.T) {
	a := exit0017(t)
	a.companyLock0017(t, "co2", "OFFBOARD", a.day)
	a.lockBusiness(t, "OFFBOARD", a.day.AddDate(0, 0, -2))
	revoked := a.lockBusiness(t, "PER_EXIT", a.day)
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerPeriodLock.UpdateOne(revoked).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 先证没有其他阻碍，再在首个不在册日启用未知码。
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 200)
	lock := a.lockBusiness(t, "OFFBOARD", a.day)
	a.blockExit0017(t, lock, nil)
}
