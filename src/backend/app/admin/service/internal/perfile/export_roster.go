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
