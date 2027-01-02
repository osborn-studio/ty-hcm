// 停机时等待正在生成的导出和导入。任务状态在数据库里，没等到也不会丢单。
package directory

import (
	"context"
	"sync"
)

// personnelJobs 登记本进程正在生成的导出和导入。
var personnelJobs personnelJobGroup

// personnelJobGroup 是可以边等边登记的任务计数。
// 停机超时后旧请求可能还在登记新任务，标准库的 WaitGroup 遇到这种并行会让进程崩溃，所以用锁计数。
type personnelJobGroup struct {
	mu   sync.Mutex    // 保护下面两项
	busy int           // 还没有结束的任务数，含排队等名额的
	idle chan struct{} // 全部结束时关闭，每次从零开始时换新的
}

// start 先登记再启动，返回以后开始的等待一定能看到这个任务。
func (g *personnelJobGroup) start(work func()) {
	g.mu.Lock()
	// 上一轮的通知已经关闭，不能重复使用。
	if g.busy == 0 {
		g.idle = make(chan struct{})
	}
	g.busy++
	g.mu.Unlock()
	go func() {
		defer g.finish()
		work()
	}()
}

// finish 最后一个任务结束时通知等待方。
func (g *personnelJobGroup) finish() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.busy--
	if g.busy == 0 {
		close(g.idle)
	}
}

// wait 没有任务时立刻返回，到时限也返回，不取消任务。
func (g *personnelJobGroup) wait(ctx context.Context) error {
	g.mu.Lock()
	busy, idle := g.busy, g.idle
	g.mu.Unlock()
	if busy == 0 {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// WaitPersonnelJobs 等待在办的导出和导入，到时限就返回，不强行中断。
func WaitPersonnelJobs(ctx context.Context) error {
	return personnelJobs.wait(ctx)
}
