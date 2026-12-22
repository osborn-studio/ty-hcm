// 隔离演练先冻结旧结构与身份，再执行正式迁移、恢复与重新核验。
package reconcile

import (
	"errors"
	"testing"
)

// TestCutoverRehearsal 还原后必须能用原账号登录并按原请求读到同一操作。
func TestCutoverRehearsal(t *testing.T) {
	f := sample(t)
	// 缺少目录版本索引的结构用作旧副本，实际调用正式迁移补齐。
	f.legacy(t)
	frozen := f.backup(t)
	f.upgrade(t)
	f.verify(t, frozen)
	// 只能还原未产生业务增量的当前临时模式。
	check(t, f.restore(t, frozen))
	f.indexState(t, false)
	f.verify(t, frozen)
	// 按同一流程再次升级，保留原身份、预约、审计和请求号。
	f.upgrade(t)
	f.verify(t, frozen)
	f.blockIncrement(t, frozen)
}

// blockIncrement 在已核对副本上制造真实增量。禁止被旧归档覆盖。
func (f *fixture) blockIncrement(t *testing.T, b archive) {
	const name = "还原前已确认的新姓名"
	f.appendFacts(name)
	diff := Compare(b.before, f.capture(t))
	if len(diff.Changed) != 2 || len(diff.Added) != 1 || diff.CanRestore() || diff.CanSwitch() {
		t.Fatal(diff)
	}
	// 增量未核准时拒绝执行恢复命令。
	if err := f.restore(t, b); !errors.Is(err, errDrift) {
		t.Fatal("未拒绝覆盖增量", err)
	}
	// 拒绝后重读实际存储，防止先覆盖再报告失败。
	after := f.db.Client.User.GetX(f.ctx, f.actor.UserID)
	if after.Realname == nil || *after.Realname != name {
		t.Fatal("已确认增量被覆盖")
	}
	t.Logf("回退已阻断，新增 %v，变更 %v，未决 %v", diff.Added, diff.Changed, diff.Pending)
}

// appendFacts 模拟冻结失效后已经提交的新记录。
func (f *fixture) appendFacts(name string) {
	f.db.Client.User.UpdateOneID(f.actor.UserID).SetRealname(name).ExecX(f.ctx)
	// 提交新增审计事件，另将旧范围缩短。
	f.db.Client.HcmEvent.Create().SetTenantID(int64(f.actor.TenantID)).SetBookID(f.actor.BookID).
		SetActorKey("operator").SetEventCode("CHANGE").SetObjectKey("account").SetTraceID("next").
		SetOutcome("COMPLETED").SetDetails([]byte("{}")).ExecX(f.ctx)
	f.db.Client.HcmMemberScope.UpdateOneID(f.future).SetValidUntil(f.at.Add(36 * hour)).ExecX(f.ctx)
}
