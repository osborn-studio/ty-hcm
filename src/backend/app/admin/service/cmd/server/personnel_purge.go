// 资料到期封闭、清除、混件接办和导入暂存清理由唯一服务在后台按分钟触发。
package main

import (
	"context"
	"log"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/service"
)

// personnelPurgeInterval 固定每分钟触发一次，不提供关闭或调长间隔的开关。
const personnelPurgeInterval = time.Minute

// personnelPurgeBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const personnelPurgeBudget = 50 * time.Second

// startPersonnelPurge 仅具备人事后台资格且已登记企业密钥时启动到期清除，返回停止函数和是否已启动。
func startPersonnelPurge(db *ent.Client) (func(), bool) {
	keys := data.InstalledPersonnelKeys()
	if len(keys.Tenants()) == 0 {
		return func() {}, false
	}
	deps, note := purgeDeps(keys)
	deps.Progress = &service.PurgeProgress{}
	task := personnelTask{interval: personnelPurgeInterval, budget: personnelPurgeBudget, code: "PER_PURGE",
		run: func(ctx context.Context, db *ent.Client, at time.Time) (int, error) {
			round := deps
			round.At = at
			return service.RunDuePurgesWith(ctx, db, keys, round)
		}}
	// 实际启动后才说明是否具备清除条件。
	stop, running := task.start(db)
	if running {
		log.Print(note)
	}
	return stop, running
}

// startPersonnelUploadSweep 仅具备人事后台资格且已登记企业密钥时启动暂存清理。
func startPersonnelUploadSweep(db *ent.Client) (func(), bool) {
	keys := data.InstalledPersonnelKeys()
	if len(keys.Tenants()) == 0 {
		return func() {}, false
	}
	task := personnelTask{interval: personnelPurgeInterval, budget: personnelPurgeBudget, code: "PER_UPLOAD_SWEEP",
		run: func(ctx context.Context, db *ent.Client, at time.Time) (int, error) {
			return service.RunDueUploadSweeps(ctx, db, keys, at)
		}}
	return task.start(db)
}
