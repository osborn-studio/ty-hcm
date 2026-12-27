// 证件与工资卡仅使用合成字段，表中保留八类期望提示。
package per

import (
	"strings"
	"testing"
)

// sample22 表示一个合成引擎读数和不含原文的预期。
type sample22 struct {
	name    string      // 场景
	target  PhotoTarget // 填写项
	read    Observation // 识别
	verdict string      // 预期结果
	problem bool        // 优先核实
}

// samples22 覆盖七种上线前需校验的照片以及非比对项。
func samples22() []sample22 {
	id := PhotoTarget{Field: IDNumber, Value: "合成证号甲"}
	card := PhotoTarget{Field: CardHolder, Value: "合成人甲"}
	expiry := PhotoTarget{Field: IDExpiry, Start: "2027-01-26"}
	return []sample22{
		{"一致", id, Observation{Text: id.Value}, "一致", false},
		{"号码不符", id, Observation{Text: "合成证号乙"}, "不一致", true},
		{"缺角", id, Observation{Text: id.Value, Obscured: true}, "看不清", true},
		// 银行卡反光、本人归属和未印姓名分别核实。
		{"反光", PhotoTarget{Field: CardNumber, Value: "001234567890"}, Observation{Obscured: true}, "看不清", true},
		{"他人卡", card, Observation{Text: "合成人乙"}, "不一致", true},
		{"未印持卡人", card, Observation{NoName: true}, "卡上没有姓名", true},
		{"已到期", expiry, Observation{Text: "2027-01-25"}, "已过期", true},
		{"当天有效", expiry, Observation{Text: expiry.Start}, "没有过期", false},
		{"电话", PhotoTarget{Field: PhoneCheck}, Observation{}, "不用比对", false},
		{"护照", PhotoTarget{Field: IDName, OtherDocument: true}, Observation{}, "没有识别", false},
	}
}

// TestPER0022Samples 比对只能给建议，人工核对时员工端不显示自动结果。
func TestPER0022Samples(t *testing.T) {
	var rows []PhotoHint
	for _, s := range samples22() {
		got, err := s.target.Compare(s.read)
		if err != nil || string(got.Result) != s.verdict || got.Exception() != s.problem || got.Field != s.target.Field {
			t.Fatalf("错误场景 %s", s.name)
		}
		// 员工提醒不能显示替换原文或阻止提交。
		if (got.Reminder() != "") != s.problem || got.Source == "" {
			t.Fatal(s.name)
		}
		rows = append(rows, got)
	}
	PrioritizePhotos(rows)
	if rows[0].Field != IDNumber || rows[0].Result != "不一致" || rows[5].Result != "已过期" || rows[6].Result != "一致" {
		t.Fatal("未优先显示疑点")
	}
}

// TestPER0022Days 自然日改期重算，读不清的日期不得按长期有效处理。
func TestPER0022Days(t *testing.T) {
	target := PhotoTarget{Field: IDExpiry, Start: "2027-01-24"}
	for read, want := range map[string]PhotoResult{"2027-01-25": "没有过期", "长期": "没有过期", "2027-02-29": "看不清", "": "看不清"} {
		got, err := target.Compare(Observation{Text: read})
		if err != nil || got.Result != want {
			t.Fatal("证件有效期")
		}
	}
	// 同一证件到期后改期须再次核对。
	target.Start = "2027-01-26"
	got, err := target.Compare(Observation{Text: "2027-01-25"})
	if err != nil || got.Result != "已过期" {
		t.Fatal("改期未复核")
	}
	target.Start = "2027-02-29"
	if _, err = target.Compare(Observation{Text: "长期"}); err == nil {
		t.Fatal("入职日无效")
	}
}

// TestPER0022Photos 核验是否交齐照片，不以自动识别为前置。
func TestPER0022Photos(t *testing.T) {
	for _, p := range []PhotoSet{{Front: 1, Bank: 3}, {Front: 1, Back: 1, Bank: 3}, {Both: 1, Bank: 3}, {Front: 1, Back: 2}, {OtherDocument: true, Front: 1, Bank: 3}} {
		if p.Complete() {
			t.Fatal("材料不足仍放行")
		}
	}
	for _, p := range []PhotoSet{{Front: 1, Back: 2, Bank: 3}, {Both: 1, Confirmed: true, Bank: 3}, {OtherDocument: true, Info: 2, Bank: 3}} {
		if !p.Complete() {
			t.Fatal("错拦完整资料")
		}
	}
}

// TestPER0022Card 固定为本人，去除空格但保留前导零。
func TestPER0022Card(t *testing.T) {
	got, err := NewPayCard(" 合成人 ", " 合成银行 ", "00 1234 5678 90")
	if err != nil || got.Number != "001234567890" || got.Bank != "合成银行" || got.Holder != "合成人" {
		t.Fatal("工资卡格式")
	}
	for _, s := range []string{"12345678901", "12345678901A", "12345678901０", "12345678901\t2", strings.Repeat("1", 20)} {
		if _, err = NewPayCard("合成人", "合成银行", s); err == nil {
			t.Fatal("错误卡号通过")
		}
	}
	// 本人和开户行也须符合长度要求。
	if _, err = NewPayCard(" ", got.Bank, got.Number); err == nil {
		t.Fatal("无本人姓名")
	}
	if _, err = NewPayCard(got.Holder, strings.Repeat("行", 61), got.Number); err == nil {
		t.Fatal("银行名过长")
	}
	compareCard22(t, got)
}

// compareCard22 核对文本空格不影响卡号。
func compareCard22(t *testing.T, got PayCard) {
	target := PhotoTarget{Field: CardNumber, Value: got.Number}
	hint, err := target.Compare(Observation{Text: "00 1234567890"})
	if err != nil || hint.Result != "一致" {
		t.Fatal("卡号空格误报")
	}
}

// TestPER0022CardFragment 缺角后前段、中段、尾段即使有十二位以上也不是完整卡号。
func TestPER0022CardFragment(t *testing.T) {
	target := PhotoTarget{Field: CardNumber, Value: "0000000012345678"}
	for _, sample := range []Observation{
		{Text: "0000 0000 1234 56"}, {Text: "000000123456"}, {Text: "0000 1234 5678"},
		{Text: "5678"}, {Text: "0000 0000 1234", Obscured: true},
	} {
		hint, err := target.Compare(sample)
		// 缺损标识和正常格式的截短读数均应提示人工，不依靠识别引擎打分。
		if err != nil || !hint.Exception() || (hint.Result != Different && hint.Result != Obscured) {
			t.Fatal("把截短卡号或局部读数当作完整匹配")
		}
	}
}
