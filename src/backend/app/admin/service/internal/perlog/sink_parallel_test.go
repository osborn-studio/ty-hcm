// 采集器不承诺并发安全时，单行写入也必须保持独占。
package perlog

import (
	"log"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// overlapSink 用原子计数检测写入重叠，避免在测试自身引入数据竞争。
type overlapSink struct {
	active  atomic.Int32 // 当前正在写入的数量
	overlap atomic.Bool  // 是否曾同时进入写入
	calls   atomic.Int32 // 实际写入总数
}

// Write 为并发进入留出时间，记录重叠但不保存内容。
func (w *overlapSink) Write(data []byte) (int, error) {
	if w.active.Add(1) > 1 {
		w.overlap.Store(true)
	}
	defer w.active.Add(-1)
	w.calls.Add(1)
	time.Sleep(time.Millisecond)
	return len(data), nil
}

// TestPER0002CollectorConcurrent 50 个请求同时开始，共用一个只允许串行写入的采集器。
func TestPER0002CollectorConcurrent(t *testing.T) {
	var sink overlapSink
	old := log.Writer()
	log.SetOutput(&sink)
	defer log.SetOutput(old)
	var group sync.WaitGroup
	start := make(chan struct{})
	// 同时释放，不能靠漏掉部分请求避免重叠。
	for range 50 {
		group.Go(func() {
			<-start
			if _, err := Begin(t.Context(), "IMPORT"); err != nil {
				t.Error("并发采集失败")
			}
		})
	}
	close(start)
	group.Wait()
	if sink.overlap.Load() || sink.calls.Load() != 50 {
		t.Fatal("采集写入有重叠或遗漏")
	}
}
