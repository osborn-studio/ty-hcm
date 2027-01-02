// 受理后中断的到岗、改期后到岗和合并档案由唯一服务按分钟接着办，与其他人事任务共用同一写入开关。
package main

import (
	"context"
	"log"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/service"
)

// entryResumeInterval 固定每分钟触发一次，不提供关闭或调长间隔的开关。
const entryResumeInterval = time.Minute

// entryResumeBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const entryResumeBudget = 50 * time.Second

// startPersonnelEntryResume 仅具备人事后台资格的唯一服务启动，返回退出时的停止函数和是否已启动。
// 接着办要核对密封资料，只用正式装配好的平台服务，没有装配资料仓储时不启动。
func startPersonnelEntryResume(db *ent.Client, platform *service.Platform) (func(), bool) {
	if db == nil || platform == nil || platform.Materials == nil {
		return func() {}, false
	}
	task := personnelTask{interval: entryResumeInterval, budget: entryResumeBudget, code: "PER_ENTRY_RESUME",
		run: func(ctx context.Context, db *ent.Client, _ time.Time) (int, error) {
			n, err := platform.ResumePersonnel(ctx, db)
			// 只写条数，每单的编号和追踪号另有安全日志。
			if n > 0 {
				log.Printf("PER_ENTRY_RESUME_DONE %d", n)
			}
			return n, err
		}}
	return task.start(db)
}
