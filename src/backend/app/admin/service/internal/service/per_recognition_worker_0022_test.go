// 后台任务共享执行位，忽略取消的旧读取退出前不得让新任务再取照片。
package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// timeoutSlotEnv22 保存共享执行位超时场景的合成引擎和可观察状态。
type timeoutSlotEnv22 struct {
	release  chan struct{}      // 放行阻塞的合成读取
	unblock  func()             // 仅一次放行
	finished chan struct{}      // 旧读取已返回
	finish   sync.Once          // 只关闭一次完成信号
	calls    atomic.Int32       // 合成读取调用次数
	worker   *RecognitionWorker // 共享执行位工作器
	repo     *repo22            // 合成识别仓储
}

// newTimeoutSlotEnv22 构造不遵守取消的合成读取，超时后仍占用执行位。
func newTimeoutSlotEnv22(t *testing.T) *timeoutSlotEnv22 {
	t.Helper()
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	h := &timeoutSlotEnv22{release: release, unblock: unblock, finished: make(chan struct{}), repo: &repo22{}}
	// 合成读取忽略取消信号，直到测试显式放行。
	cfg := LocalRecognition{Enabled: true, Reader: h.engine(), Version: "synthetic", Timeout: 20 * time.Millisecond}
	h.worker = &RecognitionWorker{Config: cfg, slot: make(chan struct{}, 1)}
	watchdog := time.AfterFunc(2*time.Second, unblock)
	t.Cleanup(func() {
		watchdog.Stop()
		unblock()
	})
	return h
}

// engine 构造忽略取消、直到测试放行才返回的合成读取。
func (h *timeoutSlotEnv22) engine() reader22 {
	return reader22(func(context.Context, per.PhotoField, []byte) (per.Observation, error) {
		h.calls.Add(1)
		<-h.release
		h.finish.Do(func() { close(h.finished) })
		return per.Observation{Text: "合成人"}, nil
	})
}

// TestPER0022WorkerSharedTimeoutSlot 超时未退出的读取继续占位，后续任务转人工不取图。
func TestPER0022WorkerSharedTimeoutSlot(t *testing.T) {
	h := newTimeoutSlotEnv22(t)
	h.checkHeld(t)
	// 放行旧读取并等待共享执行位释放后再执行第三个任务。
	h.unblock()
	<-h.finished
	waitSlotFree22(t, h.worker.slot)
	h.checkResumed(t)
}

// checkHeld 核对首个任务超时后第二个任务不取图且引擎不再被调用。
func (h *timeoutSlotEnv22) checkHeld(t *testing.T) {
	t.Helper()
	result, err := h.worker.service(h.repo).Run(t.Context(), job22())
	if err != nil || result.Result != per.NoReading || h.repo.reads != 1 || h.calls.Load() != 1 {
		t.Fatal("首个超时任务未按预期转人工")
	}
	result, err = h.worker.service(h.repo).Run(t.Context(), job22())
	if err != nil || result.Result != per.NoReading || h.repo.reads != 1 || h.calls.Load() != 1 || h.repo.writes != 2 {
		t.Fatal("超时读取未退出时新任务仍取图")
	}
}

// checkResumed 核对旧读取退出后共享执行位恢复并可再次取图。
func (h *timeoutSlotEnv22) checkResumed(t *testing.T) {
	t.Helper()
	result, err := h.worker.service(h.repo).Run(t.Context(), job22())
	if err != nil || result.Result != per.Same || h.repo.reads != 2 || h.calls.Load() != 2 {
		t.Fatal("旧读取退出后执行位未恢复")
	}
}

// waitSlotFree22 等待超时读取的延迟释放完成。
func waitSlotFree22(t *testing.T, slot chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for len(slot) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("超时读取退出后未释放执行位")
		}
		time.Sleep(time.Millisecond)
	}
}
