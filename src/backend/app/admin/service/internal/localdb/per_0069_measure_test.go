//go:build perload

// 只测当前随机库和本进程投影，绝不拨号到外部 HTTP 服务。
package localdb

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// readLimit69 沿用现有名册负载夹具的单次读取硬时限。
const readLimit69 = 10 * time.Second

// sample69 按操作独立汇总，失败不进入正常耗时分布。
type sample69 struct {
	missing          int             // 完全未采样人数
	times            []time.Duration // 成功耗时
	failed, timeouts int             // 业务或连接失败、截止超时
}

// record 错误和超时只计一次。
func (s *sample69) record(elapsed time.Duration, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		s.timeouts++
	case err != nil:
		s.failed++
	default:
		s.times = append(s.times, elapsed)
	}
}

// p95 排序后按最近秩向上取整，空样本由 pass 单独拒绝。
func (s sample69) p95() time.Duration {
	n := len(s.times)
	if n == 0 {
		return 0
	}
	values := slices.Clone(s.times)
	slices.Sort(values)
	return values[n-1-n/20]
}

// pass 不以剔除错误后的分位数代替完整成功。
func (s sample69) pass(limit time.Duration) bool {
	return s.good() && s.p95() <= limit
}

// good 预热不计耗时也必须逐次成功。
func (s sample69) good() bool {
	return len(s.times) > 0 && s.missing == 0 && s.failed == 0 && s.timeouts == 0
}

// add 所有并发读者停止后再合并。
func (s *sample69) add(part sample69) {
	if len(part.times) == 0 && part.failed+part.timeouts == 0 {
		s.missing++
	}
	s.times = append(s.times, part.times...)
	s.failed += part.failed
	s.timeouts += part.timeouts
}

// clock69 暖机和正式窗口使用独立的同步起点。
type clock69 struct {
	users        int           // 并发读者
	warm, window time.Duration // 预热与正式持续时长
}

// schedule69 小模式每人仅各读一次，正式规模不接受任意时长覆盖。
func schedule69(full bool) clock69 {
	if full {
		return clock69{users: 50, warm: 10 * time.Second, window: 5 * time.Minute}
	}
	return clock69{users: 2}
}

// read69 接点必须同时校验业务结果。
type read69 func(context.Context, int) error

// pair69 列表与详情不混算。
type pair69 struct {
	list, detail sample69 // 独立的成功耗时及错误计数
}

// pass 两项都满足完整成功和两秒目标。
func (m pair69) pass() bool { return m.list.pass(2*time.Second) && m.detail.pass(2*time.Second) }

// run 所有读者先预热，结束后另起一个完整测量窗口。
func (p clock69) run(ctx context.Context, list, detail read69) (pair69, error) {
	readers := [2]read69{list, detail}
	if p.warm > 0 {
		m := p.phase(ctx, p.warm, readers)
		if !m.list.good() || !m.detail.good() {
			return m, errProbe69
		}
	}
	return p.phase(ctx, p.window, readers), ctx.Err()
}

// phase 同一时刻开始计量，主线程等待所有已发起的请求结束。
func (p clock69) phase(ctx context.Context, window time.Duration, readers [2]read69) pair69 {
	var ready, done sync.WaitGroup
	var end time.Time
	start := make(chan struct{})
	all := make([]pair69, p.users)
	ready.Add(p.users)
	for i := range all {
		done.Go(func() {
			ready.Done()
			<-start
			all[i] = drive69(ctx, i, end, readers)
		})
	}
	// 所有读者就位后才开跑。
	ready.Wait()
	end = deadline69(window)
	close(start)
	done.Wait()
	return combine69(all)
}

// deadline69 零值表示小样本，与持续测量使用相同的同步起点。
func deadline69(window time.Duration) time.Time {
	if window > 0 {
		return time.Now().Add(window)
	}
	return time.Time{}
}

// combine69 每人都须实际读过两类操作，按身份检查缺项。
func combine69(all []pair69) pair69 {
	var m pair69
	for _, v := range all {
		m.list.add(v.list)
		m.detail.add(v.detail)
	}
	return m
}

// drive69 每名读者轮换门店与人员。只计窗口内发起的请求。
func drive69(ctx context.Context, user int, end time.Time, readers [2]read69) pair69 {
	var m pair69
	for turn := 0; ctx.Err() == nil && (end.IsZero() || time.Now().Before(end)); turn++ {
		n := user + turn
		if !m.list.read(ctx, readers[0], n) {
			time.Sleep(100 * time.Millisecond)
		}
		if !end.IsZero() && !time.Now().Before(end) {
			break
		}
		if !m.detail.read(ctx, readers[1], n) {
			time.Sleep(100 * time.Millisecond)
		}
		// 小样本严格限制一个循环。
		if end.IsZero() {
			break
		}
	}
	return m
}

// read 不让查询吞掉的超时或业务错误冒充成功。
func (s *sample69) read(ctx context.Context, op read69, n int) bool {
	sub, cancel := context.WithTimeout(ctx, readLimit69)
	defer cancel()
	start := time.Now()
	err := op(sub, n)
	elapsed := time.Since(start)
	// 截止后的成功也按超时计算。
	if errors.Is(sub.Err(), context.DeadlineExceeded) || elapsed > readLimit69 {
		err = context.DeadlineExceeded
	}
	if err == nil {
		err = sub.Err()
	}
	s.record(elapsed, err)
	return err == nil
}
