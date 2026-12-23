// 人事导出到期清理由唯一服务在后台按分钟触发，退出时先取消再等待。
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"time"

	// 后台清理只依赖受控清理入口和系统视图。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// personnelCleanupInterval 固定每分钟触发一次，不提供关闭或调长间隔的开关。
const personnelCleanupInterval = time.Minute

// personnelCleanupBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const personnelCleanupBudget = 50 * time.Second

// startPersonnelCleanup 仅账套整合模式的唯一服务启动后台清理，返回退出时的停止函数。
func startPersonnelCleanup(db *ent.Client) func() {
	// 其他启动形态不持有清理资格，停止函数保持空操作。
	if !personnelCleanupEnabled() {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	var done sync.WaitGroup
	done.Add(1)
	go personnelCleanupLoop(ctx, &done, db)
	// 退出时先取消在途触发，再等待当前批次归还行锁。
	return func() {
		cancel()
		done.Wait()
	}
}

// personnelCleanupEnabled 只有同时启用账套隔离与整合模式且不是独立目录时才启动清理。
func personnelCleanupEnabled() bool {
	return os.Getenv("PLAT_BOOKS") == "1" && os.Getenv("PLAT_WORKSPACE") == "1" && os.Getenv("PLAT_DIRECTORY_ONLY") != "1"
}

// personnelCleanupLoop 首次立即执行，其后按固定间隔触发，取消后立即结束。
func personnelCleanupLoop(ctx context.Context, done *sync.WaitGroup, db *ent.Client) {
	defer done.Done()
	// 首次启动即处理上一次运行遗留的到期文件。
	personnelCleanupRound(ctx, db)
	ticker := time.NewTicker(personnelCleanupInterval)
	defer ticker.Stop()
	// 取消后不再等待下一次定时触发，直接结束循环。
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			personnelCleanupRound(ctx, db)
		}
	}
}

// personnelCleanupRound 单轮使用系统视图限时处理，失败只记录分类并留待下一轮重试。
func personnelCleanupRound(parent context.Context, db *ent.Client) {
	// 后台意外中断只记录分类，不能带着唯一服务一起退出。
	defer func() {
		if recover() != nil {
			log.Print("PER_EXPORT_CLEANUP_INTERRUPTED")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, personnelCleanupBudget)
	defer cancel()
	// 系统视图不受企业范围限制，也不写入经办身份。
	_, err := perstore.CleanExpiredExports(viewer.NewSystemViewerContext(ctx), db, time.Now())
	// 退出触发的取消不算失败，其余失败留待下一轮重试。
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("PER_EXPORT_CLEANUP_FAILED %v", err)
	}
}
