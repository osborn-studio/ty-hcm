// 同一实际转正原单在锁启用后先办双人取消，不能仅凭锁已启用视为已登记受阻。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0049ActiveCancel 尚无受阻记录，先完成双人取消的原件保持关单。
func TestPER0049ActiveCancel(t *testing.T) {
	a := move0017(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	a.lock(t)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	if waiting["execution"] != "READY" || db.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("提出取消已提前查锁或释放")
	}
	q := cancel0017(waiting, "CONFIRM_CANCEL")
	a.checker.call(t, approvalPath+"preview", q, 403)
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"preview", entryAction(waiting, "BLOCK"), 409)
	a.closed(t)
}
