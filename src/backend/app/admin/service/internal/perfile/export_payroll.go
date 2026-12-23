// 将上层核准的工资名册快照渲染为仅含文本单元格的工作簿。
package perfile

import (
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// payrollWorkbookIssueCodes 限定可写入文件的受控异常代码。
var payrollWorkbookIssueCodes = map[string]bool{
	"MISSING_VERSION": true,
	"PENDING":         true,
	"OVERLAP":         true,
	"COST_UNBALANCED": true,
}

// PayrollWorkbook 按明细、统计和受控异常的固定顺序输出全量报告。
func PayrollWorkbook(report *api.PersonnelPayrollReply) ([]byte, error) {
	// 空报告没有可渲染的核准快照。
	if report == nil {
		return nil, ErrFormat
	}
	// 先完成全部输入检查，再创建工作簿。
	detail, err := payrollWorkbookDetail(report.Items)
	if err != nil {
		return nil, err
	}
	issues, err := payrollWorkbookIssues(report.Issues)
	if err != nil {
		return nil, err
	}
	// 复用统一文本写出能力，保留单元格原值且不生成公式。
	return Workbook([]Sheet{detail, payrollWorkbookStats(report), issues})
}

// payrollWorkbookDetail 保留明细输入顺序，并拒绝无法定位的空行。
func payrollWorkbookDetail(items []*api.PersonnelPayrollRow) (Sheet, error) {
	sheet := Sheet{Name: "分段明细", Rows: [][]string{payrollWorkbookHeader()}}
	// 逐行转换协议字段，不改变来源顺序。
	for _, row := range items {
		if row == nil {
			return Sheet{}, ErrFormat
		}
		sheet.Rows = append(sheet.Rows, payrollWorkbookCells(row))
	}
	return sheet, nil
}

// payrollWorkbookHeader 固定二十七列中文表头及其业务顺序。
func payrollWorkbookHeader() []string {
	return []string{
		"人员号", "工号", "雇佣号", "段号", "种类", "雇主", "归属门店", "实际工作地",
		"组织编号", "组织版本", "岗位", "计薪份额", "FTE", "工资组", "发薪方", "币种",
		"实际段首日", "实际段末日", "月内首日", "月内末日", "父段号", "原单号", "来源修订号",
		"批准修订序号", "主核算账套", "行摘要", "不可计薪",
	}
}

// payrollWorkbookCells 逐字段保留文本原值，并以中文表达不可计薪标记。
func payrollWorkbookCells(row *api.PersonnelPayrollRow) []string {
	return []string{
		row.PersonNo, row.StaffNo, row.EmploymentNo, row.SegmentNo, row.Kind, row.Company, row.Store, row.Worksite,
		row.OrgId, row.OrgVersion, row.Position, row.Share, row.Fte, row.PayGroup, row.Payor, row.Currency,
		row.First, row.Last, row.MonthFirst, row.MonthLast, row.ParentSegment, row.CaseId, row.RevisionId,
		row.ApprovalVersion, row.BookId, row.Digest, payrollWorkbookFlag(row.NonPayable),
	}
}

// payrollWorkbookStats 原样呈现报告统计和固定快照引用。
func payrollWorkbookStats(report *api.PersonnelPayrollReply) Sheet {
	header := []string{"人员数", "雇佣数", "任职段数", "非重复计薪份额数", "输出行数", "可采用", "快照"}
	// 统计计数只转换为十进制文本，不参与重新计算。
	values := []string{
		strconv.FormatUint(uint64(report.People), 10), strconv.FormatUint(uint64(report.Employments), 10),
		strconv.FormatUint(uint64(report.Segments), 10), strconv.FormatUint(uint64(report.Payable), 10),
		strconv.FormatUint(uint64(report.Rows), 10), payrollWorkbookFlag(report.Eligible), report.Snapshot,
	}
	return Sheet{Name: "统计", Rows: [][]string{header, values}}
}

// payrollWorkbookIssues 按报告原顺序输出异常，并拒绝未知代码。
func payrollWorkbookIssues(codes []string) (Sheet, error) {
	sheet := Sheet{Name: "受控异常清单", Rows: [][]string{{"异常代码"}}}
	// 只写入协议允许的受控代码。
	for _, code := range codes {
		if !payrollWorkbookIssueCodes[code] {
			return Sheet{}, ErrFormat
		}
		sheet.Rows = append(sheet.Rows, []string{code})
	}
	return sheet, nil
}

// payrollWorkbookFlag 使用明确中文避免布尔显示歧义。
func payrollWorkbookFlag(value bool) string {
	if value {
		return "是"
	}
	return "否"
}
