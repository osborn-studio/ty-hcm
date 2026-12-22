// 容量上限只在隔离测试机按真实字节执行。
package perfile

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// TestPERImportCheckBounds 以实际容量校验边界，不能仅测常量。
func TestPERImportCheckBounds(t *testing.T) {
	data := bytes.Repeat([]byte("x"), MaxFile+1)
	if _, err := ReadCSV(data); err == nil {
		t.Fatal("超过单文件大小")
	}
	if _, err := ReadWorkbook(data); err == nil {
		t.Fatal("伪类型")
	}
	// 标题不占数据行数。
	rows := strings.Repeat("0007\n", MaxRows)
	if got, err := ReadCSV([]byte("人员号\n" + rows)); err != nil || len(got) != MaxRows+1 {
		t.Fatal("上限内", err)
	}
	checkExpansion(t)
}

// checkExpansion 同步检查物理列宽和展开量。
func checkExpansion(t *testing.T) {
	cols := make([]string, MaxCols)
	for i := range cols {
		cols[i] = strconv.Itoa(i)
	}
	if _, err := ReadCSV([]byte(strings.Join(cols, ",") + ",extra")); err == nil {
		t.Fatal("列数超限")
	}
	checkExpandedParts(t, cols)
}

// checkExpandedParts 确保展开限制不依赖输入压缩率。
func checkExpandedParts(t *testing.T, cols []string) {
	raw, err := Workbook([]Sheet{{Name: "人员", Rows: [][]string{cols}}})
	if err != nil {
		t.Fatal(err)
	}
	parts, err := Unpack(raw)
	if err != nil {
		t.Fatal(err)
	}
	// 构造格式合法但体积超限的样式表，避免因 XML 错误而误判。
	parts["xl/styles.xml"] = append(append([]byte("<x>"), bytes.Repeat([]byte("x"), MaxExpanded+1)...), []byte("</x>")...)
	if _, err = Unpack(packTest(t, parts)); err == nil {
		t.Fatal("展开超限")
	}
}

// TestPERImportCheckLimits 每批所有工作表累计至多一万行。
func TestPERImportCheckLimits(t *testing.T) {
	sheet := Sheet{Name: "人员", Rows: [][]string{{"编号"}}}
	for n := 0; n < MaxRows; n++ {
		sheet.Rows = append(sheet.Rows, []string{"0007"})
	}
	raw, err := Workbook([]Sheet{sheet, {Name: "雇佣", Rows: [][]string{{"编号"}, {"0008"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReadWorkbook(raw); err == nil {
		t.Fatal("批次总量超限")
	}
}
