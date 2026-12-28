// 人工核验只接受明确结论，异常留因，退回不得送审。
package per

import (
	"strings"
	"testing"
)

// TestPER0022Verify 样本每一项都需要 HR 操作，异常通过或退回都必须留因。
func TestPER0022Verify(t *testing.T) {
	for _, s := range samples22() {
		h, err := s.target.Compare(s.read)
		if err != nil || (PhotoDecision{}).Validate(h) == nil {
			t.Fatal("自动形成结论")
		}
		// 逐项模拟经办已对照，但尚未给出例外说明。
		choice := PhotoDecision{Choice: "PASS", Checked: true}
		if h.Field == CardHolder {
			choice.Owner = "CONTACTED"
		}
		if (choice.Validate(h) != nil) != s.problem {
			t.Fatal(s.name)
		}
		checkReturn22(t, choice, h)
	}
}

// checkReturn22 退回原因只允许去除首尾空白后的一至五百个字符。
func checkReturn22(t *testing.T, choice PhotoDecision, h PhotoHint) {
	choice.Choice = "RETURN"
	for _, reason := range []string{"", "　 ", "实\t物", strings.Repeat("查", 501)} {
		choice.Reason = reason
		if choice.Validate(h) == nil {
			t.Fatal("无效退回原因")
		}
	}
	choice.Reason = "　" + strings.Repeat("核", 500) + " "
	if choice.Validate(h) != nil {
		t.Fatal("合法退回原因受阻")
	}
}

// TestPER0022Owner 验明他人卡一律退回，误读和未印姓名须分别核实。
func TestPER0022Owner(t *testing.T) {
	choice := PhotoDecision{Choice: "PASS", Checked: true, Reason: "已核对原件"}
	h := PhotoHint{Field: CardHolder, Result: Different}
	for _, owner := range []string{"", "OTHER", "SELF", "CONTACTED"} {
		choice.Owner = owner
		if choice.Validate(h) == nil {
			t.Fatal("未对误读作出核实")
		}
	}
	// 明确标识误读后才能继续。
	choice.Owner = "MISREAD"
	if choice.Validate(h) != nil {
		t.Fatal("已核实误读")
	}
	checkUnprinted22(t, h, choice)
}

// checkUnprinted22 卡上没印姓名须单独向本人核实。
func checkUnprinted22(t *testing.T, h PhotoHint, choice PhotoDecision) {
	h.Result = Unprinted
	if choice.Validate(h) == nil {
		t.Fatal("没有向本人核实")
	}
	choice.Owner = "CONTACTED"
	if choice.Validate(h) != nil {
		t.Fatal("已核实无姓名卡")
	}
	// 若核实为他人卡，允许退回。
	choice.Owner = "OTHER"
	choice.Choice = "RETURN"
	if choice.Validate(h) != nil {
		t.Fatal("他人卡不能退回")
	}
}

// TestPER0022Manual 未识别时人工仍须核实卡主，手工查出的异常也要留因。
func TestPER0022Manual(t *testing.T) {
	h := PhotoHint{Field: CardHolder, Result: NoReading, Source: "银行卡照片"}
	if h.Instruction() != "请人工核对银行卡照片，确认卡上是否印有姓名。未印姓名时无需重拍，请联系本人核实并写明核实方式" || h.Reminder() != "" {
		t.Fatal("提示角色错误")
	}
	choice := PhotoDecision{Choice: "PASS", Checked: true}
	if choice.Validate(h) == nil {
		t.Fatal("人工未核实本人")
	}
	// 即使完全停用识别也不能默认是本人。
	choice.Owner = "OTHER"
	if choice.Validate(h) == nil {
		t.Fatal("实际为他人卡")
	}
	choice.Owner = "SELF"
	if choice.Validate(h) != nil {
		t.Fatal("本人卡不能人工通过")
	}
	checkManual22(t, h, choice)
}

// checkManual22 人工异常也须核实。
func checkManual22(t *testing.T, h PhotoHint, choice PhotoDecision) {
	choice.Finding = Unprinted
	if choice.Validate(h) == nil {
		t.Fatal("人工无姓名卡未留因")
	}
	choice.Owner = "CONTACTED"
	choice.Reason = "已由本人当面确认"
	if choice.Validate(h) != nil {
		t.Fatal("已核实仍无法通过")
	}
}

// TestPER0022Recheck 送审仅能复用逐个仍有效的通过项，不显示卡号或内部说明。
func TestPER0022Recheck(t *testing.T) {
	var required []PhotoVersion
	var reviews []PhotoConclusion
	for _, f := range []PhotoField{IDName, IDType, IDNumber, IDExpiry, CardBank, CardNumber, CardHolder} {
		key := PhotoVersion{Field: f, Asset: 3, Edition: 2, Basis: strings.Repeat("a", 64)}
		required = append(required, key)
		reviews = append(reviews, PhotoConclusion{PhotoVersion: key, Choice: "PASS"})
	}
	// 部分通过和任一退回都不能形成已核验提示。
	if VerifiedPhotos(required, reviews) != "已核验" || VerifiedPhotos(required, reviews[1:]) != "" {
		t.Fatal("逐项结论不完整")
	}
	reviews[0].Choice = "RETURN"
	if VerifiedPhotos(required, reviews) != "" {
		t.Fatal("退回仍送审")
	}
	checkChange22(t, required, reviews)
}

// checkChange22 重拍和改姓名只影响相应项。
func checkChange22(t *testing.T, required []PhotoVersion, reviews []PhotoConclusion) {
	required[0].Edition++
	required[6].Basis = strings.Repeat("b", 64)
	reviews[0] = PhotoConclusion{PhotoVersion: required[0], Choice: "PASS"}
	if VerifiedPhotos(required, reviews) != "" {
		t.Fatal("改姓名后未重核持卡人")
	}
	reviews[6].PhotoVersion = required[6]
	if VerifiedPhotos(required, reviews) != "已核验" {
		t.Fatal("错误作废其他已核项")
	}
}

// TestPER0022BadOwner 退回也不能将无关字符串作为核实方式写入。
func TestPER0022BadOwner(t *testing.T) {
	h := PhotoHint{Field: CardHolder, Result: NoReading}
	d := PhotoDecision{Choice: "RETURN", Checked: true, Reason: "请核实", Owner: "任意文字"}
	if d.Validate(h) == nil {
		t.Fatal("核实方式未限制")
	}
}
