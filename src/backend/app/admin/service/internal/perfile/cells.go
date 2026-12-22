// 逐个单元格确认实际编号、行数与文本范围。
package perfile

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

// parse 限定工作表主结构，只按物理行位置恢复稀疏列。
func (s *Sheet) parse(data []byte, shared []string, left int) bool {
	d := xml.NewDecoder(bytes.NewReader(data))
	state := sheetState{decoder: d, shared: shared, left: left}
	for {
		tok, err := d.Token()
		if err != nil {
			return err == io.EOF && state.found && len(s.Rows) > 0
		}
		if !state.consume(tok, s) {
			return false
		}
	}
}

// sheetState 记录工作表根深度及唯一数据区。
type sheetState struct {
	decoder     *xml.Decoder
	shared      []string
	depth, left int
	found       bool
}

// consume 只解析根下的唯一数据区，不采纳其他位置的行。
func (st *sheetState) consume(tok xml.Token, s *Sheet) bool {
	switch tag := tok.(type) {
	case xml.StartElement:
		st.depth++
		if st.depth == 1 && tag.Name.Local != "worksheet" {
			return false
		}
		if tag.Name.Local == "sheetData" {
			// 仅允许一处数据区。
			if st.depth != 2 || st.found || !s.readData(st.decoder, st.shared, st.left) {
				return false
			}
			st.found = true
			st.depth--
		}
	case xml.EndElement:
		st.depth--
	}
	return true
}

// readData 模板行号从一开始，空格必须由空单元格明确表达。
func (s *Sheet) readData(d *xml.Decoder, shared []string, left int) bool {
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		switch tag := tok.(type) {
		case xml.EndElement:
			// 先检查行数再读取行内容。
			return true
		case xml.StartElement:
			if tag.Name.Local != "row" || len(s.Rows) > left || !s.readRow(d, tag, shared) {
				return false
			}
		}
	}
}

// readRow 每次至多暂存一行，按标题宽度补齐省略的尾部空白。
func (s *Sheet) readRow(d *xml.Decoder, tag xml.StartElement, shared []string) bool {
	n := len(s.Rows) + 1
	for _, a := range tag.Attr {
		if a.Name.Local == "r" && a.Value != strconv.Itoa(n) {
			return false
		}
	}
	return s.readCells(d, shared)
}

// readCells 仅接收带合法列引用的单元格。
func (s *Sheet) readCells(d *xml.Decoder, shared []string) bool {
	var row []string
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		switch c := tok.(type) {
		// 单元格按物理引用恢复。
		case xml.EndElement:
			return s.appendRow(row)
		case xml.StartElement:
			row = s.nextCell(d, c, row, shared)
			if row == nil {
				return false
			}
		}
	}
}

// nextCell 拒绝越界、重复及倒序输入。
func (s *Sheet) nextCell(d *xml.Decoder, tag xml.StartElement, row, shared []string) []string {
	var c cellXML
	if tag.Name.Local != "c" || d.DecodeElement(&c, &tag) != nil {
		return nil
	}
	n := len(s.Rows) + 1
	col := column(c.Ref, n)
	if col <= len(row) {
		return nil
	}
	return s.addCell(c, col, row, shared)
}

// column 严格比对原始坐标。
func column(ref string, n int) int {
	if len(ref) > 10 {
		return 0
	}
	col := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		// 逆向比对标准坐标。
		col = 26*col + int(r-'A') + 1
	}
	if col == 0 || col > MaxCols || position(col, n) != ref {
		return 0
	}
	return col
}

// addCell 稀疏单元格保留其原始类型。
func (s *Sheet) addCell(c cellXML, col int, row, shared []string) []string {
	text, number, ok := c.value(shared)
	if !ok || len(text) > 32767 || strings.ContainsAny(text, "\x00\ufeff") {
		return nil
	}
	if number {
		if len(s.Rows) == 0 {
			return nil
		}
		// 首行标题不得是数值。
		if s.Numbers == nil {
			s.Numbers = map[string]bool{}
		}
		s.Numbers[c.Ref] = true
	}
	for len(row) < col-1 {
		row = append(row, "")
	}
	return append(row, text)
}

// appendRow 标题以外的内容不能悄悄丢弃。
func (s *Sheet) appendRow(row []string) bool {
	if len(row) == 0 {
		return false
	}
	if len(s.Rows) == 0 {
		if _, err := ColumnIndex(row, nil); err != nil {
			return false
		}
	} else {
		// 行宽以首行定义为准。
		if len(row) > len(s.Rows[0]) {
			return false
		}
		for len(row) < len(s.Rows[0]) {
			row = append(row, "")
		}
	}
	s.Rows = append(s.Rows, row)
	return true
}
