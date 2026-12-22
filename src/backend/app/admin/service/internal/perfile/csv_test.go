// 外部源标题与真实原值逐项对照。
package perfile

import (
	"strings"
	"testing"
)

// TestPERImportCheckCSV 数值零和带引号的文本不能改写。
func TestPERImportCheckCSV(t *testing.T) {
	rows, err := ReadCSV([]byte("\ufeff编号,姓名,金额,说明\r\n0007,\"甲,\"\"乙\"\"\",0, \r\n"))
	if err != nil || len(rows) != 2 || rows[1][0] != "0007" || rows[1][1] != "甲,\"乙\"" || rows[1][2] != "0" || rows[1][3] != " " {
		t.Fatal("文本未保留", err)
	}
	cols, err := ColumnIndex(rows[0], map[string]string{"编号": "人员号"})
	if err != nil || cols["人员号"] != 0 || cols["金额"] != 2 || len(cols) != 4 {
		t.Fatal("映射错位")
	}
	// 映射目标不得存在歧义。
	for _, m := range []map[string]string{{"编号": "姓名"}, {"编号": ""}, {"未知": "其他"}} {
		if _, err := ColumnIndex(rows[0], m); err == nil {
			t.Fatal("歧义未拒")
		}
	}
}

// TestPERImportCheckCSVBad 错误位置需要与原始行一致。
func TestPERImportCheckCSVBad(t *testing.T) {
	for _, bad := range []string{"", "a,a", "a, ", "a,b\nx", "a\n\x00", "a\n\xff", "a\n\"b", "a\n\nb", "a\n\ufeffx", "a\n" + strings.Repeat("x\n", 10001), strings.Repeat("b,", 100) + "x"} {
		if _, err := ReadCSV([]byte(bad)); err == nil {
			t.Fatal("错误输入被接收", len(bad))
		}
	}
}
