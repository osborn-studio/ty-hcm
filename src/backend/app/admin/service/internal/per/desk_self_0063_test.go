// 本人进度只采用本人专有字段，内部核对结果不得通过文字或动作透出。
package per

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// ownEntry 同时设置本人可见安排和不应外泄的核验信息。
func ownEntry(stage string) (DeskCase, DeskAccess) {
	q, v := deskFixture(stage)
	q.Arrangement = EntryArrangement{Company: "甲", Store: "一店", Position: "员", PayAmount: "3500", Start: "2028-03-01", PreviousStart: "2028-02-29"}
	q.Detail = DeskDetail{Opinion: "内部意见", Duplicate: "查重结果", Difference: "同名核对", Reason: "编制", Missing: "工资组"}
	q.NameReview = true
	v.Root, v.Self, v.ShowDetail = q.Subject, true, true
	v.Allowed = []string{"SAVE", "SUBMIT", "SUPPLEMENT", "CONFIRM", "APPROVE", "TAKE_OVER", "QUERY_DATE", "VIEW"}
	return q, v
}

// TestPER0063Self 已核验阶段仍可看安排和金额，不能泄露任何核对文字和按钮。
func TestPER0063Self(t *testing.T) {
	q, v := ownEntry("VERIFY")
	p, ok := q.MyEntry(v)
	if !ok || p.Arrangement == nil || *p.Arrangement != q.Arrangement || len(p.Actions) != 0 {
		t.Fatal(p)
	}
	checkSelfFields(t, p)
	// 员工访问同一路径时不能退化成管理进度。
	if _, ok := q.Progress(v); ok {
		t.Fatal("本人进入内部工作台")
	}
}

// checkSelfFields 序列化后也不能夹带任何内部字段或名称。
func checkSelfFields(t *testing.T, p EntrySelf) {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"内部意见", "查重结果", "同名", "编制", "工资组", "另一位", "Opinion", "Duplicate"} {
		if strings.Contains(string(b), private) {
			t.Fatal("泄露内部字段", private)
		}
	}
}

// TestPER0063SelfBinding 旧账号、他人、代办人、草稿均不可见。
func TestPER0063SelfBinding(t *testing.T) {
	for _, change := range []func(*DeskCase, *DeskAccess){
		func(_ *DeskCase, v *DeskAccess) { v.Root = "他人" },
		func(_ *DeskCase, v *DeskAccess) { v.Principal = "本人" },
		func(_ *DeskCase, v *DeskAccess) { v.Current = false },
		func(_ *DeskCase, v *DeskAccess) { v.Self = false },
		func(_ *DeskCase, v *DeskAccess) { v.Tenant++ },
		func(q *DeskCase, _ *DeskAccess) { q.Stage = "DRAFT" },
		func(q *DeskCase, _ *DeskAccess) { q.Kind = "MOVE" },
	} {
		// 逐项核对本人入口限制。
		q, v := ownEntry("FILL")
		change(&q, &v)
		if _, ok := q.MyEntry(v); ok {
			t.Fatal("越界可读")
		}
	}
}

// TestPER0063SelfActions 只显示本阶段授权的本人动作，提交后不能继续改。
func TestPER0063SelfActions(t *testing.T) {
	q, v := ownEntry("FILL")
	p, _ := q.MyEntry(v)
	if !slices.Equal(p.Actions, []string{"SAVE", "SUBMIT"}) {
		t.Fatal(p)
	}
	q.Stage = "SUPPLEMENT"
	p, _ = q.MyEntry(v)
	if !slices.Equal(p.Actions, []string{"SUPPLEMENT", "CONFIRM"}) {
		t.Fatal(p)
	}
	checkSelfProxy(t, q, v)
}

// checkSelfProxy 改为代录后必须停写，未知时只提示核对。
func checkSelfProxy(t *testing.T, q DeskCase, v DeskAccess) {
	t.Helper()
	q.ByHR = true
	p, _ := q.MyEntry(v)
	if slices.Contains(p.Actions, "SUPPLEMENT") {
		t.Fatal("代录改为双写", p)
	}
	q.Stage = "PENDING"
	q.Unknown = true
	p, _ = q.MyEntry(v)
	if len(p.Actions) > 0 || p.Hint != "公司正在核实办理结果" {
		t.Fatal(p)
	}
}

// TestPER0063SelfHint 代录、卡住、改期、实到日和取消各用本人提示。
func TestPER0063SelfHint(t *testing.T) {
	for _, pair := range [][2]string{
		{"BLOCKED", "公司正在审批"}, {"DATE_PENDING", "公司正在核实办理结果"},
		{"DATE_FAILED", "公司正在核实办理结果"}, {"FAILED", "已报到，正在办理"},
		{"ARRIVAL_LOCKED", "已报到，公司正在核实入职日期"},
	} {
		q, v := ownEntry(pair[0])
		p, ok := q.MyEntry(v)
		if !ok || p.Hint != pair[1] || len(p.Actions) > 0 {
			t.Fatal(pair, p)
		}
	}
	checkSelfEnd(t)
}

// checkSelfEnd 取消后只显示状态和联系提示，正式入职才展示本人工号。
func checkSelfEnd(t *testing.T) {
	t.Helper()
	q, v := ownEntry("CANCELLED")
	q.StaffNo = "A00001"
	p, ok := q.MyEntry(v)
	if !ok || p.Arrangement != nil || p.StaffNo != "" || !strings.Contains(p.Hint, "联系 HR") {
		t.Fatal(p)
	}
	// 已报到与普通取消的提示不同。
	q.Reported = true
	p, _ = q.MyEntry(v)
	if p.Hint != "已报到，本次入职未办成，请联系 HR" {
		t.Fatal(p)
	}
	q.Stage = "APPLIED"
	p, _ = q.MyEntry(v)
	if p.StaffNo != q.StaffNo || p.Arrangement == nil {
		t.Fatal(p)
	}
}
