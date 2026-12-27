// 归单后的本机识别由唯一服务按分钟触发，退出时先取消在途轮次再等待。
package main

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// recognitionInterval 固定每分钟触发一次，不提供关闭或调长间隔开关。
const recognitionInterval = time.Minute

// recognitionBudget 单轮最长处理时间，短于触发间隔以免轮次叠加。
const recognitionBudget = 50 * time.Second

// startPersonnelRecognition 仅具备人事后台资格且识别已启用时启动，返回停止函数和是否启动。
func startPersonnelRecognition(db *ent.Client, platform *service.Platform) (func(), bool) {
	if db == nil || !personnelRecognitionReady(platform) {
		return func() {}, false
	}
	worker := service.NewRecognitionWorker(db, platform.Materials, platform.RecognitionConfig(), time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	var done sync.WaitGroup
	done.Add(1)
	go recognitionLoop(ctx, &done, worker)
	// 退出时先取消在途触发，再等待当前批次归还行锁。
	return func() {
		cancel()
		done.Wait()
	}, true
}

// personnelRecognitionReady 只有同时具备唯一服务后台资格和已装配本机识别时才启动。
func personnelRecognitionReady(platform *service.Platform) bool {
	return platform != nil && platform.Materials != nil && platform.RecognitionConfig().Enabled && personnelCleanupEnabled()
}

// recognitionLoop 首次立即执行，其后按固定间隔触发，取消后立即结束。
func recognitionLoop(ctx context.Context, done *sync.WaitGroup, worker *service.RecognitionWorker) {
	defer done.Done()
	// 首次启动即接着处理上一次运行遗留的当前版本任务。
	recognitionRound(ctx, worker)
	ticker := time.NewTicker(recognitionInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			recognitionRound(ctx, worker)
		}
	}
}

// recognitionRound 单轮使用系统视图限时处理，异常只记录固定分类并留待下一轮重试。
func recognitionRound(parent context.Context, worker *service.RecognitionWorker) {
	// 后台意外中断只记录分类，不能带着唯一服务一起退出。
	defer func() {
		if recover() != nil {
			log.Print("PER_RECOGNITION_INTERRUPTED")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, recognitionBudget)
	defer cancel()
	// 系统视图不受企业范围限制，也不写入经办身份。
	_, err := worker.Round(viewer.NewSystemViewerContext(ctx), time.Now().UTC())
	// 退出触发的取消不算失败，其余失败只记固定分类。
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Print("PER_RECOGNITION_FAILED")
	}
}
