//go:build perload

// 手工构造毫秒样本，绝不运行正式并发或正式时长。
package localdb

import (
	"context"
	"testing"
	"time"
)

// TestPER0069Budget 预热后持续五分钟，硬超时独立于 P95。
func TestPER0069Budget(t *testing.T) {
	p := schedule69(true)
	if p.users != 50 || p.window != 5*time.Minute || p.warm <= 0 || readLimit69 != 10*time.Second {
		t.Fatal("正式负载错误")
	}
	s := schedule69(false)
	if s.users != 2 || s.window != 0 || s.warm != 0 {
		t.Fatal("小样本不能启动持续压力")
	}
}

// TestPER0069Percentile 取第 ceil(0.95*N) 个成功耗时，错误和超时单列且阻止达标。
func TestPER0069Percentile(t *testing.T) {
	var s sample69
	if s.pass(time.Second) {
		t.Fatal("空样本达标")
	}
	s.record(3*time.Second, nil)
	for range 19 {
		s.record(2*time.Second, nil)
	}
	if s.p95() != 2*time.Second || !s.pass(2*time.Second) {
		t.Fatal("20 个样本应取第 19 个")
	}
	// 样本多一条即需重新向上取整。
	s.record(3*time.Second, nil)
	if s.pass(2*time.Second) || s.p95() != 3*time.Second {
		t.Fatal("21 个样本应取第 20 个")
	}
	ensureFailed69(t, s)
}

// ensureFailed69 失败不能被分位数稀释。
func ensureFailed69(t *testing.T, s sample69) {
	t.Helper()
	s.record(time.Millisecond, errProbe69)
	s.record(time.Millisecond, context.DeadlineExceeded)
	if s.pass(3*time.Second) || s.failed != 1 || s.timeouts != 1 || len(s.times) != 21 {
		t.Fatal("失败被计入耗时或达标")
	}
}

// TestPER0069PreviewLimit 预检只有完整成功且不超过六十秒才达标。
func TestPER0069PreviewLimit(t *testing.T) {
	for _, tc := range []struct {
		elapsed time.Duration
		err     error
		want    bool
	}{
		{time.Minute, nil, true}, {time.Minute + 1, nil, false}, {time.Second, context.DeadlineExceeded, false}, {time.Second, errProbe69, false},
	} {
		// 每次预检独立判定。
		var m sample69
		m.record(tc.elapsed, tc.err)
		if m.pass(time.Minute) != tc.want {
			t.Fatal("错误预检结论")
		}
	}
}

// TestPER0069Warm 预热时业务失败须立即停止，不允许空测成功。
func TestPER0069Warm(t *testing.T) {
	p := schedule69(false)
	p.warm = time.Millisecond
	read := func(context.Context, int) error { return errProbe69 }
	if _, err := p.run(t.Context(), read, read); err == nil {
		t.Fatal("忽略预热错误")
	}
}

// TestPER0069Window 小样本各人完整跑一遍列表和详情，独立核对两个结果集。
func TestPER0069Window(t *testing.T) {
	ok := func(context.Context, int) error { return nil }
	bad := func(context.Context, int) error { return context.DeadlineExceeded }
	m, err := schedule69(false).run(t.Context(), ok, bad)
	if err != nil || len(m.list.times) != 2 || m.detail.timeouts != 2 || m.pass() {
		t.Fatal("失败结果混入列表或被忽略")
	}
}

// TestPER0069Absent 一个读者完全缺席不能被其余成功样本覆盖。
func TestPER0069Absent(t *testing.T) {
	var a pair69
	a.list.record(time.Second, nil)
	a.detail.record(time.Second, nil)
	if combine69([]pair69{a, {}}).pass() {
		t.Fatal("缺读者仍通过")
	}
}

// TestPER0069Limited 限流须计为失败且不混入成功分位。
func TestPER0069Limited(t *testing.T) {
	var part, all sample69
	part.record(time.Second, nil)
	part.record(time.Millisecond, ErrLimited69)
	all.add(part)
	if all.limited != 1 || all.failed != 1 || all.p95() != time.Second || all.pass(2*time.Second) {
		t.Fatal("限流被漏计或计作成功")
	}
}
