// 调度实例只在内存保留分页位置。重启从头复核，进度永远不作为清除依据。
package service

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
)

// PurgeProgress 由一个定时任务持有，按企业和阶段独立回绕。
type PurgeProgress struct {
	next      atomic.Pointer[purgePhase] // 超时后优先处理的企业和阶段
	positions sync.Map                   // purgePhase 对应已扫行号
}

// purgePhase 区分不同队列的编号空间。
type purgePhase struct {
	tenant int64  // 所属企业
	stage  string // 重试、开放或关闭
}

// purgeCursor 是单轮起点，允许并发读而不共享可变页内状态。
type purgeCursor struct {
	owner *PurgeProgress // 定时器持有
	key   purgePhase     // 所属队列
	after int64          // 上次完成的最后一行
}

// cursor 没有既有进度或上轮到达尾部时从头开始。
func (p *PurgeProgress) cursor(tenant int64, stage string) purgeCursor {
	c := purgeCursor{owner: p, key: purgePhase{tenant, stage}}
	if p != nil {
		if value, ok := p.positions.Load(c.key); ok {
			c.after = value.(int64)
		}
	}
	return c
}

// allowed 一次性调用没有跨轮进度，读取到队尾或调用方截止。
func (c purgeCursor) allowed(page int) bool { return c.owner == nil || page < purgeDuePages }

// save 失败项目也随队列回绕重试，不能永久挡住其后的候选。
func (c purgeCursor) save(id int64) {
	if c.owner != nil {
		c.owner.positions.Store(c.key, id)
	}
}

// phases 通常按登记企业顺序扫描，超时后从下一队列开始并回绕，企业退出则重头扫描。
func (p *PurgeProgress) phases(tenants []int64) []purgePhase {
	phases := make([]purgePhase, 0, 3*len(tenants))
	for _, id := range tenants {
		phases = append(phases, purgePhase{id, "retry"}, purgePhase{id, "open"}, purgePhase{id, "closed"})
	}
	if p != nil {
		if next := p.next.Load(); next != nil {
			if i := slices.Index(phases, *next); i > 0 {
				return append(phases[i:], phases[:i]...)
			}
		}
	}
	return phases
}

// resume 单次调用无跨轮状态，定时器只保留下一队列的身份。
func (p *PurgeProgress) resume(next purgePhase) {
	if p != nil {
		p.next.Store(&next)
	}
}

// finished 超时保留最后尝试的行，完整扫完尾页才从头再来。
func (c purgeCursor) finished(ctx context.Context, n int) bool {
	if ctx.Err() != nil {
		return true
	}
	if n < purgeDuePage {
		c.save(0)
		return true
	}
	return false
}
