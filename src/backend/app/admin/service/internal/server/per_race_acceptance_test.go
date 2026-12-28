// 0069 只在 OpenTest 合成库按已观测的数据库等待次序放行。
package server_test

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http/httptest"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0069Race 用新业务单交换排队次序，不从首次获胜结果推断反向结果。
func TestPER0069Race(t *testing.T) {
	for _, tc := range []struct {
		name string                 // 竞争双方。
		run  func(*testing.T, bool) // 参数为是否反向。
	}{
		{"Approval", approval69}, {"Revoke", revoke69}, {"Seat", seat69},
		{"Cancel", cancel69}, {"Unlock", unlock69},
	} {
		t.Run(tc.name+"/First", func(t *testing.T) { tc.run(t, false) })
		t.Run(tc.name+"/Reverse", func(t *testing.T) { tc.run(t, true) })
	}
}

// act69 两个请求从独立连接发出，各自保留状态码和受理结果。
type act69 func() int

// post69 在排队前准备独立的回环服务，复用原路由和真实会话。
func post69(t *testing.T, f *fixture, path string, q object) act69 {
	srv := httptest.NewServer(f.http)
	t.Cleanup(srv.Close)
	srv.Client().Timeout = 60 * time.Second
	return func() int {
		code, _ := personnelPost(srv, f.token, path, q)
		return code
	}
}

// change69 仅在竞争前准备预览，不代替写事务内的校验。
func change69(t *testing.T, f *fixture, q object) act69 {
	return post69(t, f, approvalPath+"change", pendingAction(t, f, q))
}

// order69 显式指定先行请求及其是否先做独立的姓名预查。
type order69 struct {
	reverse  bool // 后一个动作先行。
	approval bool // 批准先行时等待第二笔事务。
}

// ordered69 普通竞争双方各有一笔办理事务。
func ordered69(t *testing.T, f *fixture, reverse bool, calls [2]act69) [2]int {
	return order69{reverse: reverse}.run(t, f, calls)
}

// guard69 暂持企业控制行，业务连接仍按各自正常顺序获取账号锁。
func guard69(ctx context.Context, tx *sql.Tx) error {
	var tenant int
	return tx.QueryRowContext(ctx, "SELECT tenant_id FROM hcm_tenant_guard WHERE tenant_id=$1 FOR UPDATE", 1).Scan(&tenant)
}

// next69 在姓名预查后排入第二个控制连接，确保批准写事务取得账号锁后再发竞争请求。
func next69(t *testing.T, db *sql.DB, first *sql.Tx, result <-chan int) *sql.Tx {
	t.Helper()
	next, err := db.BeginTx(t.Context(), nil)
	ensure(t, err)
	t.Cleanup(func() { cleanup.Finish(next.Rollback) })
	held := make(chan error, 1)
	go func() { held <- guard69(t.Context(), next) }()
	// 先确认预查、控制连接依序排队，再放行预查。
	wait69(t, first, result, 2)
	ensure(t, first.Commit())
	ensure(t, <-held)
	wait69(t, next, result, 1)
	return next
}

// indices 结果仍按原始顺序存放，以便核对每个请求的预期返回。
func (o order69) indices() [2]int {
	if o.reverse {
		return [2]int{1, 0}
	}
	return [2]int{0, 1}
}

// run 用数据库等待链确认两个请求已经进入各自的办理事务。
func (o order69) run(t *testing.T, f *fixture, calls [2]act69) [2]int {
	t.Helper()
	db, _ := guardDB14(t, f)
	tx, err := db.BeginTx(t.Context(), nil)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	ensure(t, guard69(t.Context(), tx))
	order := o.indices()
	// 第二个请求可能先阻塞在第一人的账号锁。
	ch := [2]chan int{make(chan int, 1), make(chan int, 1)}
	for i, k := range order {
		go func() { ch[k] <- calls[k]() }()
		wait69(t, tx, ch[k], i+1)
		if i == 0 && o.approval {
			tx = next69(t, db, tx, ch[k])
		}
	}
	ensure(t, tx.Commit())
	got := [2]int{<-ch[0], <-ch[1]}
	t.Logf("已验证两个等待连接，放行顺序 %v，按原请求顺序返回 %v", order, got)
	return got
}

// blockers69 仅统计由本次持锁连接直接或间接阻塞的不同后端，排除旁路活动。
const blockers69 = `WITH RECURSIVE chain(pid) AS (
 SELECT pg_backend_pid()
 UNION
 SELECT l.pid FROM chain c JOIN pg_locks l ON NOT l.granted AND c.pid=ANY(pg_blocking_pids(l.pid))
)
SELECT count(*)-1 FROM chain`

// wait69 数据库确认等待后立即推进，不用固定延时决定先后。
func wait69(t *testing.T, tx *sql.Tx, result <-chan int, want int) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for {
		select {
		case status := <-result:
			t.Fatalf("第 %d 个动作没有进入锁等待，返回 %d", want, status)
		default:
		}
		// 通过同一阻塞者观察锁图，超时或观测缺失均失败。
		var n int
		ensure(t, tx.QueryRowContext(ctx, blockers69).Scan(&n))
		if n == want {
			return
		}
		if n > want {
			t.Fatal("存在额外等待连接")
		}
	}
}

// facts69 核对工作、占用及释放版本、执行、决定、交接和投递的实际行内容。
const facts69 = `SELECT encode(sha256(convert_to(jsonb_build_array(
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_employment w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_segment w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_seat w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_claim w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_execution w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_effect w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_instruction w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_decision w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_followup w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_handoff w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_delivery w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_per_counter w),
 (SELECT jsonb_agg(w ORDER BY id) FROM hcm_task w))::text,'UTF8')),'hex')`

// replay69 丢弃首个响应正文，重建服务、重新登录再以原凭据重试。
func replay69(t *testing.T, f *fixture, q object, want int) {
	db, _ := guardDB14(t, f)
	var before, after string
	ensure(t, db.QueryRowContext(t.Context(), facts69).Scan(&before))
	restartPersonnel(t, f)
	f.call(t, approvalPath+"change", q, want)
	ensure(t, db.QueryRowContext(t.Context(), facts69).Scan(&after))
	if before == "" || before != after {
		t.Fatal("重启或重放改变工作、释放、决定或交接")
	}
}

// approval69 审批与撤回竞争同一待办；校验实际赢家而非只数两个返回码。
func approval69(t *testing.T, reverse bool) {
	a := approvalSetup(t)
	out := a.submitApproval(t)
	approve, withdraw := approvalAction(out, "APPROVE"), approvalAction(out, "WITHDRAW")
	got := order69{reverse: reverse, approval: !reverse}.run(t, a.fixture, [2]act69{change69(t, a.checker, approve), change69(t, a.reader, withdraw)})
	a.checkRace(t)
	if reverse {
		if got != [2]int{409, 200} {
			t.Fatal("撤回未先完成")
		}
		a.released(t, "WITHDRAWN")
		replay69(t, a.reader, withdraw, 200)
		return
	}
	// 审批先完成只能创建一条执行。
	if got != [2]int{200, 409} || a.db.Client.HcmExecution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("批准未先完成")
	}
	replay69(t, a.checker, approve, 200)
}

// revoke69 管理端撤销直授与终审抢占同一账号，撤权生效后旧预览必须拒绝。
func revoke69(t *testing.T, reverse bool) {
	a := approvalSetup(t)
	q := approvalAction(a.submitApproval(t), "APPROVE")
	revoke := directRequest(t, a.fixture, a.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = a.grant["id"], a.grant["version"]
	if a.call(t, accessRoot+"preview", revoke, 200)["tasks"] != "1" {
		t.Fatal("撤权未发现开放待办")
	}
	got := order69{reverse: reverse, approval: reverse}.run(t, a.fixture, [2]act69{post69(t, a.fixture, accessRoot+"apply", revoke), change69(t, a.checker, q)})
	ctx := viewer.NewSystemViewerContext(t.Context())
	n := a.db.Client.HcmExecution.Query().CountX(ctx)
	// 已批准的单据不会因稍后停权而撤回。
	if reverse {
		if got != [2]int{409, 200} || n != 1 {
			t.Fatal("批准未生效或撤权预览没有失效")
		}
		refresh69(t, a, revoke)
	} else if got != [2]int{200, 403} || n != 0 {
		t.Fatal("撤权后仍能审批")
	}
	replay69(t, a.checker, q, 403)
}

// refresh69 审批完成后撤权影响改变，必须按最新待办数重新预览。
func refresh69(t *testing.T, a *approvalEnv, old object) {
	next := directRequest(t, a.fixture, a.account, "REVOKE")
	if next["guardVersion"] != old["guardVersion"] {
		t.Fatal("批准意外改变企业版本")
	}
	next["recordId"], next["recordVersion"] = old["recordId"], old["recordVersion"]
	if a.call(t, accessRoot+"preview", next, 200)["tasks"] != "0" {
		t.Fatal("批准后仍有待办")
	}
	a.call(t, accessRoot+"apply", next, 200)
	if a.db.Client.HcmExecution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("撤权改变已批准执行")
	}
}

// seat69 两份独立原单争同一编制单位，失败方不得消耗永久号或写出另一工作。
func seat69(t *testing.T, reverse bool) {
	a := onboardSetup(t)
	left := onboardFixture(t, a)
	secondOrigin(t, a, "co1")
	right := maps.Clone(left)
	right["sourceKey"] = "row-b"
	q1 := entryAction(freeReady(t, a, left, "unit1"), "DISPATCH")
	q2 := entryAction(freeReady(t, a, right, "unit1"), "DISPATCH")
	got := ordered69(t, a.fixture, reverse, [2]act69{change69(t, a.reader, q1), change69(t, a.reader, q2)})
	// 原执行入口允许失败方留待查回执；不能冒充第二个成功事实。
	if reverse {
		q1, q2 = q2, q1
		got = [2]int{got[1], got[0]}
	}
	if got[0] != 200 || got[1] != 409 && got[1] != 200 {
		t.Fatal("争额结果异常")
	}
	verifySeat69(t, a, q1)
	replay69(t, a.reader, q1, 200)
	replay69(t, a.reader, q2, got[1])
	verifySeat69(t, a, q1)
}

// verifySeat69 只准先取得企业锁的原修订产生正式工作。
func verifySeat69(t *testing.T, a *approvalEnv, q object) {
	verifyOnboard(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	win := db.HcmPerClaim.Query().Where(hcmperclaim.State("APPLIED")).OnlyX(ctx)
	if fmt.Sprint(db.HcmRevision.GetX(ctx, win.RevisionID).CaseID) != q["caseId"] || db.HcmPerCounter.Query().OnlyX(ctx).NextValue != 8 {
		t.Fatal("胜出修订或编号消耗错误")
	}
}

// cancelActors69 预先分别配置两名可提出和复核的不同自然人。
func cancelActors69(t *testing.T) *closing0017 {
	a := move0017(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	perDirect(t, a.fixture, float64(id), "term_cancel")
	perDirect(t, a.fixture, a.account, "term_cancel_confirm")
	return a
}

// cancel69 两人只能生成一笔首签，由另一人确认。
func cancel69(t *testing.T, reverse bool) {
	a := cancelActors69(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	first, second := a.checker, a.officer
	q1, q2 := cancel0017(a.ready, "CANCEL"), cancel0017(a.ready, "CANCEL")
	got := ordered69(t, a.fixture, reverse, [2]act69{change69(t, first, q1), change69(t, second, q2)})
	if reverse {
		first, second = second, first
		q1 = q2
		got = [2]int{got[1], got[0]}
	}
	// 首签既不能关单，也不能由同一人再确认。
	if got != [2]int{200, 409} || a.db.Client.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("首签未互斥")
	}
	waiting := first.call(t, approvalPath+"change", q1, 200)
	confirm := cancel0017(waiting, "CONFIRM_CANCEL")
	first.call(t, approvalPath+"preview", confirm, 403)
	approvalConfirm(t, second, confirm)
	a.closed(t)
	replay69(t, second, confirm, 200)
	a.closed(t)
}

// unlock69 用 0017 的真实锁行撤销和旧终止签名交错，已解锁不得用旧依据关单。
func unlock69(t *testing.T, reverse bool) {
	a := move0017(t)
	lock := a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	q := endRequest(blocked)
	got := ordered69(t, a.fixture, reverse, [2]act69{release69(t, a, lock), change69(t, a.officer, q)})
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	if db.HcmPerPeriodLock.GetX(ctx, lock.ID).RevokedAt == nil {
		t.Fatal("锁未实际解除")
	}
	// 先关单时后到的解锁不得复活已封代的指令。
	if reverse {
		if got != [2]int{200, 200} {
			t.Fatal("先终止未生效")
		}
		a.closed(t)
		replay69(t, a.officer, q, 200)
		return
	}
	invalid69(t, a, got, blocked)
	replay69(t, a.officer, q, 409)
}

// invalid69 撤锁先到，旧签名独立记失效，不能提前退还。
func invalid69(t *testing.T, a *closing0017, got [2]int, blocked object) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	if got != [2]int{200, 409} || db.HcmPerDecision.Query().Where(hcmperdecision.State("INVALID")).CountX(ctx) != 1 {
		t.Fatal("解锁后未留失效证据")
	}
	a.blocked(t, blocked)
}

// release69 沿用 0017 样本的外部解锁事实，只在企业锁下撤销本例的一行。
func release69(t *testing.T, a *closing0017, lock *ent.HcmPerPeriodLock) act69 {
	ctx := viewer.NewSystemViewerContext(t.Context())
	return func() int {
		out := roles.AttemptTransaction(ctx, a.db.Client, func(tx *ent.Tx) error {
			if _, err := roles.LockPersonnel(ctx, tx, roles.Actor{TenantID: 1, UserID: 1}, roles.AccountOperation{}); err != nil {
				return err
			}
			return tx.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).Exec(ctx)
		})
		if out.Err != nil {
			return 0
		}
		return 200
	}
}

// TestPER0069Interrupt 终止回执写入中断，重新建立服务后按原签名续办并再重放。
func TestPER0069Interrupt(t *testing.T) {
	a := move0017(t)
	a.lock(t)
	b := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	q := pendingAction(t, a.officer, endRequest(b))
	db, _ := guardDB14(t, a.fixture)
	var before, failed string
	ensure(t, db.QueryRowContext(t.Context(), facts69).Scan(&before))
	rejectPER0010Event(a.db.Client)
	a.officer.call(t, approvalPath+"change", q, 503)
	ensure(t, db.QueryRowContext(t.Context(), facts69).Scan(&failed))
	if before != failed {
		t.Fatal("故障回滚未保留原事实")
	}
	// 未成功的事件不能产生半笔释放，重新登录后才能继续。
	a.blocked(t, b)
	restartPersonnel(t, a.officer)
	reasonVault0016(t, a.officer)
	a.officer.call(t, approvalPath+"change", q, 200)
	replay69(t, a.officer, q, 200)
	a.closed(t)
}
