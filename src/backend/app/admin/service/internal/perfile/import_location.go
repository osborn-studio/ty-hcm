// 结构拒绝仅保留坐标和固定错误码，不保存原表头、公式或任何缓存值。
package perfile

import (
	"encoding/xml"
	"strconv"
)

// badCell 不参与发单，只供受控预检生成可下载的问题清单。
type badCell struct {
	row   int   // 实际行号，表头为 1
	issue Issue // 固定字典问题
}

// Error 日志和普通错误通道不得携带原件、位置或敏感值。
func (b badCell) Error() string { return ErrFormat.Error() }

// Unwrap 保留原格式拒绝类别。
func (b badCell) Unwrap() error { return ErrFormat }

// Report 从模板同一受控字典生成单条问题清单。
func (b badCell) Report() []byte {
	sheet := Sheet{Name: "问题清单", Rows: [][]string{{"行", "列", "原因", "改法"}}}
	if b.row < 1 || b.row > MaxRows+1 || !sheet.addIssues(Row{Line: b.row, Issues: []Issue{b.issue}}, MaxCols) {
		return nil
	}
	body, err := Workbook([]Sheet{sheet})
	if err != nil {
		return nil
	}
	return body
}

// badHeader 缺列或多列时只标出首个偏离模板的位置，不复述列名。
func badHeader(actual, expected []string) error {
	i := 0
	for i < min(len(actual), len(expected)) && actual[i] == expected[i] {
		i++
	}
	return badCell{row: 1, issue: Issue{Column: i + 1, Code: "HEADER"}}
}

// xmlCell 仅在工作表真实数据区按物理行号记录当前单元格。
type xmlCell struct {
	worksheet, data bool // XML 的根和数据区
	row, col        int  // 至今的真实行数与本单元格位置
}

// coordinate 只保留一个标准 r 属性，重复或异常坐标不提供纠错位置。
func coordinate(v xml.StartElement) string {
	ref := ""
	for _, a := range v.Attr {
		if a.Name.Local == "r" {
			if ref != "" {
				return ""
			}
			ref = a.Value
		}
	}
	return ref
}

// track 只处理结构与坐标，不取公式内容、文件名或单元格原文。
func (p *xmlCell) track(v xml.StartElement, depth int) {
	switch depth {
	case 1:
		p.worksheet = v.Name.Local == "worksheet"
	case 2:
		p.data = p.worksheet && v.Name.Local == "sheetData"
	case 3:
		p.col = 0
		p.row++
		if v.Name.Local != "row" || coordinate(v) != strconv.Itoa(p.row) || p.row > MaxRows+1 {
			p.data = false
		}
	case 4:
		// 不接受引用到上一行的坐标，缺坐标时继续拒绝文件。
		p.col = 0
		if p.data && v.Name.Local == "c" {
			p.col = column(coordinate(v), p.row)
		}
	}
}

// refused 只有确实嵌在单元格里的公式可定位，其他非法节点继续统一拒绝。
func (p xmlCell) refused(v xml.Token, depth int) error {
	f, ok := v.(xml.StartElement)
	if ok && depth == 5 && f.Name.Local == "f" && p.data && p.col > 0 {
		return badCell{row: p.row, issue: Issue{Column: p.col, Code: "FORMULA"}}
	}
	return ErrFormat
}
