// 本人提交的文字、版本、照片集合和只读安排须同时满足。
package per

import (
	"strings"
	"testing"
)

// filled0035 已验证的合成照片只有引用，身份证使用虚构区划和序列。
func filled0035() EntryForm {
	return EntryForm{Name: "合成姓名", Phone: "+8613900000000", Document: "ID", Number: "99000020000229001X", Proof: originals21(),
		Bank: "合成银行", Holder: "合成姓名", Card: "0000 1234 5678", Photos: []Original{{ID: 29, Edition: 1, Secret: 30, UID: "card", Category: "BANK_CARD", Scope: "owner"}}}
}

// codes0035 测试来源只允许已核实号码和合成护照，不能以非空代替属地核验。
func codes0035() EntryFormat {
	return EntryFormat{Phone: func(s string) bool { return s == "+8613900000000" }, Document: func(kind, no string) bool { return kind == "PASSPORT" && !strings.Contains(no, "?") }}
}

// TestPER0035ID 身份证日期和校验位单独复核，非身份证不得借用两面清单。
func TestPER0035ID(t *testing.T) {
	f := filled0035()
	if err := f.Check(codes0035()); err != nil {
		t.Fatal("合法身份证未通过", err)
	}
	// 按合法身份证分别破坏日期、校验位或输入格式。
	for _, bad := range []string{"", "1234", "99000020000229001Y", "990000200002290010", "990000200102290017", "99000020000229 01X", "99000020000229001X\n"} {
		f.Number = bad
		if f.Check(codes0035()) == nil {
			t.Fatal("错误身份证可提交")
		}
	}
	// 证件类型变化时，旧照片不能顶替本次要求的信息页。
	f = filled0035()
	f.Document, f.Number = "PASSPORT", "0012"
	if f.Check(codes0035()) == nil {
		t.Fatal("护照误用身份证照片")
	}
	f.Proof.Document, f.Proof.Other = "PASSPORT", true
	f.Proof.Files = f.Proof.Files[:1]
	f.Proof.Files[0].Category = "ID_INFO"
	checkPassport0035(t, f)
}

// checkPassport0035 号码按文本保留前零，按 Unicode 字符而非字节判长度。
func checkPassport0035(t *testing.T, f EntryForm) {
	t.Helper()
	for _, good := range []string{"0", "0012", strings.Repeat("测", 64)} {
		f.Number = good
		if f.Check(codes0035()) != nil {
			t.Fatal("有效资料页未通过")
		}
	}
	for _, bad := range []string{"", "?", strings.Repeat("测", 65), "abc\t"} {
		f.Number = bad
		if f.Check(codes0035()) == nil {
			t.Fatal("未核种类和边界")
		}
	}
}

// TestPER0035Photos 正反面、明确双面原件和银行卡照分别检查，不能复用密文冒充另一份。
func TestPER0035Photos(t *testing.T) {
	f := filled0035()
	f.Proof.Files = f.Proof.Files[:1]
	if f.Check(codes0035()) == nil {
		t.Fatal("缺背面")
	}
	f.Proof.Files[0].Category = "ID_BOTH"
	if f.Check(codes0035()) == nil {
		t.Fatal("未明确双面")
	}
	f.Proof.Confirmed = true
	if f.Check(codes0035()) != nil {
		t.Fatal("明确双面不能提交")
	}
	checkCardPhoto0035(t, f)
}

// checkCardPhoto0035 银行卡照须独立提供，不能用同一证件照片代替。
func checkCardPhoto0035(t *testing.T, f EntryForm) {
	t.Helper()
	f.Photos = nil
	if f.Check(codes0035()) == nil {
		t.Fatal("缺卡照")
	}
	f = filled0035()
	f.Photos[0].Secret = f.Proof.Files[0].Secret
	if f.Check(codes0035()) == nil {
		t.Fatal("原件跨槽冒用")
	}
}

// TestPER0035Profile 户名不符、业务时未核属地及越界字段拒绝提交。
func TestPER0035Profile(t *testing.T) {
	f := filled0035()
	f.Card = strings.Repeat("0", 19)
	if f.Check(codes0035()) != nil {
		t.Fatal("19 位卡号错误")
	}
	for _, bad := range []string{"12345678901", "00001111222233334444", "1234567\t890123", "12345-67890123"} {
		f.Card = bad
		if f.Check(codes0035()) == nil {
			t.Fatal("卡号越界")
		}
	}
	checkProfile0035(t)
}

// checkProfile0035 文本、持卡人和当前属地规则都要独立核实。
func checkProfile0035(t *testing.T) {
	t.Helper()
	f := filled0035()
	for field, bad := range map[*string]string{&f.Bank: strings.Repeat("银", 61), &f.Name: strings.Repeat("名", 121), &f.Phone: "+8613900000001", &f.Holder: "他人"} {
		old := *field
		*field = bad
		if f.Check(codes0035()) == nil {
			t.Fatal("文字或主体错误")
		}
		*field = old
	}
	if f.Check(EntryFormat{}) == nil {
		t.Fatal("缺属地依据仍通过")
	}
}
