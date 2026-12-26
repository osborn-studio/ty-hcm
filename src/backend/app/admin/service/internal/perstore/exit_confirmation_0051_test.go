// 离职确认只产生一份锁内变更建议，编制接口由已加载的实占范围模拟。
package perstore

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// segment0051 采用右端不含的任职期间。
func segment0051(key, kind, end string) orgfacts.Assignment {
	return orgfacts.Assignment{TenantID: 1, BookID: 3, Employment: "job", Person: "staff", Segment: key, Kind: kind,
		Revision: 1, Period: orgfacts.Period{From: "2026-12-02", Until: end}}
}

// confirmation0051 二十四日最后工作，二十五日撤权，二十七日经办人办理。
func confirmation0051() (exitConfirmation, exitConfirmationView) {
	d := duty0054()
	d.current.arrangement.LastDay = "2026-12-24"
	d.at = time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	at := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	// 以前结束、退完额度、免占和支援均不得产生新的单位释放。
	rows := []orgfacts.Assignment{
		segment0051("主", "PRIMARY", ""), segment0051("兼", "PART_TIME", "2026-12-31"),
		segment0051("旧兼", "PART_TIME", "2026-12-18"), segment0051("已退", "PART_TIME", "2026-12-26"),
		segment0051("支", "SECONDMENT", "2026-12-26"), segment0051("旧支", "SECONDMENT", "2026-12-20"),
		segment0051("免占", "PART_TIME", ""), segment0051("复聘", "PRIMARY", ""),
	}
	rows[len(rows)-1].Employment = "new-job"
	// 只模拟已核实、覆盖切段范围的真实占用查询。
	q := exitConfirmation{source: d.current, signer: party0054(4, "确认人"), version: 3}
	e := flow.Execution{Identity: d.current.effect, State: "READY", Version: 3, DueAt: at, InitiatorKey: "乙"}
	return q, exitConfirmationView{duty: d, execution: e, cut: exitCutReceipt{arrangement: d.current.arrangement, at: at, ref: "cut-2"},
		assignments: rows, occupied: occupied0051}
}

// occupied0051 原支援和已自然结束的兼岗不应进入核查范围。
func occupied0051(a orgfacts.Assignment, p orgfacts.Period) (bool, error) {
	if p.From != "2026-12-25" || p.Until != a.Period.Until || a.Kind == "SECONDMENT" || a.Employment != "job" || a.Segment == "旧兼" {
		return false, roles.ErrInvalid
	}
	return a.Segment == "主" || a.Segment == "兼", nil
}

// TestPER0051ActualCutoff 实际撤权时刻与编制、清除起点分开，未确认不释放。
func TestPER0051ActualCutoff(t *testing.T) {
	q, v := confirmation0051()
	for _, at := range []time.Time{v.cut.at.Add(-time.Nanosecond), v.cut.at, v.duty.at} {
		s, err := q.source.arrangement.At(at)
		if err != nil || s.OffRoster == at.Before(v.cut.at) || !s.HoldCapacity || s.Until != "2026-12-25" {
			t.Fatalf("确认前在册或编制错误 %v %+v %v", at, s, err)
		}
	}
	// 逾期补撤也必须保留实际时间。
	v.cut.at = v.cut.at.Add(13 * time.Hour)
	plan, err := q.plan(v)
	if err != nil || plan.confirmed.State != "CONFIRMED" || plan.until != "2026-12-25" || !plan.at.Equal(v.duty.at) || plan.cut != v.cut {
		t.Fatalf("确认日覆盖了原截止或实际撤权 %+v %v", plan, err)
	}
	after, err := plan.confirmed.At(plan.at)
	if err != nil || after.HoldCapacity || !after.OffRoster {
		t.Fatalf("确认后仍占用或恢复在册 %+v %v", after, err)
	}
}

// TestPER0051SegmentScope 支援虽已自然结束也要回溯，已退单位不重退，另一份雇佣不动。
func TestPER0051SegmentScope(t *testing.T) {
	q, v := confirmation0051()
	before := slices.Clone(v.assignments)
	plan, err := q.plan(v)
	want := map[string]orgfacts.Period{"主": {From: "2026-12-25"}, "兼": {From: "2026-12-25", Until: "2026-12-31"}}
	if err != nil || !maps.Equal(plan.release, want) || !slices.Equal(before, v.assignments) {
		t.Fatalf("实占回溯范围错误或改写了原件 %+v %v", plan, err)
	}
	// 更早结束的段和复聘工作均不产生改写。
	if len(plan.ends) != 5 {
		t.Fatalf("错改了已结束的段或其他雇佣 %+v", plan.ends)
	}
	for _, key := range []string{"主", "兼", "已退", "支", "免占"} {
		if plan.ends[key] != (orgfacts.Period{From: "2026-12-02", Until: "2026-12-25"}) {
			t.Fatalf("任职段 %s 未按更早日截止 %+v", key, plan.ends)
		}
	}
}

// TestPER0051ConfirmationBlocked 旧安排、原结果不明、冲突或实占核实失败时整笔不返回可写结果。
func TestPER0051ConfirmationBlocked(t *testing.T) {
	cases := map[string]func(*exitConfirmationView){
		"截止前":    func(v *exitConfirmationView) { v.duty.at = v.cut.at.Add(-time.Nanosecond) },
		"提交人暂失权": func(v *exitConfirmationView) { v.duty.entitlement = "TEMPORARY_LOSS" },
		"本人别名":   func(v *exitConfirmationView) { v.duty.aliases["确认人"] = "staff" },
		"改动在途":   func(v *exitConfirmationView) { v.duty.busy.Change = true },
		// 确认与撤权必须认同一份到期结果和执行。
		"撤权失联":   func(v *exitConfirmationView) { v.cut.ref = "" },
		"撤权尚未发生": func(v *exitConfirmationView) { v.cut.at = v.duty.at.Add(time.Second) },
		"撤权代次不同": func(v *exitConfirmationView) { v.cut.arrangement.CutoffEpoch++ },
		"执行已变更":  func(v *exitConfirmationView) { v.execution.Version++ },
		"提交结果未知": func(v *exitConfirmationView) { v.execution.State = "CHECKING" },
		"换指令":    func(v *exitConfirmationView) { v.execution.Identity.InstructionKey = "other" },
	}
	rejectConfirmation0051(t, cases)
}

// TestPER0051AssignmentBlocked 缺主岗、重复段、归属冲突和占用未核均不可以部分确认。
func TestPER0051AssignmentBlocked(t *testing.T) {
	rejectConfirmation0051(t, map[string]func(*exitConfirmationView){
		"无主岗":  func(v *exitConfirmationView) { v.assignments = v.assignments[1:] },
		"两个主岗": func(v *exitConfirmationView) { v.assignments[1].Kind = "PRIMARY" },
		"重复段":  func(v *exitConfirmationView) { v.assignments[1].Segment = "主" },
		"另一人员": func(v *exitConfirmationView) { v.assignments[1].Person = "另一人员" },
		"在途任职": func(v *exitConfirmationView) { v.assignments[1].Period.From = "2026-12-25" },
		"漏核占用": func(v *exitConfirmationView) { v.occupied = nil },
		"退额范围不明": func(v *exitConfirmationView) {
			v.occupied = func(orgfacts.Assignment, orgfacts.Period) (bool, error) { return false, roles.ErrConflict }
		},
	})
}

// rejectConfirmation0051 验证每种冲突均不会返回可办理的部分结果。
func rejectConfirmation0051(t *testing.T, cases map[string]func(*exitConfirmationView)) {
	t.Helper()
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			q, v := confirmation0051()
			change(&v)
			p, err := q.plan(v)
			if err == nil || p.confirmed.State != "" || len(p.ends)+len(p.release) != 0 {
				t.Fatalf("不应确认 %+v %v", p, err)
			}
		})
	}
}

// TestPER0051ConcurrentConfirm 模拟雇佣和原单锁内重读，两个真实协程用不同经办人同时确认同一安排。
func TestPER0051ConcurrentConfirm(t *testing.T) {
	q, v := confirmation0051()
	locked := &locked0051{view: v}
	results := make(chan error, 2)
	// 第二个持锁者读到首个办理产生的已确认安排，不依赖相同的请求键。
	for _, signer := range []exitParty{q.signer, party0054(5, "另一确认人")} {
		go func(request exitConfirmation) {
			request.signer = signer
			results <- locked.confirm(request)
		}(q)
	}
	// 两个协程都结束后核对最终状态和退额次数。
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, roles.ErrConflict) || locked.view.duty.current.arrangement.State != "CONFIRMED" || locked.released != 2 {
		t.Fatalf("确认未保持唯一 %v %v", a, b)
	}
}

// locked0051 只模拟同一原单和雇佣锁下的快照，不写数据库。
type locked0051 struct {
	mu       sync.Mutex           // 同一份原单和工作。
	view     exitConfirmationView // 每次从当前有效安排重读。
	released int                  // 实际产生释放意图的岗位数。
}

// confirm 按判定返回的最终安排更新快照，观察第二次办理是否仍能通过。
func (l *locked0051) confirm(q exitConfirmation) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, err := q.plan(l.view)
	if err == nil {
		l.view.duty.current.arrangement = p.confirmed
		l.released += len(p.release)
	}
	return err
}
