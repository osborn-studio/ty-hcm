// 取消满三十天的专号停用由唯一服务按分钟触发，与导出清理共用同一人事写入开关。
package main

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// entryExpiryInterval 固定每分钟触发一次，不提供关闭或调长间隔的开关。
const entryExpiryInterval = time.Minute

// entryExpiryBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const entryExpiryBudget = 50 * time.Second

// startPersonnelEntryExpiry 仅具备人事后台资格的唯一服务启动专号到期停用，返回退出时的停止函数和是否已启动。
// 登录和请求的读取侧按当前工作立即判断，不依赖本任务。
func startPersonnelEntryExpiry(db *ent.Client) (func(), bool) {
	if !personnelCleanupEnabled() {
		return func() {}, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	var done sync.WaitGroup
	done.Add(1)
	go entryExpiryLoop(ctx, &done, db)
	// 退出时先取消在途触发，再等待当前批次归还行锁。
	return func() {
		cancel()
		done.Wait()
	}, true
}

// entryExpiryLoop 首次立即执行，其后按固定间隔触发，取消后立即结束。
func entryExpiryLoop(ctx context.Context, done *sync.WaitGroup, db *ent.Client) {
	defer done.Done()
	// 首次启动即处理上一次运行遗留的到期任务。
	entryExpiryRound(ctx, db)
	ticker := time.NewTicker(entryExpiryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			entryExpiryRound(ctx, db)
		}
	}
}

// entryExpiryRound 单轮使用系统视图限时处理，失败只记录分类并留待下一轮重试。
func entryExpiryRound(parent context.Context, db *ent.Client) {
	// 后台意外中断只记录分类，不能带着唯一服务一起退出。
	defer func() {
		if recover() != nil {
			log.Print("PER_ENTRY_EXPIRY_INTERRUPTED")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, entryExpiryBudget)
	defer cancel()
	// 系统视图不受企业范围限制，也不写入经办身份。
	at, err := data.EntryExpiryNow(viewer.NewSystemViewerContext(ctx), db)
	if err != nil {
		// 未安装控制行的空库或启动退出都不算失败。
		if !errors.Is(err, context.Canceled) && !errors.Is(err, roles.ErrNotFound) {
			log.Printf("PER_ENTRY_EXPIRY_FAILED %v", err)
		}
		return
	}
	_, err = data.RunDueEntryExpiry(viewer.NewSystemViewerContext(ctx), db, at)
	// 退出触发的取消不算失败，其余失败留待下一轮重试。
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("PER_ENTRY_EXPIRY_FAILED %v", err)
	}
}
