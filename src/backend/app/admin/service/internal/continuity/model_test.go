// 用离散参考模型逐格对照区间算法，覆盖人工用例遗漏的窗口组合。
package continuity

import (
	"math/rand"
	"testing"
	"time"
)

// steps 是参考模型的时间轴格数，所有随机边界都落在格点上。
const steps = 10

// otherScopes 列出本范围之外的范围标识，含前后缀相近的值。
var otherScopes = []string{"role:hr", admin.Key + ":book-1", "role:sys", ""}

// model 按格点记录 [at,+∞) 的覆盖情况，末位表示无穷远处。
type model [steps + 1]bool

// grid 返回时间轴上第 k 个格点的时刻。
func grid(k int) time.Time {
	return at.Add(time.Duration(k) * time.Minute)
}

// random 生成 n 条随机窗口，数量可以为零以覆盖空快照。
func random(r *rand.Rand, n int) []Window {
	// 结果只容纳生成的窗口。
	windows := make([]Window, 0, n)
	// 逐条生成，随机数的消耗顺序固定，保证用例可重现。
	for i := 0; i < n; i++ {
		windows = append(windows, randomWindow(r))
	}
	return windows
}

// randomWindow 生成一条随机窗口，刻意混入跨企业、其他范围、零账号、空段、倒置段和未来段。
func randomWindow(r *rand.Rand) Window {
	// 先构造本范围内身份有效的窗口。
	w := Window{TenantID: admin.TenantID, Scope: admin.Key, UserID: uint32(1 + r.Intn(3))}
	// 以一成概率换成其他企业。
	if r.Intn(10) == 0 {
		w.TenantID = uint32(2 + r.Intn(2))
	}
	// 以一成概率换成其他范围。
	if r.Intn(10) == 0 {
		w.Scope = otherScopes[r.Intn(len(otherScopes))]
	}
	// 以一成概率抹去账号。
	if r.Intn(10) == 0 {
		w.UserID = 0
	}
	// 以七成概率给定起点，其余为零起点表示已经生效。
	if r.Intn(10) > 2 {
		w.Start = grid(r.Intn(steps + 1))
	}
	// 以七成概率给定终点，其余为零终点表示无期限。
	if r.Intn(10) > 2 {
		w.End = grid(r.Intn(steps + 1))
	}
	return w
}

// covers 核实窗口身份、范围及时段均有效，可以贡献覆盖。
func (w Window) covers() bool {
	// 跨企业、其他范围、零账号一律不计。
	if w.TenantID != admin.TenantID || w.Scope != admin.Key || w.UserID == 0 {
		return false
	}
	// 任一端为零即有效，否则开始必须早于结束，空段和倒置段不计。
	return w.Start.IsZero() || w.End.IsZero() || w.Start.Before(w.End)
}

// points 逐格计算参考覆盖，不借助排序或合并。
func points(windows []Window) model {
	// 从全部未覆盖开始逐窗口累加。
	var m model
	// 每个有效窗口独立贡献覆盖。
	for _, w := range windows {
		// 无效窗口不贡献覆盖。
		if !w.covers() {
			continue
		}
		// 无期限窗口必然覆盖无穷远处。
		m[steps] = m[steps] || w.End.IsZero()
		// 逐格判断左端点是否落在此窗口内。
		for k := 0; k < steps; k++ {
			// 格点 k 代表区间 [grid(k), grid(k+1))，其左端点被覆盖即整格被覆盖。
			if (w.Start.IsZero() || !w.Start.After(grid(k))) && (w.End.IsZero() || grid(k).Before(w.End)) {
				m[k] = true
			}
		}
	}
	return m
}

// firstGap 按格点找出参考模型的首个缺口，所有边界都在格点上。
func (m model) firstGap() (time.Time, bool) {
	// 从查询时刻起逐格查找。
	for k := 0; k <= steps; k++ {
		// 首个未覆盖的格点即缺口，末格未覆盖说明有限覆盖止于 grid(steps)。
		if !m[k] {
			return grid(k), true
		}
	}
	// 包括无穷远处在内全部覆盖，没有缺口。
	return time.Time{}, false
}

// allows 按格点核对两侧当前均有人管理，且变更后不失去变更前的任何覆盖。
func (m model) allows(current model) bool {
	// 变更前后当前失管均拒绝。
	if !m[0] || !current[0] {
		return false
	}
	// 连无穷远处在内逐格比对。
	for k := 0; k <= steps; k++ {
		// 变更前覆盖而变更后失去的任一格都是本次新增的损失。
		if m[k] && !current[k] {
			return false
		}
	}
	// 没有任何一格丢失，允许变更。
	return true
}

// pointsOf 只计入指定账号的窗口，逐格计算该账号的参考覆盖。
func pointsOf(windows []Window, user uint32) model {
	// 独立按账号筛选，不依赖实现内部的辅助函数。
	mine := make([]Window, 0, len(windows))
	for _, w := range windows {
		// 只保留账号相同的窗口。
		if w.UserID == user {
			mine = append(mine, w)
		}
	}
	return points(mine)
}

// coveredThrough 核实参考模型从 from 格到 to 格（含两端）逐格覆盖。
func (m model) coveredThrough(from, to int) bool {
	// 任一格未覆盖即不满足。
	for k := from; k <= to; k++ {
		if !m[k] {
			return false
		}
	}
	return true
}

// planFeasible 核实交接计划的时刻与账号有效、双方不是同一人，且交接时刻不在过去。
func planFeasible(p Handover) bool {
	// 逐项核对计划的时刻与账号。
	return !p.Now.IsZero() && !p.At.IsZero() && p.From != 0 && p.To != 0 && p.From != p.To && !p.At.Before(p.Now)
}

// handoverModel 按格点独立计算预约交接的参考结论。
func handoverModel(before, after []Window, plan Handover) bool {
	// k 是交接时刻在时间轴上的格点序号。
	k := int(plan.At.Sub(at) / time.Minute)
	// 分别取整体覆盖以及交出者、接替者本人的参考覆盖。
	old, current := points(before), points(after)
	from, to := pointsOf(before, plan.From), pointsOf(after, plan.To)
	// 计划不成立，或一般变更判断不通过。
	if !planFeasible(plan) || !old.allows(current) {
		return false
	}
	// 交出者须覆盖当前这一格，并一直覆盖到交接时刻之前。
	if !from[0] || !from.coveredThrough(0, k-1) {
		return false
	}
	// 接替者须覆盖交接当格，且变更后从当前到交接当格逐格覆盖。
	return to[k] && current.coveredThrough(0, k)
}

// 随机窗口与逐格参考模型对照，核对缺口时刻与变更结论完全一致。
func TestAgainstModel(t *testing.T) {
	// 固定种子保证用例可重现。
	r := rand.New(rand.NewSource(20261217))
	// 两份快照的窗口数量各自随机，覆盖空快照与多窗口。
	for i := 0; i < 5000; i++ {
		before, after := random(r, r.Intn(6)), random(r, r.Intn(6))
		// 缺口存在性与时刻必须与参考模型一致。
		want, open := points(before).firstGap()
		if got, has := FirstGap(admin, at, before); has != open || open && !got.Equal(want) {
			t.Fatalf("第 %d 轮缺口：期望 %v（存在 %v），实际 %v（存在 %v），窗口 %+v", i, want, open, got, has, before)
		}
		// 变更结论必须与参考模型一致。
		if got, want := CanChange(admin, at, before, after), points(before).allows(points(after)); got != want {
			t.Fatalf("第 %d 轮变更：期望 %v，实际 %v，变更前 %+v，变更后 %+v", i, want, got, before, after)
		}
	}
}

// 随机窗口、随机账号与随机交接时刻对照逐格参考模型，核对预约交接结论完全一致。
func TestHandoverAgainstModel(t *testing.T) {
	// 固定种子保证用例可重现。
	r := rand.New(rand.NewSource(20261218))
	// 交接时刻取当前之前两格到当前之后若干格，账号取 0 到 3，含过去时点、零账号与同一人。
	for i := 0; i < 5000; i++ {
		before, after := random(r, r.Intn(6)), random(r, r.Intn(6))
		plan := Handover{Now: at, At: grid(r.Intn(steps+2) - 2), From: uint32(r.Intn(4)), To: uint32(r.Intn(4))}
		// 结论必须与参考模型一致。
		if got, want := CheckHandover(admin, plan, before, after), handoverModel(before, after, plan); got != want {
			t.Fatalf("第 %d 轮交接：期望 %v，实际 %v，计划 %+v，变更前 %+v，变更后 %+v", i, want, got, plan, before, after)
		}
	}
}
