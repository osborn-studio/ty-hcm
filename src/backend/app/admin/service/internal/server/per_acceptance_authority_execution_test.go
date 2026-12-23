// P22、P25 的换绑恢复竞争与到期取消在进程内受控执行依赖下复核。
package server_test

import (
	"net/http/httptest"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERAcceptanceAuthorityRebindRestoreInProcess 换回同一自然人仍是新绑定，原指令不得恢复或执行。
func TestPERAcceptanceAuthorityRebindRestoreInProcess(t *testing.T) {
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	blocked, middle, stale := authorityBlock(t, a, f, out)
	id, original := a.executionOwner(t), authorityExecutionBinding(t, a)
	authorityRebind(t, a, id, "m1")
	current := authorityBindingID(t, a, id, "m1")
	authorityNewBinding(t, original, middle, current)
	a.reader.call(t, "me", nil, 401)
	perDirect(t, a.fixture, id, "entry")
	// 新会话也不能沿用旧绑定生成的预览或恢复、派发原指令。
	a.reader = perLoginHTTP(t, a.fixture, a.reader.login)
	a.reader.call(t, approvalPath+"change", stale, 403)
	f.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	f.call(t, approvalPath+"preview", entryAction(blocked, "DISPATCH"), 409)
	authorityBlockedFacts(t, a, p, original)
}

// authorityBlock 首次换绑使旧会话失效，并把原指令留在发起人受阻状态。
func authorityBlock(t *testing.T, a *approvalEnv, f *fixture, out object) (object, int64, object) {
	t.Helper()
	id, original := a.executionOwner(t), authorityExecutionBinding(t, a)
	stale := pendingAction(t, a.reader, entryAction(out, "DISPATCH"))
	authorityRebind(t, a, id, "m3")
	middle := authorityBindingID(t, a, id, "m3")
	if middle == original {
		t.Fatal("换绑自然人未生成新绑定")
	}
	a.reader.call(t, approvalPath+"change", stale, 401)
	// 独立处置人只能登记受阻，不能替代原发起身份。
	blocked := approvalConfirm(t, f, entryAction(out, "DISPATCH"))
	if blocked["execution"] != "BLOCKED" || blocked["issue"] != "PER_INITIATOR" {
		t.Fatal("换绑后仍沿用原批准")
	}
	return blocked, middle, stale
}

// authorityExecutionBinding 回读指令不可替换的原始发起绑定。
func authorityExecutionBinding(t *testing.T, a *approvalEnv) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.HcmExecution.Query().OnlyX(ctx).InitiatorBindingID
}

// authorityBindingID 核对当前自然人及账号，并返回新绑定标识。
func authorityBindingID(t *testing.T, a *approvalEnv, id any, person string) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	uid := int64(id.(float64))
	row := a.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(uid), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	if row.PersonKey != person {
		t.Fatal("当前绑定自然人错误", row.PersonKey)
	}
	return row.ID
}

// authorityNewBinding 换回 m1 的绑定不得复用任一历史绑定标识。
func authorityNewBinding(t *testing.T, original, middle, current int64) {
	t.Helper()
	if current == original || current == middle {
		t.Fatal("换回原自然人恢复了历史绑定", original, middle, current)
	}
}

// authorityBlockedFacts 换绑前后人员事实均未生效，原预占和指令保持原样。
func authorityBlockedFacts(t *testing.T, a *approvalEnv, p *executionProbe, original int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	execution, seat := db.HcmExecution.Query().OnlyX(ctx), db.HcmPerSeat.Query().OnlyX(ctx)
	claim := db.HcmPerClaim.Query().OnlyX(ctx)
	if execution.State != "BLOCKED" || execution.Version != 2 || execution.AttemptNo != 0 || execution.InitiatorBindingID != original {
		t.Fatal("换绑改变了原指令或允许提前执行")
	}
	if seat.State != "HELD" || claim.State != "OPEN" || len(p.calls) != 0 {
		t.Fatal("换绑释放了原预占或调用了处理方")
	}
	// 四项人事事实必须保持零记录。
	facts := db.HcmPerPerson.Query().CountX(ctx) + db.HcmPerEmployment.Query().CountX(ctx)
	facts += db.HcmPerSegment.Query().CountX(ctx) + db.HcmPerEffect.Query().CountX(ctx)
	if facts != 0 {
		t.Fatal("换绑或受阻命令产生了人事事实")
	}
}

// TestPERAcceptanceAuthorityServiceRestoreRaceInProcess 原绑定不变，仅服务资格恢复后并发恢复恰一成功。
func TestPERAcceptanceAuthorityServiceRestoreRaceInProcess(t *testing.T) {
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	original := authorityExecutionBinding(t, a)
	p.facts.Service = false
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if blocked["execution"] != "BLOCKED" || blocked["issue"] != "PER_SERVICE" || len(p.calls) != 0 {
		t.Fatal("执行服务中断未受阻或已经投递")
	}
	f.call(t, approvalPath+"preview", endRequest(blocked), 403)
	f.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	p.facts.Service = true
	// 两份独立预览基于同一受阻版本并发恢复。
	got := authorityRace(t, f, authorityRestores(t, f, blocked))
	authorityRestored(t, a, p, got)
	authoritySameBinding(t, a, original)
}

// authoritySameBinding 服务中断和恢复全程保留原自然人及原绑定。
func authoritySameBinding(t *testing.T, a *approvalEnv, original int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	execution := db.HcmExecution.Query().OnlyX(ctx)
	binding := db.HcmPersonBinding.GetX(ctx, execution.InitiatorBindingID)
	if execution.InitiatorBindingID != original || binding.ID != original || binding.PersonKey != "m1" || binding.EndedAt != nil {
		t.Fatal("服务资格恢复改变了原身份")
	}
}

// authorityRebind 通过企业编辑器预览并确认真实人员换绑。
func authorityRebind(t *testing.T, a *approvalEnv, id any, person string) {
	t.Helper()
	in := editExisting(t, a.fixture, id)
	in["identityAction"], in["personKey"] = "REBIND", person
	a.call(t, editorPath+"/preview", in, 200)
	a.call(t, editorPath+"/apply", in, 200)
}

// authorityRestores 两个窗口取得同一受阻执行版本的恢复凭据。
func authorityRestores(t *testing.T, f *fixture, blocked object) []object {
	t.Helper()
	first := pendingAction(t, f, entryAction(blocked, "RESTORE"))
	second := pendingAction(t, f, entryAction(blocked, "RESTORE"))
	return []object{first, second}
}

// authorityRace 让两个恢复请求经独立回环连接同时提交。
func authorityRace(t *testing.T, f *fixture, calls []object) []int {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	start := make(chan struct{})
	codes := make(chan int, 2)
	// 两个请求使用同一处置账号和各自独立取得的预览凭据。
	for _, q := range calls {
		go func() {
			<-start
			code, _ := personnelPost(srv, f.token, approvalPath+"change", q)
			codes <- code
		}()
	}
	close(start)
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	return got
}

// authorityRestored 并发恢复只推进一个版本且始终不派发。
func authorityRestored(t *testing.T, a *approvalEnv, p *executionProbe, got []int) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	execution := db.HcmExecution.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	if !slices.Equal(got, []int{200, 409}) || execution.State != "READY" || execution.Version != 3 || execution.AttemptNo != 0 {
		t.Fatal("恢复并发未互斥或产生了投递", got)
	}
	if seat.State != "HELD" || len(p.calls) != 0 {
		t.Fatal("恢复竞争释放预占或调用了处理方")
	}
}

// TestPERAcceptanceAuthorityCancelExpiryInProcess 到日取消须走独立终止并最多释放一次。
func TestPERAcceptanceAuthorityCancelExpiryInProcess(t *testing.T) {
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	p.facts.Arrived, p.facts.Permanent = false, true
	cancel := entryAction(out, "CANCEL")
	cancel["reason"] = "核准未到岗"
	pending := approvalConfirm(t, a.reader, cancel)
	authorityCancelPending(t, a, pending)
	// 到日仍先到受阻，再由独立处置人终止，不能直接释放。
	blocked := approvalConfirm(t, a.reader, entryAction(pending, "DISPATCH"))
	stop := endRequest(blocked)
	done := approvalConfirm(t, f, stop)
	replay := f.call(t, approvalPath+"change", stop, 200)
	authorityCancelReleased(t, a, p, [2]object{done, replay})
}

// authorityCancelPending 取消意图本身仍保留原批准预占。
func authorityCancelPending(t *testing.T, a *approvalEnv, pending object) {
	t.Helper()
	seat := a.db.Client.HcmPerSeat.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if pending["issue"] != "PER_CANCEL" || pending["execution"] != "READY" || seat.State != "HELD" {
		t.Fatal("取消意图提前释放或改变执行状态")
	}
}

// authorityCancelReleased 终止重放只回读原结果，预占版本不得再次推进。
func authorityCancelReleased(t *testing.T, a *approvalEnv, p *executionProbe, receipts [2]object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	execution := db.HcmExecution.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	claim := db.HcmPerClaim.Query().OnlyX(ctx)
	if receipts[0]["execution"] != "TERMINATED" || receipts[1]["executionVersion"] != receipts[0]["executionVersion"] {
		t.Fatal("取消终止或原命令重放结果错误")
	}
	// 唯一释放同时关闭来源和预占，且没有任何处理方投递。
	if execution.State != "TERMINATED" || execution.AttemptNo != 0 || claim.State != "RELEASED" || seat.State != "RELEASED" || seat.Version != 2 || seat.ReleasedAt == nil || len(p.calls) != 0 {
		t.Fatal("到期取消未释放一次或发生了重复释放")
	}
}
