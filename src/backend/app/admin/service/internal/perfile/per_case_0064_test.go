// 实际解开新版名册导出，核对每个单元格及压缩包全部部件。
package perfile

import (
	"bytes"
	"slices"
	"testing"
)

// sampleExport 构造含禁止导出原文的合成投影。
func sampleExport() map[string]string {
	return map[string]string{"name": "=合成甲", "staffNo": "0007", "company": "甲", "department": "人事", "store": "东", "position": "助理", "relation": "全职", "status": "正式", "date": "2026-02-01", "payGroup": "月薪", "phone": "+00 0123456",
		"salary": "受限金额", "identity.number": "受限证件", "bank.number": "受限卡号", "identity.photo": "受限照片"}
}

// TestPER0064Workbook 全部允许列按请求顺序写为文本。
func TestPER0064Workbook(t *testing.T) {
	columns := []string{"name", "staffNo", "company", "department", "store", "position", "relation", "status", "date", "payGroup", "phone"}
	raw, err := DailyWorkbook(columns, []map[string]string{sampleExport()})
	if err != nil {
		t.Fatal(err)
	}
	book, err := ReadWorkbook(raw)
	if err != nil || len(book) != 1 || len(book[0].Rows) != 2 || len(book[0].Numbers) != 0 {
		t.Fatal("实际文件结构", err)
	}
	checkExportLines(t, book, columns)
	checkExportXML(t, raw)
}

// checkExportLines 逐格比对中文表头和获权原文。
func checkExportLines(t *testing.T, book []Sheet, columns []string) {
	t.Helper()
	if !slices.Equal(book[0].Rows[0], []string{"姓名", "工号", "公司", "部门", "门店", "岗位", "用工类型", "员工状态", "入职日期", "工资组", "手机号"}) {
		t.Fatal("表头")
	}
	for i, k := range columns {
		if book[0].Rows[1][i] != sampleExport()[k] {
			t.Fatal("未保留文本", i)
		}
	}
}

// checkExportXML 确认连附带元数据也没有禁用内容。
func checkExportXML(t *testing.T, raw []byte) {
	t.Helper()
	parts, err := Unpack(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range parts {
		if bytes.Contains(v, []byte("受限")) || bytes.Contains(v, []byte("<f>")) {
			t.Fatal("禁用内容或公式")
		}
	}
}

// TestPER0064Columns 无列、禁列、部分获权和掩码手机均拒绝，不能靠补空白导出。
func TestPER0064Columns(t *testing.T) {
	for _, cols := range [][]string{nil, {"bank.number"}, {"name", "identity.number"}, {"identity.photo"}, {"salary"}, {"personNo"}, {"caseId"}, {"note"}, {"phone", "phone"}} {
		if b, e := DailyWorkbook(cols, []map[string]string{sampleExport()}); e == nil || len(b) != 0 {
			t.Fatal("越界列", cols)
		}
	}
	// 混合门店中一行没有原文则整份拒绝。
	for _, row := range []map[string]string{{}, {"phone": "***"}, {"phone": ""}} {
		if b, e := DailyWorkbook([]string{"phone"}, []map[string]string{sampleExport(), row}); e == nil || len(b) != 0 {
			t.Fatal("混合授权泄露")
		}
	}
}
