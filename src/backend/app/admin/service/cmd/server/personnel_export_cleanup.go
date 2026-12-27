// 人事后台任务由唯一服务按分钟触发，退出时先取消再等待；导出清理与离职到期停权共用同一开关。
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"time"

	// 后台任务只依赖受控入口和系统视图。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// personnelCleanupInterval 固定每分钟触发一次，不提供关闭或调长间隔的开关。
const personnelCleanupInterval = time.Minute

// personnelCleanupBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const personnelCleanupBudget = 50 * time.Second

// personnelTask 一项人事后台任务：固定间隔触发、单轮限时，失败只记录分类并留待下一轮。
type personnelTask struct {
	interval time.Duration                                              // 固定触发间隔
	budget   time.Duration                                              // 单轮最长处理时间
	code     string                                                     // 日志分类
	run      func(context.Context, *ent.Client, time.Time) (int, error) // 实际处理
}

// startPersonnelCleanup 仅具备人事后台资格的唯一服务启动清理，返回退出时的停止函数。
func startPersonnelCleanup(db *ent.Client) func() {
	cleanup := personnelTask{interval: personnelCleanupInterval, budget: personnelCleanupBudget, code: "PER_EXPORT_CLEANUP", run: perstore.CleanExpiredExports}
	stop, _ := cleanup.start(db)
	return stop
}

// personnelWritesEnabled 人事真实写入开关：同时启用账套隔离与整合模式且不是独立目录。
// 导出清理与离职到期停权共用这一道门，不另设环境变量，也不读取旧入口的停用开关。
func personnelWritesEnabled() bool {
	return os.Getenv("PLAT_BOOKS") == "1" && os.Getenv("PLAT_WORKSPACE") == "1" && os.Getenv("PLAT_DIRECTORY_ONLY") != "1"
}

// start 资格不满足时不启动协程、不连接数据库；启动后首轮立即执行，返回退出时的停止函数和是否已启动。
func (p personnelTask) start(db *ent.Client) (func(), bool) {
	if !personnelWritesEnabled() {
		return func() {}, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	var done sync.WaitGroup
	done.Add(1)
	go p.loop(ctx, &done, db)
	// 退出时先取消在途触发，再等待当前批次归还行锁。
	return func() {
		cancel()
		done.Wait()
	}, true
}

// loop 首次立即执行，其后按固定间隔触发，取消后立即结束。
func (p personnelTask) loop(ctx context.Context, done *sync.WaitGroup, db *ent.Client) {
	defer done.Done()
	// 首次启动即处理上一次运行遗留的到期事项。
	p.round(ctx, db)
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	// 取消后不再等待下一次定时触发，直接结束循环。
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.round(ctx, db)
		}
	}
}

// round 单轮使用系统视图限时处理，失败只记录分类并留待下一轮重试。
func (p personnelTask) round(parent context.Context, db *ent.Client) {
	// 后台意外中断只记录分类，不能带着唯一服务一起退出。
	defer func() {
		if recover() != nil {
			log.Print(p.code + "_INTERRUPTED")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, p.budget)
	defer cancel()
	// 系统视图不受企业范围限制，也不写入经办身份。
	_, err := p.run(viewer.NewSystemViewerContext(ctx), db, time.Now())
	// 退出触发的取消不算失败，其余失败留待下一轮重试。
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("%s_FAILED %v", p.code, err)
	}
}
