// 管理员交接缺口的纯逻辑测试。
package continuity

import (
	"slices"
	"testing"
	"time"
)

// hour 是用例共用的时间步长。
const hour = time.Hour

// at 是合成的查询时刻，用例不依赖真实时钟。
var at = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

// admin 是一处完整的管理范围，用例共用。
var admin = Scope{TenantID: 1, Key: "role:sys-admin"}

// gapCase 是一次缺口查询及其期望。
type gapCase struct {
	scope   Scope     // 判定所依据的管理范围。
	at      time.Time // 查询时刻。
	windows []Window  // 管理人窗口快照。
	want    time.Time // open 为 true 时是首个缺口的时刻，否则为零值。
	open    bool      // 是否存在缺口。
}

// run 调用公开判定函数，不观察内部实现。
func (c gapCase) run(t *testing.T) {
	t.Helper()
	// 直接以用例的快照调用公开函数。
	got, open := FirstGap(c.scope, c.at, c.windows)
	// 缺口存在性与时刻必须同时吻合，无缺口时时刻为零值。
	if open != c.open || open && !got.Equal(c.want) || !open && !got.IsZero() {
		t.Errorf("期望缺口 %v（存在 %v），实际 %v（存在 %v），窗口 %+v", c.want, c.open, got, open, c.windows)
	}
}

// query 构造在默认范围和默认时刻查询的用例。
func query(windows []Window, want time.Time, open bool) gapCase {
	return gapCase{scope: admin, at: at, windows: windows, want: want, open: open}
}

// forever 构造一名从 from 起无期限的管理人窗口。
func forever(user uint32, from time.Time) Window {
	return Window{TenantID: admin.TenantID, Scope: admin.Key, UserID: user, Start: from}
}

// bounded 构造一名仅在 [from, end) 有效的管理人窗口。
func bounded(user uint32, from, end time.Time) Window {
	return Window{TenantID: admin.TenantID, Scope: admin.Key, UserID: user, Start: from, End: end}
}

// active 构造一名零起点（已经生效）、到 end 为止的管理人窗口。
func active(user uint32, end time.Time) Window {
	return Window{TenantID: admin.TenantID, Scope: admin.Key, UserID: user, End: end}
}

// sole 是范围内唯一一名无期限管理人的快照。
var sole = []Window{forever(7, at)}

// illegal 列出企业缺失或范围标识为空、全空白的非法范围。
var illegal = []Scope{{Key: admin.Key}, {TenantID: admin.TenantID}, {TenantID: admin.TenantID, Key: "  "}}

// outside 列出跨企业或不同范围的窗口，含前后缀相近的范围标识。
var outside = []Window{
	{TenantID: 2, Scope: admin.Key, UserID: 7, Start: at},
	{TenantID: admin.TenantID, Scope: "role:hr", UserID: 7, Start: at},
	{TenantID: admin.TenantID, Scope: admin.Key + ":book-1", UserID: 7, Start: at},
	{TenantID: admin.TenantID, Scope: "role:sys", UserID: 7, Start: at},
}

// useless 列出零账号、空时段、倒置时段和仅未来候选的本范围窗口，都不能提供当前覆盖。
var useless = []Window{
	{TenantID: admin.TenantID, Scope: admin.Key, UserID: 0, Start: at},
	bounded(7, at, at),
	bounded(7, at.Add(time.Second), at),
	forever(7, at.Add(time.Second)),
}

// 首尾相接可连续，重叠可延长，此后一直有人管理时没有缺口。
func TestGapContinuous(t *testing.T) {
	// t1 到 t3 是依次相隔一小时的分段时刻。
	t1, t2, t3 := at.Add(hour), at.Add(2*hour), at.Add(3*hour)
	// 单个无期限窗口覆盖此后全部时刻。
	query([]Window{forever(7, at)}, time.Time{}, false).run(t)
	// 零起点表示已生效，零终点表示无期限。
	query([]Window{{TenantID: admin.TenantID, Scope: admin.Key, UserID: 7}}, time.Time{}, false).run(t)
	// 不同账号首尾相接。
	query([]Window{bounded(7, at, t1), bounded(8, t1, t2), forever(9, t2)}, time.Time{}, false).run(t)
	// 同一账号两段相接。
	query([]Window{bounded(7, at, t1), forever(7, t1)}, time.Time{}, false).run(t)
	// 重叠部分只延长覆盖。
	query([]Window{bounded(7, at, t2), bounded(8, t1, t3), forever(9, t2)}, time.Time{}, false).run(t)
	// 零起点的有期限窗口由接替者在同一时刻承接。
	query([]Window{active(7, t1), forever(8, t1)}, time.Time{}, false).run(t)
}

// C23 自然到期后若无人接替，首处缺口就是到期时刻；仅未来候选不能补足当下。
func TestGapFuture(t *testing.T) {
	// t1 到 t3 是依次相隔一小时的分段时刻。
	t1, t2, t3 := at.Add(hour), at.Add(2*hour), at.Add(3*hour)
	// 单段有期限覆盖在终点断开。
	query([]Window{bounded(7, at, t1)}, t1, true).run(t)
	// 相接的两段连续到第二段终点。
	query([]Window{bounded(7, at, t1), bounded(8, t1, t2)}, t2, true).run(t)
	// 重叠只延长到较晚的终点。
	query([]Window{bounded(7, at, t2), bounded(8, t1, t3)}, t3, true).run(t)
	// 零起点但有期限同样会到期。
	query([]Window{active(7, t1)}, t1, true).run(t)
	// 接替晚一秒，缺口从原管理员到期时刻开始。
	query([]Window{bounded(7, at, t1), forever(8, t1.Add(time.Second))}, t1, true).run(t)
	// 仅未来生效的候选不能补足当下。
	query([]Window{forever(7, at.Add(time.Second))}, at, true).run(t)
	query([]Window{bounded(7, at.Add(time.Second), t1)}, at, true).run(t)
	// 查询之前已经结束的窗口不产生覆盖。
	query([]Window{bounded(7, at.Add(-hour), at)}, at, true).run(t)
	// 终点不含：到期时刻本身已经没有覆盖。
	gapCase{scope: admin, at: t1, windows: []Window{bounded(7, at, t1)}, want: t1, open: true}.run(t)
	// 起点含：接替者恰好从查询时刻生效时没有缺口。
	gapCase{scope: admin, at: t1, windows: []Window{forever(8, t1), bounded(7, at, t1)}, want: time.Time{}, open: false}.run(t)
}

// C23 跨企业或不同范围的窗口不能补足本范围的缺口。
func TestGapOutside(t *testing.T) {
	// t1 是本范围唯一一名有期限管理人的到期时刻。
	t1 := at.Add(hour)
	// 任一外部窗口单独存在时本范围无人管理。
	for _, w := range outside {
		query([]Window{w}, at, true).run(t)
	}
	// 外部无期限窗口也不能延长本范围有期限的管理人。
	for _, w := range outside {
		query([]Window{bounded(7, at, t1), w}, t1, true).run(t)
	}
}

// C23 非法范围、无效身份以及空或倒置的时段都不能补足当下。
func TestGapInvalid(t *testing.T) {
	// t1 是有效管理人的到期时刻。
	t1 := at.Add(hour)
	// 非法范围即使配有形式上匹配的窗口也视为无人管理。
	for _, s := range illegal {
		// 窗口的企业和范围与非法范围逐字相同。
		matching := []Window{{TenantID: s.TenantID, Scope: s.Key, UserID: 7, Start: at}}
		gapCase{scope: s, at: at, windows: matching, want: at, open: true}.run(t)
	}
	// 零账号不是有效身份，接在同一账号之后也不能承接。
	query([]Window{{TenantID: admin.TenantID, Scope: admin.Key, UserID: 0, Start: at}}, at, true).run(t)
	query([]Window{bounded(7, at, t1), {TenantID: admin.TenantID, Scope: admin.Key, UserID: 0, Start: t1}}, t1, true).run(t)
	// 空时段不产生覆盖，也不能承接他人。
	query([]Window{bounded(7, t1, t1), bounded(8, at, at)}, at, true).run(t)
	query([]Window{bounded(7, at, t1), bounded(8, t1, t1)}, t1, true).run(t)
	// 倒置时段不产生覆盖，也不能延长他人。
	query([]Window{bounded(7, t1, at)}, at, true).run(t)
	query([]Window{bounded(7, at, t1), bounded(8, at.Add(3*hour), t1)}, t1, true).run(t)
	// 无效窗口夹在有效窗口之前不影响真实覆盖。
	query([]Window{{TenantID: admin.TenantID, Scope: admin.Key, UserID: 0, Start: at}, bounded(7, at, t1)}, t1, true).run(t)
}

// 判定不修改输入，调用方可以安全复用快照。
func TestGapKeepsInput(t *testing.T) {
	// t1、t2 是两段相接覆盖的分界时刻。
	t1, t2 := at.Add(hour), at.Add(2*hour)
	// 乱序给入，调用公开函数后逐项比对原始顺序。
	windows := []Window{forever(9, t2), bounded(7, at, t1), bounded(8, t1, t2)}
	snapshot := slices.Clone(windows)
	// 期望三段合并为连续覆盖，且输入原样保留。
	got, open := FirstGap(admin, at, windows)
	if open || !got.IsZero() || !slices.Equal(windows, snapshot) {
		t.Errorf("输入被修改或缺口判定错误：缺口 %v（存在 %v），窗口 %+v", got, open, windows)
	}
}
