//go:build perload

// 0069 的内部投影和本机 HTTP 测量共用同一个并发窗口和分位算法。
package localdb

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// errProbe69 只报告失败类别，不回显业务字段。
var errProbe69 = errors.New("合成数据与测量结果不符")

// readLimit69 沿用现有名册负载夹具的单次读取硬时限。
const readLimit69 = 10 * time.Second

// ErrLimited69 单独统计 HTTP 限流，同时计入失败。
var ErrLimited69 = errors.New("名册限流")

// sample69 按操作独立汇总，失败不进入正常耗时分布。
type sample69 struct {
	limited          int             // HTTP 限流次数，已计入失败。
	missing          int             // 完全未采样人数
	times            []time.Duration // 成功耗时
	failed, timeouts int             // 业务或连接失败、截止超时
}

// record 错误和超时只计一次。
func (s *sample69) record(elapsed time.Duration, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		s.timeouts++
	case errors.Is(err, ErrLimited69):
		s.limited++
		s.failed++
	case err != nil:
		s.failed++
	default:
		s.times = append(s.times, elapsed)
	}
}

// p95 用最近秩向上取整，空样本由 pass 单独拒绝。
func (s sample69) p95() time.Duration {
	return s.percentile(95)
}

// percentile 同一批成功样本按相同口径计算中位数与第九十五百分位。
func (s sample69) percentile(percent int) time.Duration {
	n := len(s.times)
	if n == 0 {
		return 0
	}
	values := slices.Clone(s.times)
	slices.Sort(values)
	return values[(percent*n-1)/100]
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
	s.limited += part.limited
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
	readers := func(int) [2]read69 { return [2]read69{list, detail} }
	if p.warm > 0 {
		m := p.phase(ctx, p.warm, readers)
		if !m.list.good() || !m.detail.good() {
			return m, errProbe69
		}
	}
	return p.phase(ctx, p.window, readers), ctx.Err()
}

// phase 原有两类操作共享统一调度，按原口径合并读者样本。
func (p clock69) phase(ctx context.Context, window time.Duration, readers func(int) [2]read69) pair69 {
	all := make([]pair69, p.users)
	p.parallel(window, func(i int, end time.Time) {
		ops := readers(i)
		m := drive69(ctx, i, end, ops[:])
		all[i] = pair69{list: m[0], detail: m[1]}
	})
	return combine69(all)
}

// parallel 同一时刻开始计量，主线程等待所有已发起的请求结束。
func (p clock69) parallel(window time.Duration, run func(int, time.Time)) {
	var ready, done sync.WaitGroup
	var end time.Time
	start := make(chan struct{})
	ready.Add(p.users)
	for i := range p.users {
		done.Go(func() {
			ready.Done()
			<-start
			run(i, end)
		})
	}
	// 所有读者就位后才开跑。
	ready.Wait()
	end = deadline69(window)
	close(start)
	done.Wait()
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
func drive69(ctx context.Context, user int, end time.Time, readers []read69) []sample69 {
	m := make([]sample69, len(readers))
	for turn := 0; ctx.Err() == nil && (end.IsZero() || time.Now().Before(end)); turn++ {
		// 不在窗口截止后补完本轮，失败仍按原时长退避。
		for i, op := range readers {
			if !end.IsZero() && !time.Now().Before(end) {
				return m
			}
			if !m[i].read(ctx, op, user+turn) {
				time.Sleep(100 * time.Millisecond)
			}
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

// report 仅记录成功耗时和分类计数，禁止输出数据行。
func (s sample69) report(t *testing.T, label string) {
	t.Helper()
	t.Logf("%s 成功=%d 失败=%d 超时=%d 缺测人数=%d P95=%s", label, len(s.times), s.failed, s.timeouts, s.missing, s.p95())
}

// MeasureDaily69 为每个并发读者绑定独立会话，预热异常也要留存，不能代替正式窗口。
func MeasureDaily69(t *testing.T, clients []func(context.Context, bool) error) {
	t.Helper()
	p := schedule69(true)
	if len(clients) != p.users {
		t.Fatal("登录人数不符")
	}
	// 列表和详情共用同一用户的快照。
	readers := func(i int) [2]read69 {
		return [2]read69{func(ctx context.Context, _ int) error { return clients[i](ctx, false) },
			func(ctx context.Context, _ int) error { return clients[i](ctx, true) }}
	}
	runDaily69(t, p, readers)
}

// runDaily69 同一组会话预热后再分别核对两项指标。
func runDaily69(t *testing.T, p clock69, readers func(int) [2]read69) {
	t.Helper()
	warm := p.phase(t.Context(), p.warm, readers)
	warm.list.report(t, "预热列表")
	warm.detail.report(t, "预热详情")
	m := p.phase(t.Context(), p.window, readers)
	m.list.report(t, "列表")
	m.detail.report(t, "详情")
	t.Logf("正式窗口 429 列表=%d 详情=%d", m.list.limited, m.detail.limited)
	if !warm.list.good() || !warm.detail.good() || !m.pass() {
		t.Error("预热或五分钟容量未达标")
	}
}

// PageReader69 同一读者的各页面共用登录，按操作分开断言。
type PageReader69 func(context.Context, string) error

// MeasurePages69 预热和正式窗口复用日名册的同步起点、超时及分位口径。
func MeasurePages69(t *testing.T, labels []string, clients []PageReader69) {
	t.Helper()
	p := schedule69(true)
	if len(clients) != p.users || len(labels) == 0 {
		t.Fatal("登录人数或请求类别不符")
	}
	// 仅统计正式窗口，预热故障独立报告。
	warm := p.pages(t.Context(), p.warm, labels, clients)
	measured := p.pages(t.Context(), p.window, labels, clients)
	for i, s := range measured {
		t.Logf("%s 成功=%d 失败=%d 超时=%d 429=%d 缺测人数=%d P50=%s P95=%s",
			labels[i], len(s.times), s.failed, s.timeouts, s.limited, s.missing, s.percentile(50), s.p95())
		if !warm[i].good() || !s.pass(2*time.Second) {
			warm[i].report(t, "预热"+labels[i])
			t.Errorf("%s 预热或五分钟容量未达标", labels[i])
		}
	}
}

// pages 各账号错开首个页面，按原操作顺序合并各自独立的样本。
func (p clock69) pages(ctx context.Context, window time.Duration, labels []string, clients []PageReader69) []sample69 {
	all := make([][]sample69, p.users)
	p.parallel(window, func(i int, end time.Time) {
		ops := make([]read69, len(labels))
		for j, label := range labels {
			ops[(i+j)%len(ops)] = func(ctx context.Context, _ int) error { return clients[i](ctx, label) }
		}
		all[i] = drive69(ctx, i, end, ops)
	})
	// 每个页面都须覆盖所有账号。
	total := make([]sample69, len(labels))
	for i, samples := range all {
		for j := range total {
			total[j].add(samples[(i+j)%len(total)])
		}
	}
	return total
}
