// 图45～48，离职追加授权只在专用验收分组启用。
package server_test

import (
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
)

// exitDelayEnabled 只在完整的离职分组内切换到第三天，不影响其他分组。
func exitDelayEnabled() bool {
	return os.Getenv("PER_LIFECYCLE") == "1" && os.Getenv("PER_EXIT") == "1" && os.Getenv("PER_EXIT_DELAY") == "1"
}

// browserExitCatalog 主目录已有撤回，单独追加独立审批人的退回动作。
func browserExitCatalog(rows []object) []object {
	if os.Getenv("PER_EXIT") != "1" {
		return rows
	}
	for _, item := range addReplacementReturn0054([]object{rows[0]}) {
		if item["action"] == "exit_return" {
			rows = append(rows, item)
		}
	}
	return rows
}

// browserExitGrants 不混用入职退回权、离职退回权及原经办撤回权。
func browserExitGrants(t *testing.T, a *formalMove7) {
	if os.Getenv("PER_EXIT") != "1" {
		return
	}
	// 仅延后组的原经办人需要跨过两天后仍可查看一店名册。
	if exitDelayEnabled() {
		a.grant7(t, a.reader, "handle", "a")
	}
	a.grant7(t, a.checker, "exit_return", "a")
	a.grant7(t, a.reader, "exit_withdraw", "a")
	a.grant7(t, a.reader, "restore_exit", "a")
	a.grant7(t, a.checker, "restore_exit_approve", "a")
}

// browserExitDay 延后分组在原截止后第三天核准，兼顾过去和未来两个新日期。
func browserExitDay(t *testing.T, a *formalMove7) {
	if !exitDelayEnabled() {
		a.nextDayStart7(t)
		return
	}
	// 只改当前测试账套的时钟，不改变入职和最后工作日。
	start, err := time.ParseInLocation(time.DateOnly, a.date7(3), a.zone)
	ensure(t, err)
	a.offset.Store(int64(time.Until(start)))
	if a.today0037() != a.date7(3) {
		t.Fatal("未推进到最后工作日后第三天")
	}
}

// browserExitCut 测试环境没有后台调度器，推进租户时刻后按正式入口领取到期任务。
func browserExitCut(t *testing.T, x *formal0037) {
	if os.Getenv("PER_EXIT") != "1" {
		return
	}
	now := time.Now().Add(time.Duration(x.offset.Load()))
	count, err := directory.RunDueExitCuts(x.ctx, x.db.Client, now)
	ensure(t, err)
	want := 1
	// 专用分组的两份原离职均已获批，两份停权任务都要执行。
	if exitDelayEnabled() {
		want = 2
	}
	if count != want {
		t.Fatalf("离职截止应处理 %d 项，实际 %d", want, count)
	}
}
