// 分段名册工作簿验收固定真实消息、中文列序与文本单元格安全。
package perfile

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// TestPERExportPayrollWorkbook 核对上海闰月四行明细、统计、异常及原始文本。
func TestPERExportPayrollWorkbook(t *testing.T) {
	t.Run("三段责任换版后四行", testPayrollWorkbookRows)
	t.Run("受控异常清单", testPayrollWorkbookIssues)
}

// testPayrollWorkbookRows 逐字段核对全量目标月及不重复计薪统计。
func testPayrollWorkbookRows(t *testing.T) {
	report := payrollExportReport()
	raw, err := PayrollWorkbook(report)
	if err != nil {
		t.Fatal("生成工资工作簿失败", err)
	}
	sheets := requirePayrollExportSheets(t, raw)
	// 明细必须保留输入顺序、全部来源字段和月内首末日。
	requirePayrollExportRows(t, sheets[0], payrollExportWantRows(report.Items))
	requirePayrollExportRows(t, sheets[1], payrollExportStats(report))
	requirePayrollExportRows(t, sheets[2], [][]string{{"异常代码"}})
	requirePayrollExportText(t, raw, sheets)
}

// testPayrollWorkbookIssues 单独核对不可采用结论和稳定的受控异常顺序。
func testPayrollWorkbookIssues(t *testing.T) {
	report := payrollExportBlockedReport()
	raw, err := PayrollWorkbook(report)
	if err != nil {
		t.Fatal("生成异常工资工作簿失败", err)
	}
	sheets := requirePayrollExportSheets(t, raw)
	requirePayrollExportRows(t, sheets[1], payrollExportStats(report))
	want := [][]string{{"异常代码"}, {"PENDING"}, {"COST_UNBALANCED"}}
	requirePayrollExportRows(t, sheets[2], want)
}

// payrollExportReport 返回一人、一雇佣、三正式段和四实际输出行的完整快照。
func payrollExportReport() *api.PersonnelPayrollReply {
	return &api.PersonnelPayrollReply{
		Items: payrollExportRows(), People: 1, Employments: 1, Segments: 3,
		Payable: 1, Rows: 4, Eligible: true, Snapshot: "snapshot-202802-0007",
	}
}

// payrollExportBlockedReport 将同一快照标为待核及成本不平，所有行均不可计薪。
func payrollExportBlockedReport() *api.PersonnelPayrollReply {
	report := payrollExportReport()
	report.Issues = []string{"PENDING", "COST_UNBALANCED"}
	report.Eligible = false
	// 异常快照仍保留获权明细，但每行都必须停止计薪。
	for _, row := range report.Items {
		row.NonPayable = true
	}
	return report
}

// payrollExportRows 按二月一日、十六日、二十五日和二十日来源顺序给出四行。
func payrollExportRows() []*api.PersonnelPayrollRow {
	first := payrollExportFirst()
	second := payrollExportSecond()
	// 二十五日独立构造 S2 后续片，避免浅拷贝修改十六日来源行。
	later := payrollExportSecond()
	later.MonthFirst, later.MonthLast = "2028-02-25", "2028-02-29"
	later.Digest = strings.Repeat("c", 64)
	support := payrollExportSupport()
	return []*api.PersonnelPayrollRow{first, second, later, support}
}

// payrollExportBase 固定四行共享的人员、雇佣、计薪和发薪来源。
func payrollExportBase() *api.PersonnelPayrollRow {
	return &api.PersonnelPayrollRow{
		PersonNo: "P-0007", StaffNo: "0007", EmploymentNo: "E-202802-0007",
		Company: "co-shanghai", Position: "pos-a", Share: "A", Fte: "1.0",
		PayGroup: "X", Payor: "payor-shanghai", Currency: "CNY", BookId: "7",
	}
}

// payrollExportFirst 返回跨月 S1 在二月内的甲店主职片。
func payrollExportFirst() *api.PersonnelPayrollRow {
	row := payrollExportBase()
	row.SegmentNo, row.Kind = "S1", "PRIMARY"
	row.Store, row.Worksite, row.OrgId, row.OrgVersion = "1", "store-a", "1", "org-v1"
	row.First, row.Last = "2028-01-10", "2028-02-15"
	row.MonthFirst, row.MonthLast = "2028-02-01", "2028-02-15"
	// 原单号超过 JavaScript 安全整数，导出不得发生精度变化。
	row.CaseId, row.RevisionId, row.ApprovalVersion = "9007199254740993", "1001", "1"
	row.Digest = strings.Repeat("a", 64)
	return row
}

// payrollExportSecond 返回 S2 换版前从十六日至二十四日的乙店主职片。
func payrollExportSecond() *api.PersonnelPayrollRow {
	row := payrollExportBase()
	row.SegmentNo, row.Kind = "S2", "PRIMARY"
	row.Store, row.Worksite, row.OrgId, row.OrgVersion = "2", "store-b", "2", "org-v2"
	row.Position, row.First, row.Last = "pos-b", "2028-02-16", ""
	row.MonthFirst, row.MonthLast = "2028-02-16", "2028-02-24"
	row.CaseId, row.RevisionId, row.ApprovalVersion = "9007199254740994", "1002", "2"
	row.Digest = strings.Repeat("b", 64)
	return row
}

// payrollExportSupport 返回引用 S2 的丙店支援，公式型工作地仅为合成攻击样本。
func payrollExportSupport() *api.PersonnelPayrollRow {
	row := payrollExportBase()
	row.SegmentNo, row.Kind = "S3", "SECONDMENT"
	row.Store, row.Worksite, row.OrgId, row.OrgVersion = "3", "=1+1", "3", "org-v3"
	row.Position, row.First, row.Last = "pos-c", "2028-02-20", "2028-02-22"
	row.MonthFirst, row.MonthLast = "2028-02-20", "2028-02-22"
	row.ParentSegment = "S2"
	row.CaseId, row.RevisionId, row.ApprovalVersion = "9007199254740995", "1003", "1"
	row.Digest, row.NonPayable = strings.Repeat("d", 64), true
	return row
}

// payrollExportWantRows 固定中文表头，并按消息字段逐列形成独立期望。
func payrollExportWantRows(items []*api.PersonnelPayrollRow) [][]string {
	rows := [][]string{payrollExportHeader()}
	// 每一列都直接对应一个协议字段，不能省略空原段末日或空父段。
	for _, row := range items {
		rows = append(rows, payrollExportCells(row))
	}
	return rows
}

// payrollExportHeader 明确全部二十七列的业务含义和稳定顺序。
func payrollExportHeader() []string {
	return []string{
		"人员号", "工号", "雇佣号", "段号", "种类", "雇主", "归属门店", "实际工作地",
		"组织编号", "组织版本", "岗位", "计薪份额", "FTE", "工资组", "发薪方", "币种",
		"实际段首日", "实际段末日", "月内首日", "月内末日", "父段号", "原单号", "来源修订号",
		"批准修订序号", "主核算账套", "行摘要", "不可计薪",
	}
}

// payrollExportCells 以协议字段顺序给出一行期望，布尔值采用清晰中文。
func payrollExportCells(row *api.PersonnelPayrollRow) []string {
	return []string{
		row.PersonNo, row.StaffNo, row.EmploymentNo, row.SegmentNo, row.Kind, row.Company, row.Store, row.Worksite,
		row.OrgId, row.OrgVersion, row.Position, row.Share, row.Fte, row.PayGroup, row.Payor, row.Currency,
		row.First, row.Last, row.MonthFirst, row.MonthLast, row.ParentSegment, row.CaseId, row.RevisionId,
		row.ApprovalVersion, row.BookId, row.Digest, payrollExportFlag(row.NonPayable),
	}
}

// payrollExportStats 固定人员、雇佣、正式段、非重复计薪份额和实际行数。
func payrollExportStats(report *api.PersonnelPayrollReply) [][]string {
	header := []string{"人员数", "雇佣数", "任职段数", "非重复计薪份额数", "输出行数", "可采用", "快照"}
	values := []string{"1", "1", "3", "1", "4", payrollExportFlag(report.Eligible), report.Snapshot}
	return [][]string{header, values}
}

// payrollExportFlag 将是否标记转换为不会歧义的中文文本。
func payrollExportFlag(value bool) string {
	if value {
		return "是"
	}
	return "否"
}

// requirePayrollExportSheets 只约束清晰的工作表名称和顺序，不绑定样式。
func requirePayrollExportSheets(t *testing.T, raw []byte) []Sheet {
	t.Helper()
	sheets, err := ReadWorkbook(raw)
	if err != nil {
		t.Fatal("真实工作簿回读失败", err)
	}
	if len(sheets) != 3 {
		t.Fatal("工作表数量错误", len(sheets))
	}
	for index, name := range []string{"分段明细", "统计", "受控异常清单"} {
		if sheets[index].Name != name {
			t.Fatal("工作表名称或顺序错误", index, sheets[index].Name)
		}
	}
	// 名称与顺序核对完成后返回三表，供逐字段断言使用。
	return sheets
}

// requirePayrollExportRows 比较完整二维文本，逐字段及逐行定位差异。
func requirePayrollExportRows(t *testing.T, sheet Sheet, want [][]string) {
	t.Helper()
	if !reflect.DeepEqual(sheet.Rows, want) {
		t.Fatalf("工作表 %s 内容不符\n实际：%q\n期望：%q", sheet.Name, sheet.Rows, want)
	}
}

// requirePayrollExportText 核实前导零和超长号的文本类型及公式型内容安全。
func requirePayrollExportText(t *testing.T, raw []byte, sheets []Sheet) {
	t.Helper()
	parts, err := Unpack(raw)
	if err != nil {
		t.Fatal("工作簿解包失败", err)
	}
	// 所有输出单元格均须保持文本，不能由电子表格重新解释。
	for _, sheet := range sheets {
		if len(sheet.Numbers) != 0 {
			t.Fatal("工作表出现数值单元格", sheet.Name, sheet.Numbers)
		}
	}
	for name, body := range parts {
		if strings.HasPrefix(name, "xl/worksheets/") && bytes.Contains(body, []byte("<f")) {
			t.Fatal("工作表包含公式", name)
		}
	}
}
