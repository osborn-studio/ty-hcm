// P102 启用名单沿用 PRD 5.1 的国际区号与本地号码合计长度，按原文本进表。
package perfile

import "testing"

// TestPER0057MobileBounds 带区号、前零及分隔符的真实工作簿分别命中两个边界和两个越界。
func TestPER0057MobileBounds(t *testing.T) {
	for _, v := range []string{"+00 (01)-23", "+00 12345-67890123"} {
		row := openingExample()
		row[1] = v
		got := checkImportExample(t, OpeningLayout, [][]string{openingColumns, row})
		if got.Values["手机号"] != v {
			t.Fatal("手机号区号或前零变化")
		}
	}
	// 仅替换手机列，错误不能误落相邻姓名和证件列。
	for _, v := range []string{"+00 (01)-2", "+00 12345-678901234"} {
		row := openingExample()
		row[1] = v
		raw := importBook(t, Sheet{Name: string(OpeningLayout), Rows: [][]string{openingColumns, row}})
		got, err := OpeningLayout.Check(raw)
		if err != nil || len(got) != 1 || len(got[0].Issues) != 1 || got[0].Issues[0].Code != "MOBILE" || got[0].Issues[0].Column != 2 {
			t.Fatal("越界未定位到手机号", err)
		}
	}
}
