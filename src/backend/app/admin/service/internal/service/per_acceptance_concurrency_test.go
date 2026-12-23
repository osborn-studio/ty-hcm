// 以真实共享名额验证五十并发可同时进入、超额拒绝、归还即恢复，退出时归还全部名额。
package service

import (
	"sync"
	"testing"
)

// perConcurrentEntries 对应 PRD 要求的同时并发人数，也是共享名额必须容纳的请求数。
const perConcurrentEntries = 50

// perSlotGate 汇总一次并发进入的协同信号，缓冲区按最大并发数预留以免请求阻塞。
type perSlotGate struct {
	entered  chan bool      // 各请求回传是否取得名额
	release  chan struct{}  // 放行信号：发送一次归还一个，关闭则全部归还
	released chan struct{}  // 持有者归还完成的确认
	workers  sync.WaitGroup // 等待全部请求退出
	own      int            // 本用例直接取得的名额数
}

// newPerSlotGate 确认共享名额空闲后建立协同信号，并登记退出时归还全部名额。
func newPerSlotGate(t *testing.T) *perSlotGate {
	// 共享名额必须从空闲开始，避免把其他用例的占用误判为容量不足。
	if len(personnelSlots) != 0 {
		t.Fatalf("共享名额未从空闲开始，已有 %d 个被占用", len(personnelSlots))
	}
	// 两个缓冲通道按最大并发数预留，请求回传结果和确认时永不阻塞。
	g := &perSlotGate{entered: make(chan bool, perConcurrentEntries), release: make(chan struct{}), released: make(chan struct{}, perConcurrentEntries)}
	// 无论成败，退出时归还全部名额并核对共享名额恢复空闲。
	t.Cleanup(func() { g.releaseAll(t) })
	return g
}

// releaseAll 放行全部请求并等待归还，再归还本用例直接取得的名额。
func (g *perSlotGate) releaseAll(t *testing.T) {
	// 关闭放行信号使全部持有者归还，并等待请求全部退出。
	close(g.release)
	g.workers.Wait()
	// 再归还本用例直接取得的名额。
	g.returnOwn()
	// 退出时共享名额必须恢复空闲，不把占用带给后续用例。
	if len(personnelSlots) != 0 {
		t.Errorf("退出时仍有 %d 个名额未归还", len(personnelSlots))
	}
}

// enter 模拟一个并发请求：非阻塞争取名额，未取得立即结束，取得后持有到放行才归还。
func (g *perSlotGate) enter() {
	defer g.workers.Done()
	// 容量用尽时立即被拒绝，不等待也不重试。
	if !takePersonnelSlot(personnelSlots) {
		g.entered <- false
		return
	}
	// 先回传结果再等待放行，保证用例统计的是仍被持有的名额。
	g.entered <- true
	<-g.release
	<-personnelSlots
	g.released <- struct{}{}
}

// launch 同时发出 count 个并发请求。
func (g *perSlotGate) launch(count int) {
	// 每个请求独占一个协程，模拟各自独立的账号同时进入。
	for i := 0; i < count; i++ {
		g.workers.Add(1)
		go g.enter()
	}
}

// awaitEntered 收齐 count 个请求的回传，返回取得名额的数量。
func (g *perSlotGate) awaitEntered(count int) int {
	held := 0
	// 每个请求恰好回传一次且缓冲充足，逐个收取不会阻塞。
	for i := 0; i < count; i++ {
		taken := <-g.entered
		// 仅统计取得名额的请求。
		if taken {
			held++
		}
	}
	return held
}

// restoreOne 归还一个名额，确认归还后无需等待或重试即可再次取得。
func (g *perSlotGate) restoreOne(t *testing.T) {
	// 只放行一个持有者，并等待其归还完成。
	g.release <- struct{}{}
	<-g.released
	// 归还后必须立即恢复可用，登记为本用例持有以便退出时归还。
	if !takePersonnelSlot(personnelSlots) {
		t.Fatal("归还一个名额后仍不能取得")
	}
	g.own++
}

// returnOwn 归还本用例直接取得的全部名额。
func (g *perSlotGate) returnOwn() {
	// 数量来自取得时的登记，不多归还。
	for i := 0; i < g.own; i++ {
		<-personnelSlots
	}
}

// TestPERAcceptanceConcurrency 依赖真实共享名额及其非阻塞取得，不替换通道。
func TestPERAcceptanceConcurrency(t *testing.T) {
	g := newPerSlotGate(t)
	// 五十个请求同时进入，必须全部取得名额。
	g.launch(perConcurrentEntries)
	if held := g.awaitEntered(perConcurrentEntries); held != perConcurrentEntries {
		t.Fatalf("五十个并发请求仅 %d 个取得名额", held)
	}
	// 满载后第五十一个请求必须立即被拒绝，意外取得的名额由退出清理归还。
	if takePersonnelSlot(personnelSlots) {
		g.own++
		t.Fatal("满载后的超额请求未被拒绝")
	}
	// 归还一个名额后必须立即恢复可用。
	g.restoreOne(t)
}
