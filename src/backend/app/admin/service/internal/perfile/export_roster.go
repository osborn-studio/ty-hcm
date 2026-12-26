// 将上层按单份授权逐行核对并脱敏后的名册列渲染为单表文本工作簿。
package perfile

// rosterSheetName 普通名册导出的唯一工作表名。
const rosterSheetName = "当前名册"

// RosterWorkbook 按调用方给定的列顺序输出单表“当前名册”：首行为表头，其后每行与表头等宽，全部为文本单元格。
func RosterWorkbook(header []string, rows [][]string) ([]byte, error) {
	// 先完成全部输入检查，再创建工作簿。
	sheet, err := rosterSheet(header, rows)
	if err != nil {
		return nil, err
	}
	// 复用统一文本写出能力，保留前导零与不可信文本的原样，不生成公式。
	return Workbook([]Sheet{sheet})
}

// rosterSheet 拒绝空表头或与表头不等宽的数据行，避免错列、漏列或多余列。
func rosterSheet(header []string, rows [][]string) (Sheet, error) {
	sheet := Sheet{Name: rosterSheetName, Rows: [][]string{header}}
	// 没有任何列的导出无法定位数据。
	if len(header) == 0 {
		return Sheet{}, ErrFormat
	}
	// 逐行核对宽度，不改变调用方给定的行列顺序。
	for _, row := range rows {
		// 循环只做内存核对，宽度不一致的行不得进入文件。
		if len(row) != len(header) {
			return Sheet{}, ErrFormat
		}
		sheet.Rows = append(sheet.Rows, row)
	}
	return sheet, nil
}

// dailyHeaders 与 0012 叶子键对照，不能从旧名册的其他列扩大导出范围。
var dailyHeaders = map[string]string{
	"name": "姓名", "staffNo": "工号", "company": "公司", "department": "部门", "store": "门店", "position": "岗位",
	"relation": "用工类型", "status": "员工状态", "date": "入职日期", "payGroup": "工资组", "phone": "手机号",
}

// DailyColumns 只接受明确、不重复的新版列；空名单也先验证。
func DailyColumns(fields []string) ([]string, error) {
	if len(fields) == 0 || len(fields) > len(dailyHeaders) {
		return nil, ErrFormat
	}
	seen := map[string]bool{}
	header := make([]string, len(fields))
	// 中文表头不使用外部输入。
	for i, k := range fields {
		if seen[k] || dailyHeaders[k] == "" {
			return nil, ErrFormat
		}
		seen[k] = true
		header[i] = dailyHeaders[k]
	}
	return header, nil
}

// DailyValues 只从上游单份授权的原文投影取列，混合授权不允许补空值。
func DailyValues(fields []string, row map[string]string) ([]string, error) {
	if _, err := DailyColumns(fields); err != nil {
		return nil, err
	}
	values := make([]string, len(fields))
	for i, k := range fields {
		value, ok := row[k]
		// 手机号必须为完整原文，不接受掩码或缺失。
		if !ok || k == "phone" && !phoneText.MatchString(phoneSpace.Replace(value)) {
			return nil, ErrFormat
		}
		values[i] = value
	}
	return values, nil
}

// DailyWorkbook 用旧工作簿的显式文本格式渲染严格核准的全部行。
func DailyWorkbook(fields []string, rows []map[string]string) ([]byte, error) {
	header, err := DailyColumns(fields)
	if err != nil {
		return nil, err
	}
	lines := make([][]string, len(rows))
	// 任意一行缺列则停止，不能由空单元格透露未授权人数。
	for i, row := range rows {
		lines[i], err = DailyValues(fields, row)
		if err != nil {
			return nil, err
		}
	}
	return RosterWorkbook(header, lines)
}
