// 交接文档核对：docs/endpoints/modules/PER-api-and-sequence.md 中的约定表必须逐条覆盖 40 条契约。
package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// perDocVerbs 是约定表第一列可识别的协议方法；人员入口只应有 POST 与 GET，出现其他方法会在比对时报出。
var perDocVerbs = []string{http.MethodPost, http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions}

// perRoutesDoc 读取交接文档并返回其中约定格式的契约表行；文档尚未交付时直接失败。
func perRoutesDoc(t *testing.T, root string) []perRouteRow {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, perRoutesDocFile))
	// 交接文档由主工程在红测之后写入，缺失即表示尚未交付。
	if os.IsNotExist(err) {
		t.Fatalf("交接文档尚未交付：%s", perRoutesDocFile)
	}
	ensure(t, err)
	return perDocScan(t, strings.Split(string(raw), "\n"))
}

// perDocScan 逐行找出约定格式的契约表行，格式不符的行按行号报告。
func perDocScan(t *testing.T, lines []string) []perRouteRow {
	var rows []perRouteRow
	// 只认协议方法加人员完整路径开头的表行，表头、分隔行和其他表格不受影响。
	for no, line := range lines {
		cells := perDocCells(line)
		if len(cells) < 2 || !perDocVerb(cells[0]) || !strings.HasPrefix(cells[1], perRoutesPrefix) {
			continue
		}
		// 格式不符的行在这里报告，其路径随后会在比对中显示为缺少。
		if row, ok := perDocRow(t, no+1, line, cells); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// perDocRow 把一行约定格式的表行整理成契约行：固定六列、不含反引号、单元格不为空，否则按行号报告。
func perDocRow(t *testing.T, no int, line string, cells []string) (perRouteRow, bool) {
	t.Helper()
	// 第六列是自由说明，前五列依次是协议方法、完整路径、RPC 名、输入与返回消息短名。
	if len(cells) != 6 || !perDocFilled(cells) || strings.Contains(line, "`") {
		t.Errorf("交接文档第 %d 行不是约定的六列表行（不得有反引号或空单元格）：%s", no, cells[1])
		return perRouteRow{}, false
	}
	return perRouteRow{cells[0], cells[1], cells[2], cells[3], cells[4]}, true
}

// perDocCells 把表行切成单元格并去掉首尾空白；转义的竖线不参与切分，非表行返回空切片。
func perDocCells(line string) []string {
	text := strings.TrimSpace(line)
	// 只有以竖线开头的才是表行。
	if !strings.HasPrefix(text, "|") {
		return nil
	}
	// 先去掉行首行尾的竖线与转义的竖线，再按竖线切分。
	cells := strings.Split(strings.ReplaceAll(strings.Trim(text, "|"), `\|`, ""), "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// perDocVerb 判断单元格是否为协议方法；大小写在此不敏感，比对时再要求与契约完全一致。
func perDocVerb(cell string) bool {
	return slices.Contains(perDocVerbs, strings.ToUpper(cell))
}

// perDocFilled 判断约定表的六个单元格是否都不为空。
func perDocFilled(cells []string) bool {
	for _, cell := range cells {
		// 第六列是自由说明，同样不得留空。
		if cell == "" {
			return false
		}
	}
	return true
}
