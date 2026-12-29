// 图45～48，离职追加授权只在专用验收分组启用。
package server_test

import (
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
)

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
	a.grant7(t, a.checker, "exit_return", "a")
	a.grant7(t, a.reader, "exit_withdraw", "a")
	a.grant7(t, a.reader, "restore_exit", "a")
	a.grant7(t, a.checker, "restore_exit_approve", "a")
}

// browserExitCut 测试环境没有后台调度器，推进租户时刻后按正式入口领取到期任务。
func browserExitCut(t *testing.T, x *formal0037) {
	if os.Getenv("PER_EXIT") != "1" {
		return
	}
	now := time.Now().Add(time.Duration(x.offset.Load()))
	count, err := directory.RunDueExitCuts(x.ctx, x.db.Client, now)
	ensure(t, err)
	if count != 1 {
		t.Fatalf("离职截止应只处理一项，实际 %d", count)
	}
}
