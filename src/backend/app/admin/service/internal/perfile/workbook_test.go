// 在解压及重组后核对实际工作簿。
package perfile

import (
	"bytes"
	"reflect"
	"testing"
)

// TestPERImportCheckWorkbook 多表、文本编号和公式引导符应以原始文本回读。
func TestPERImportCheckWorkbook(t *testing.T) {
	tables := []Sheet{{Name: "人员", Rows: [][]string{{"编号", "姓名"}, {"0007", "甲<&\"乙"}, {"0008", "=1"}}}, {Name: "任职", Rows: [][]string{{"A", "B", "C"}, {"1", "", "0"}}}}
	raw, err := Workbook(tables)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadWorkbook(raw)
	if err != nil || !reflect.DeepEqual(tables, got) {
		// 读取原始 XML 核验单元格类型。
		t.Fatal("回读", err, got)
	}
	parts, err := Unpack(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(parts[required[4]], []byte("inlineStr")) || bytes.Contains(parts[required[4]], []byte("<f>")) {
		t.Fatal("未保护文本")
	}
}

// TestPERImportCheckCell 检验共享字符串、数值类型与列定位。
func TestPERImportCheckCell(t *testing.T) {
	raw, err := Workbook([]Sheet{{Name: "人员", Rows: [][]string{{"A", "B"}}}})
	if err != nil {
		t.Fatal(err)
	}
	parts, err := Unpack(raw)
	if err != nil {
		t.Fatal(err)
	}
	checkCells(t, parts)
}

// checkCells 验证替换后的物理数据区。
func checkCells(t *testing.T, parts map[string][]byte) {
	parts["xl/sharedStrings.xml"] = []byte("<sst><si><t>0007</t></si></sst>")
	orig := parts[required[4]]
	add := func(s string) []byte {
		return bytes.Replace(orig, []byte("</sheetData>"), []byte(`<row r="2">`+s+"</row></sheetData>"), 1)
	}
	parts[required[4]] = add(`<c r="A2" t="s"><v>0</v></c><c r="B2"><v>0</v></c>`)
	got, err := ReadWorkbook(packTest(t, parts))
	if err != nil || got[0].Rows[1][0] != "0007" || !got[0].Numbers["B2"] {
		t.Fatal("类型", err)
	}
	// 不采纳缺失、重复或越界的位置，也不信任公式缓存。
	for _, s := range []string{`<c r="CW2"/>`, `<c r="A2"><f>1</f><v>1</v></c>`, `<c r="A2"/><c r="A2"/>`, `<c r="B2" t="s"><v>8</v></c>`, `<c r="A1"/>`} {
		parts[required[4]] = add(s)
		if _, err := ReadWorkbook(packTest(t, parts)); err == nil {
			t.Fatal("错误工作簿通过", s)
		}
	}
}
