// 离职到期停权由唯一服务在后台按分钟触发，与导出清理共用同一人事真实写入开关。
package main

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
)

// personnelExitCutInterval 固定每分钟触发一次，不提供关闭或调长间隔的开关。
const personnelExitCutInterval = time.Minute

// personnelExitCutBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const personnelExitCutBudget = 50 * time.Second

// startPersonnelBackground 导出清理和离职到期停权共用同一开关，返回退出时依次等待二者的停止函数。
// 登录、刷新和请求的读取侧按截止立即阻断，不依赖这两个后台任务。
func startPersonnelBackground(db *ent.Client) func() {
	stopCleanup := startPersonnelCleanup(db)
	stopExitCut, _ := startPersonnelExitCut(db)
	stopPurge, _ := startPersonnelPurge(db)
	stopSweep, _ := startPersonnelUploadSweep(db)
	// 与启动相反的顺序停止，先结束暂存清理和到期清除再结束其余任务。
	return func() {
		stopSweep()
		stopPurge()
		stopExitCut()
		stopCleanup()
	}
}

// startPersonnelExitCut 仅具备人事后台资格的唯一服务启动到期停权，返回退出时的停止函数和是否已启动。
// 登录、刷新和请求的读取侧按截止立即阻断，不依赖本任务。
func startPersonnelExitCut(db *ent.Client) (func(), bool) {
	task := personnelTask{interval: personnelExitCutInterval, budget: personnelExitCutBudget, code: "PER_EXIT_CUT", run: directory.RunDueExitCuts}
	return task.start(db)
}
