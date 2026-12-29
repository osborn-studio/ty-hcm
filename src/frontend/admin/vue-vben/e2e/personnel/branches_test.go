// 卡 0018 补充验收只在独立进程读取本轮合成原单的编制状态。
package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// 仅保存当前测试进程创建的原单，按准备顺序绑定用途。
var branchCases = map[int]int64{} // 申请号与版本分开跟踪
var branchStop *e2eCase           // 独立终止的待报到原单

// branchEnabled 保持主线和其他分组的办理顺序。
func branchEnabled() bool { return os.Getenv("PER_BRANCH_FIXTURE") == "1" }

// branchCase 记录申请号，审批退回后仍沿用原单核查新版。
func branchCase(t *testing.T, n int, e *e2eCase) {
	id, err := strconv.ParseInt(e.caseID, 10, 64)
	ensure(t, err)
	branchCases[n] = id
	// 原单安排变化时由本人在独立会话重新确认。
	if n == 2 {
		path := filepath.Join(os.Getenv("PER_RUN"), "reconfirm")
		ensure(t, os.WriteFile(path, []byte(e.login), 0600))
		t.Cleanup(func() { ensure(t, os.Remove(path)) })
	}
}

// branchStages 独立准备未来改期和实到受锁原单，不复用未入职样本。
func branchStages(t *testing.T, x *formal0037) {
	reviewAgent28(t, x, "resolver", "recover", "exception_return", "execute", "terminate", "entry", "verify")
	today, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	// 两单原计划分别在次日、后日。
	for i, name := range []string{"合成改期员", "合成终止员"} {
		x.day = today.AddDate(0, 0, i+1).Format(time.DateOnly)
		x.person = (formalApplicant0037{Name: name}).applicant0037(14 + i)
		e := e2eIssue(t, x, e2eMode{mode: "SELF"})
		browserActivate(t, x, e.login)
		e.x, e.token = x, e2eLogin(t, x.fixture, e.login, os.Getenv("PER_PASSWORD"))
		browserAdvance(t, &e, 4+i)
		branchCase(t, 4+i, &e)
		if i == 1 {
			branchStop = &e
		}
	}
	x.day = today.Format(time.DateOnly)
}

// branchCommand 只接受测试进程的本机文件信号，不注册服务入口。
func branchCommand(t *testing.T, x *formal0037, root string) {
	lock := filepath.Join(root, "lock-day")
	if _, err := os.Stat(lock); err == nil {
		// 浏览器登录会结束原来会话，重新以本次隔离环境的经办账号登录。
		x.reader.token = e2eLogin(t, x.reader, "unified_member", os.Getenv("PER_PASSWORD"))
		a := approvedVisit(t, branchStop)
		arrivalLock44(t, x, a, x.day)
		report := a.report42(t, x.day, "97")
		a.inspect42(t, report["arrivalId"].(string), 200)
		ensure(t, os.Rename(lock, filepath.Join(root, "locked")))
	}
	// 只按需回读合成数据，不记录员工内容、凭据或表单。
	state := filepath.Join(root, "read-seats")
	if _, err := os.Stat(state); err == nil {
		ensure(t, os.WriteFile(state, branchSeats(t, x), 0600))
		ensure(t, os.Rename(state, filepath.Join(root, "seats")))
	}
}

// branchSeats 一次读取相关修订和席位，统计原单有效占用与释放。
func branchSeats(t *testing.T, x *formal0037) []byte {
	cases := map[int64]int{}
	counts := map[int]map[string]int{}
	for n, id := range branchCases {
		cases[id] = n
		counts[n] = map[string]int{}
	}
	revs := branchRevisions(x, cases)
	// 改稿后核对新旧版本的席位总数，不能只看最后一条。
	for _, seat := range x.db.Client.HcmPerSeat.Query().AllX(x.ctx) {
		if n, ok := revs[seat.RevisionID]; ok {
			counts[n][seat.State]++
			if seat.State == "HELD" {
				counts[n][seat.ValidFrom.Format(time.DateOnly)]++
			}
		}
	}
	result, err := json.Marshal(counts)
	ensure(t, err)
	return result
}

// branchRevisions 推迟入职时新预留由关联修订接续，同一原单跨修订核算。
func branchRevisions(x *formal0037, cases map[int64]int) map[int64]int {
	for _, d := range x.db.Client.HcmPerDocket.Query().AllX(x.ctx) {
		if n, ok := cases[d.RootCaseID]; ok && d.Kind == "ENTRY_DATE" {
			cases[d.CaseID] = n
		}
	}
	revs := map[int64]int{}
	for _, r := range x.db.Client.HcmRevision.Query().AllX(x.ctx) {
		if n, ok := cases[r.CaseID]; ok {
			revs[r.ID] = n
		}
	}
	return revs
}
