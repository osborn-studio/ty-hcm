// 派发窗口内变更授权、原件和到岗事实的端到端复核。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
)

// TestPERExecutionSuspended 原经办停用后旧令牌无效，启用也需重新授权。
func TestPERExecutionSuspended(t *testing.T) {
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	id := a.executionOwner(t)
	editorAction(t, a.fixture, id, "DISABLE")
	a.reader.call(t, approvalPath+"preview", entryAction(out, "DISPATCH"), 401)
	blocked := approvalConfirm(t, f, entryAction(out, "DISPATCH"))
	if blocked["issue"] != "PER_INITIATOR" || len(p.calls) != 0 {
		t.Fatal("停用后误派发")
	}
	// 只启用账号仍不能继承原批准，原绑定和完整资格必须重核。
	editorAction(t, a.fixture, id, "ENABLE")
	f.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	perDirect(t, a.fixture, id, "entry")
	restored := approvalConfirm(t, f, entryAction(blocked, "RESTORE"))
	if restored["execution"] != "READY" || len(p.calls) != 0 {
		t.Fatal("恢复未复核")
	}
	a.reader.call(t, approvalPath+"preview", entryAction(restored, "DISPATCH"), 401)
}

// executionOwner 从已提交指令回读账号，不依赖自增顺序。
func (a *approvalEnv) executionOwner(t *testing.T) float64 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ex := db.HcmExecution.Query().OnlyX(ctx)
	return float64(db.HcmPersonBinding.GetX(ctx, ex.InitiatorBindingID).UserID)
}

// TestPERExecutionOriginal 预览后改动来源原件不得派发。
func TestPERExecutionOriginal(t *testing.T) {
	a, _, p := executionActors(t)
	out := executionReady(t, a)
	q := pendingAction(t, a.reader, entryAction(out, "DISPATCH"))
	files, err := filepath.Glob(filepath.Join(a.dir, "*.json"))
	ensure(t, err)
	if len(files) != 1 {
		t.Fatal("来源数量错误")
	}
	ensure(t, os.WriteFile(files[0], []byte("{}"), 0600))
	a.reader.call(t, approvalPath+"change", q, 409)
	// 已不具备完整核准资料，未投递且不释放。
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if blocked["issue"] != "PER_FROZEN" || len(p.calls) != 0 {
		t.Fatal("核准资料已变更仍派发")
	}
}

// TestPERExecutionCancelRace 同一执行版本上的取消和派发只能接受一个。
func TestPERExecutionCancelRace(t *testing.T) {
	a, _, p := executionActors(t)
	out := executionReady(t, a)
	p.facts.Arrived, p.facts.Permanent = false, true
	cancel := entryAction(out, "CANCEL")
	cancel["reason"] = "核准未到岗"
	calls := []object{pendingAction(t, a.reader, cancel), pendingAction(t, a.reader, entryAction(out, "DISPATCH"))}
	got := a.raceEntries(calls)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmExecution.Query().OnlyX(ctx)
	// 未到岗两种顺序都不能向处理方发起投递。
	if got[0] != 200 || got[1] != 409 || row.Version != 2 || row.AttemptNo != 0 || len(p.calls) != 0 || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" {
		t.Fatal("取消与派发未互斥", got)
	}
}
