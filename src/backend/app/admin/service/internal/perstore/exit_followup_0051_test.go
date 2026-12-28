// 以逐日跟进的稳定明细模拟已核准来源，不实现第 0039 卡的下游交接。
package perstore

import (
	"math"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/roles"
)

// source0051 模拟由原工作和原行恢复的来源。
type source0051 string

// ItemKey 模拟逐日接口按锁内依据取稳定键。
func (s source0051) ItemKey() (string, error) {
	if s == "" {
		return "", roles.ErrInvalid
	}
	return string(s), nil
}

// followup0051 一次更正仅处理指定当日和前件。
func followup0051() (exitFollowup, exitFollowupEdit) {
	ref := exitFollowupRef{item: "工资", period: "D20261224", id: 71, edition: 1, version: 3}
	f := exitFollowup{ref: ref, kind: "SETTLEMENT", owner: 4, status: "CLOSED", proof: "已结清"}
	return f, exitFollowupEdit{source: source0051("工资"), expected: ref, actor: party0054(4, "负责人"), action: "CORRECT", key: "更正一", proof: "新增待核差异"}
}

// TestPER0051IndependentHolds 结清、争议、补核逐项判断，不用已受理替代实际结清。
func TestPER0051IndependentHolds(t *testing.T) {
	f, _ := followup0051()
	for _, tc := range [][3]string{
		{"SETTLEMENT", "CLOSED", ""}, {"DISPUTE", "PENDING", "DISPUTE"}, {"SETTLEMENT", "ACCEPTED", "SETTLEMENT"},
		{"EXPENSE", "PENDING", "VERIFY"}, {"DISPUTE", "CLOSED", ""}, {"EXPENSE", "UNKNOWN", "VERIFY"},
	} {
		item := f
		item.kind, item.status = tc[0], tc[1]
		if got := item.hold(); got != tc[2] {
			t.Errorf("交接 %v 暂缓原因为 %s", tc, got)
		}
	}
	// 没有核准证据时禁止显示已结清。
	f.proof = ""
	if f.hold() != "VERIFY" {
		t.Fatal("没有结清依据却放行清除")
	}
}

// TestPER0051AppendOnly 已办事项按日追加，原确认和原结论不可逆写。
func TestPER0051AppendOnly(t *testing.T) {
	f, q := followup0051()
	before := f
	d, err := f.decide(q)
	if err != nil || d.action != "APPEND" || d.prior != f.ref || d.edition != 2 || d.key != q.key || d.proof != q.proof || f != before {
		t.Fatalf("更正覆盖原件或没有追加下一版 %+v %v", d, err)
	}
	// 第二次更正必须指向已核实的最新一版。
	f.ref.id, f.ref.edition, f.proof = 72, 2, q.proof
	if _, err = f.decide(q); err == nil {
		t.Fatal("旧版可再次追加")
	}
	q.expected, q.key, q.proof = f.ref, "更正二", "下一份差异"
	if d, err = f.decide(q); err != nil || d.prior.id != 72 || d.edition != 3 {
		t.Fatalf("更正未承接最近版次 %+v %v", d, err)
	}
}

// TestPER0051RejectOverwrite 改回未完、非责任人、跨项跨日、下游未回均不允许改结论。
func TestPER0051RejectOverwrite(t *testing.T) {
	for name, edit := range map[string]func(*exitFollowup, *exitFollowupEdit){
		"退回":    func(_ *exitFollowup, q *exitFollowupEdit) { q.action = "PENDING" },
		"重复完成":  func(_ *exitFollowup, q *exitFollowupEdit) { q.action = "CLOSE"; q.key = "" },
		"失权":    func(_ *exitFollowup, q *exitFollowupEdit) { q.actor.authorized = false },
		"非负责人":  func(_ *exitFollowup, q *exitFollowupEdit) { q.actor = party0054(8, "他人") },
		"别的明细":  func(_ *exitFollowup, q *exitFollowupEdit) { q.source = source0051("其他") },
		"明细不可查": func(_ *exitFollowup, q *exitFollowupEdit) { q.source = source0051("") },
		// 同一明细的日期、版次和更正凭据都不得串用。
		"旧版":    func(_ *exitFollowup, q *exitFollowupEdit) { q.expected.version-- },
		"跨日":    func(_ *exitFollowup, q *exitFollowupEdit) { q.expected.period = "D20261225" },
		"无更正凭据": func(_ *exitFollowup, q *exitFollowupEdit) { q.key = "" },
		"下游未回":  func(f *exitFollowup, _ *exitFollowupEdit) { f.status = "ACCEPTED" },
		"版次溢出":  func(f *exitFollowup, q *exitFollowupEdit) { f.ref.edition = math.MaxInt64; q.expected = f.ref },
	} {
		f, q := followup0051()
		edit(&f, &q)
		if d, err := f.decide(q); err == nil || d != (exitFollowupDecision{}) {
			t.Errorf("%s 不应获准 %+v", name, d)
		}
	}
}

// TestPER0051OwnerManual 未接自动结果的项目由负责人补核，有投递在途时不得用手填替代。
func TestPER0051OwnerManual(t *testing.T) {
	f, q := followup0051()
	f.status, f.proof = "PENDING", ""
	q.action, q.key, q.proof = "CLOSE", "", "负责人核实"
	if d, err := f.decide(q); err != nil || d.action != "CLOSE" || d.edition != 1 || d.prior != f.ref {
		t.Fatalf("人工补核无法完成原项 %+v %v", d, err)
	}
	f.downstream = true
	if _, err := f.decide(q); err == nil {
		t.Fatal("允许用人工登记代替下游结果")
	}
}

// TestPER0056VerifyManual 只接受无下游的离职七项，不能原样交回待核依据。
func TestPER0056VerifyManual(t *testing.T) {
	f, q := followup0051()
	f.kind, f.status, f.proof, f.ref.period = "PAY", "VERIFY", "登记", "NONE"
	q.expected, q.action, q.key, q.proof = f.ref, "CLOSE", "", "核结"
	if d, err := f.decide(q); err != nil || d.action != "CLOSE" {
		t.Fatalf("负责人核结被拒 %v", err)
	}
	// 除待核状态外，下游、来源类别和本次依据也必须同时符合。
	for _, edit := range []func(*exitFollowup){
		func(v *exitFollowup) { v.downstream = true },
		func(v *exitFollowup) { v.kind = "ADJUST" },
		func(v *exitFollowup) { v.proof = q.proof },
	} {
		next := f
		edit(&next)
		if _, err := next.decide(q); err == nil {
			t.Fatal("下游在途、补差或旧依据不得代结")
		}
	}
}

// TestPER0051ProofRef 长交接证明使用交接侧已核的引用，不截为业务键。
func TestPER0051ProofRef(t *testing.T) {
	f, q := followup0051()
	f.proof = strings.Repeat("a", 128)
	q.proof = strings.Repeat("b", 128)
	if d, err := f.decide(q); err != nil || d.proof != q.proof || f.hold() != "" {
		t.Fatalf("合法交接依据被截断或拒绝 %+v %v", d, err)
	}
	q.proof = " "
	if _, err := f.decide(q); err == nil {
		t.Fatal("空白证据不能申请更正")
	}
}
