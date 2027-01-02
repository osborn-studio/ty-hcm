// 事项 58 独立进程时钟与业务前置。按账套日移动，不改宿主机、权限表或外部服务。
package server_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/service"
)

var roundExit *formalExit52         // 仅保存本进程从正式流程生效的甲公司工作
var roundLock *ent.HcmPerPeriodLock // 指向本案唯一新建的锁期
var roundVisit *registeredExecution // 原经办离任时进行核实的待到岗单
var roundLogin atomic.Int64         // 登录模块相对真实时刻的偏移，只在明确要求时跟上业务日

// roundLong 这些分组要推进到资料清除日，经办授权和清除任务都须覆盖到那一天。
func roundLong() bool {
	switch roundMode() {
	case "salary", "dispute", "retain", "cancelled", "cancelled-late":
		return true
	}
	return false
}

// roundStandalone 这些分组需要唯一离职或独立新表，不能同时发四张主线入职。
func roundStandalone() bool {
	switch roundMode() {
	case "replace", "withdraw-replace", "number-a", "number-b", "waiting-a", "waiting-b", "salary", "dispute", "cut", "cut-return", "cut-withdraw", "cross", "merge-a", "merge-b", "exit-right", "first", "second", "pair", "invalid", "legacy", "proof-only":
		return true
	}
	return false
}

// roundExitSample 在获得批准权限之前只记录任职，不写离职单据。
func roundExitSample(x *formal0037, job *ent.HcmPerEmployment) {
	switch roundMode() {
	case "replace", "withdraw-replace", "salary", "dispute", "cut", "cut-return", "cut-withdraw", "cross", "exit-right":
		roundExit = &formalExit52{formal0037: x, job: job, last: job.ValidFrom}
	}
}

// roundExitReady 通过真实离职送审、批准和乙公司实名登记建立跨日样本。
func roundExitReady(t *testing.T, a *formalMove7) {
	roundOfficer(t, a)
	if roundMode() == "merge-b" {
		a.publishExitRule52(t, "co2")
	}
	if roundExit == nil {
		return
	}
	if roundMode() == "replace" || roundMode() == "withdraw-replace" {
		roundSubstitute(t, a)
		return
	}
	roundExit.issue52(t)
	if roundMode() == "cut" || roundMode() == "cut-return" || roundMode() == "cut-withdraw" {
		x := a.formal0037
		x.prepareApplicant0037(t, formalApplicant0037{Existing: roundExit.job.PersonID, Company: "co2", Entry: a.date7(2)})
		x.register0037(t)
		x.day = x.today0037()
	}
}

// roundStart 保存初始业务日，离任前保留原经办尚未失权的对照。
func roundStart(t *testing.T, x *formal0037) {
	if roundMode() == "" {
		return
	}
	ensure(t, os.WriteFile(filepath.Join(os.TempDir(), "base-day"), []byte(x.today0037()), 0600))
	// 这几组要看清除日当天还能不能打开原件，查看期限须和业务日用同一个钟。
	switch roundMode() {
	case "salary", "dispute", "retain":
		x.alignRetention()
	}
}

// roundLeave 与正式离任场景相同，撤销特定旧授权并结束原工作与绑定，保留负责人资格做反查。
func roundLeave(t *testing.T, x *formal0037) {
	if roundVisit == nil {
		t.Fatal("未准备待到岗原单")
	}
	end, err := time.Parse(time.DateOnly, x.today0037())
	ensure(t, err)
	// 离任人的旧工作用自己的入职修订，不和待到岗员工共用。
	roundVisit.leaveOwner16(t, end)
	roundVisit = nil
}

// roundCommand 只读专属目录中已原子发布的命令，错误不发完成回执。
func roundCommand(t *testing.T, x *formal0037, root string) {
	path := filepath.Join(root, "round.in")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	ensure(t, err)
	switch string(raw) {
	case "regrant":
		roundRegrant(t, x)
	case "leave":
		roundLeave(t, x)
	case "depart":
		roundDepart(t, x)
	case "reduce":
		roundReduce(t, x)
	case "login":
		// 先核对旧登录已被结束，再推进登录时刻，不能拿会话自然到期当作结束。
		roundLogin.Store(x.offset.Load())
	case "unlock":
		if roundLock == nil {
			t.Fatal("无本案锁期")
		}
		x.db.Client.HcmPerPeriodLock.UpdateOne(roundLock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
		roundLock = nil
	case "freeze":
		roundFreeze(t, x)
	case "middle":
		roundMiddle(t, x)
	default:
		roundTick(t, x, string(raw))
	}
	ensure(t, os.Rename(path, filepath.Join(root, "round.done")))
}

// roundMiddle 计划后天、今天报到，只锁中间日，避免把实际日受锁当作回归成功。
func roundMiddle(t *testing.T, x *formal0037) {
	if branchStop == nil || roundMode() != "middle" {
		t.Fatal("需要隔日计划")
	}
	a := approvedVisit(t, branchStop)
	day := employmentDate(t, x).date7(1)
	roundLock = arrivalLock44(t, x, a, day)
}

// roundTick 隔离服务使用正式截止及清除任务，不把墙钟改到未来。
func roundTick(t *testing.T, x *formal0037, command string) {
	base, err := os.ReadFile(filepath.Join(os.TempDir(), "base-day"))
	ensure(t, err)
	day, err := time.Parse(time.DateOnly, string(base))
	ensure(t, err)
	target := roundDate(t, day, command).Format(time.DateOnly)
	if target < x.today0037() {
		t.Fatal("禁止业务日倒退")
	}
	if command == "cut" || command == "next" {
		employmentDate(t, x).nextDayStart7(t)
	} else if target != x.today0037() {
		// 同一天只补跑任务。重设时刻会退回当天中午，刚办结的事项就成了以后的事。
		x.choose0037(t, target)
	}
	if x.today0037() != target {
		t.Fatal("未到指定业务日")
	}
	now := time.Now().Add(time.Duration(x.offset.Load())).UTC()
	if command == "cut" {
		n, err := directory.RunDueExitCuts(x.ctx, x.db.Client, now)
		ensure(t, err)
		if n != 1 {
			t.Fatalf("需要唯一截止任务，实际 %d", n)
		}
	}
	if roundLong() && command != "cut" {
		roundPurge(t, x, now)
	}
}

// roundDate 从末日次日算六个月。对应日不存在时取下月首日。
func roundDate(t *testing.T, start time.Time, command string) time.Time {
	for key, n := range map[string]int{"cut": 1, "next": 1, "later": 2, "keep": 30, "expired": 31} {
		if command == key {
			return start.AddDate(0, 0, n)
		}
	}
	first := start.AddDate(0, 0, 1)
	due := first.AddDate(0, 6, 0)
	if due.Day() != first.Day() {
		due = due.AddDate(0, 0, 1-due.Day())
	}
	switch command {
	case "before":
		return due.AddDate(0, 0, -1)
	case "due":
		return due
	case "after":
		return due.AddDate(0, 0, 1)
	default:
		t.Fatal("未约定的测试时点")
	}
	return time.Time{}
}

// roundPurge 暂缓时仍要由页面查明原因，不能凭任务返回行数判断已清除。
func roundPurge(t *testing.T, x *formal0037, now time.Time) {
	_, err := service.RunDuePurgesWith(x.ctx, x.db.Client, x.keys, service.DuePurgeDeps{At: now, Now: x.now, Journal: newJournalServer56()})
	if !errors.Is(err, data.ErrPurgePending) {
		ensure(t, err)
	}
}

// roundReduce 模拟提交后才获批的名额调减，只在本库一店对应岗位生效。
func roundReduce(t *testing.T, x *formal0037) {
	if roundMode() != "reduce" {
		t.Fatal("非缩编用例")
	}
	updated := 0
	for _, row := range x.db.Client.HcmPerCapacity.Query().AllX(x.ctx) {
		if row.QuotaKey == "quota1" {
			x.db.Client.HcmPerCapacity.UpdateOne(row).SetLimitCount(1).AddVersion(1).ExecX(x.ctx)
			updated++
		}
	}
	if updated == 0 {
		t.Fatal("无目标岗位名额")
	}
}

// TestBrowserRoundCalendar 验证闰年及短月不存在同日时进入下月首日。
func TestBrowserRoundCalendar(t *testing.T) {
	for last, expected := range map[string]string{"2028-01-30": "2028-07-31", "2027-08-30": "2028-03-01", "2028-08-28": "2029-03-01", "2026-12-31": "2027-07-01"} {
		start, err := time.Parse(time.DateOnly, last)
		ensure(t, err)
		due := roundDate(t, start, "due")
		if due.Format(time.DateOnly) != expected || !roundDate(t, start, "before").AddDate(0, 0, 1).Equal(due) || !roundDate(t, start, "after").Equal(due.AddDate(0, 0, 1)) {
			t.Fatalf("最后工作日 %s 的保留期计算错误", last)
		}
	}
}

// roundSubstitute 原发起人与替代申请人分开。独立人先正式核实失权，替代申请及重新批准留给页面。
func roundSubstitute(t *testing.T, a *formalMove7) {
	a.grant7(t, a.reader, "exit_replace", "a")
	a.grant7(t, a.checker, "verify_exit_replacement", "a")
	agent := reviewAgent28(t, a.formal0037, "retired", "handle")
	a.grant7(t, agent, "exit", "a")
	prior := a.reader
	a.reader = agent
	roundExit.issue52(t)
	a.reader = prior
	db := a.db.Client
	owner := db.HcmPerExitCurrent.Query().OnlyX(a.ctx).SubmitBindingID
	if db.HcmPersonBinding.GetX(a.ctx, owner).PersonKey != "retired" {
		t.Fatal("原单经办归属不符")
	}
	db.HcmPersonBinding.UpdateOneID(owner).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(a.ctx)
	approvalConfirm(t, a.checker, entryAction(roundExit.ready, "VERIFY_EXIT_REPLACEMENT"))
}
