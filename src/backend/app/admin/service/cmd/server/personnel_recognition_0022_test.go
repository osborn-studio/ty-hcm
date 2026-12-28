// 启动入口在未配置本机识别或资料仓储时停用后台任务，不阻塞服务启动。
package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0022RecognitionStartDisabled 缺配置或资料仓储时后台识别不启动。
func TestPER0022RecognitionStartDisabled(t *testing.T) {
	t.Setenv("PLAT_BOOKS", "1")
	t.Setenv("PLAT_WORKSPACE", "1")
	t.Setenv("PLAT_DIRECTORY_ONLY", "")
	for _, platform := range []*service.Platform{nil, {}} {
		stop, started := startPersonnelRecognition(nil, platform)
		if started {
			t.Fatal("缺配置仍启动识别后台")
		}
		stop()
	}
}

// TestPER0022RecognitionLoopCancel 退出取消后识别循环立即返回，不等待下一次分钟触发。
func TestPER0022RecognitionLoopCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var done sync.WaitGroup
	done.Add(1)
	// 使用空工作器只验证循环取消与等待，不触发真实扫描。
	go recognitionLoop(ctx, &done, nil)
	cancel()
	exited := make(chan struct{})
	go func() {
		done.Wait()
		close(exited)
	}()
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("取消后识别循环未退出")
	}
}
