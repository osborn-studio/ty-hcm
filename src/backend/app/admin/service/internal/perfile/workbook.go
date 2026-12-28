// 按开放工作簿约定写出文本单元格，不执行用户输入。
package perfile

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Sheet 以首行为标题，Numbers 标记原本属于数值类型的坐标。
type Sheet struct {
	Name    string
	Rows    [][]string
	Numbers map[string]bool
}

// 工作簿只引用包内的关系和工作表。
const (
	sheetNS    = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relNS      = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageNS  = "http://schemas.openxmlformats.org/package/2006/"
	mimePrefix = "application/vnd.openxmlformats-officedocument.spreadsheetml."
)

// Workbook 先验证各表及行数，再输出标准的五类包内文件。
func Workbook(tables []Sheet) ([]byte, error) {
	if len(tables) == 0 || len(tables) > 99 {
		return nil, ErrFormat
	}
	parts := map[string][]byte{}
	if !bookParts(parts, tables) {
		return nil, ErrFormat
	}
	return writeParts(parts)
}

// writeParts 归档前后分别校验体积。
func writeParts(parts map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	total := 0
	// 重发同一登记册时，文件顺序也必须稳定。
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		body := parts[name]
		total += len(body)
		if total > MaxExpanded {
			return nil, ErrFormat
		}
		// 每个部件只写入一次。
		if err := writePart(w, name, body); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil || buf.Len() > MaxFile {
		return nil, ErrFormat
	}
	return buf.Bytes(), nil
}

// writePart 输出一件已核对大小的包内对象。
func writePart(w *zip.Writer, name string, body []byte) error {
	dst, err := w.Create(name)
	if err != nil {
		return err
	}
	_, err = dst.Write(body)
	return err
}

// bookParts 序号和关系表一一对应，名称以 XML 属性转义。
func bookParts(parts map[string][]byte, tables []Sheet) bool {
	types := `<Types xmlns="` + packageNS + `content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="` + mimePrefix + `sheet.main+xml"/>`
	rel := `<Relationships xmlns="` + packageNS + `relationships">`
	book := `<workbook xmlns="` + sheetNS + `" xmlns:r="` + relNS + `"><sheets>`
	parts[required[1]] = []byte(rel + relation(1, "officeDocument", "xl/workbook.xml") + "</Relationships>")
	seen := map[string]bool{}
	for i, s := range tables {
		target := fmt.Sprintf("worksheets/sheet%d.xml", i+1)
		// 工作表路径由序号生成。
		if seen[strings.ToLower(s.Name)] || !s.write(parts, "xl/"+target) {
			return false
		}
		seen[strings.ToLower(s.Name)] = true
		book += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escaped(s.Name), i+1, i+1)
		types += `<Override PartName="/xl/` + target + `" ContentType="` + mimePrefix + `worksheet+xml"/>`
		rel += relation(i+1, "worksheet", target)
	}
	parts[required[0]], parts[required[2]] = []byte(types+"</Types>"), []byte(book+"</sheets></workbook>")
	parts[required[3]] = []byte(rel + "</Relationships>")
	return true
}

// relation 固定合法关系类型。
func relation(index int, kind, target string) string {
	return fmt.Sprintf(`<Relationship Id="rId%d" Type="%s/%s" Target="%s"/>`, index, relNS, kind, target)
}

// escaped 仅写入内存缓冲，防止属性和正文逸出。
func escaped(s string) string {
	var b bytes.Buffer
	if xml.EscapeText(&b, []byte(s)) != nil {
		return ""
	}
	return b.String()
}

// position 以一为首行与首列，最大支持 CV。
func position(col, row int) string {
	prefix := ""
	if col > 26 {
		prefix = string(rune('A' + (col-1)/26 - 1))
	}
	return prefix + string(rune('A'+(col-1)%26)) + strconv.Itoa(row)
}

// write 主动保留前导零、空格和空字段。
func (s Sheet) write(parts map[string][]byte, name string) bool {
	if len(s.Rows) == 0 || strings.TrimSpace(s.Name) == "" || utf8.RuneCountInString(s.Name) > 31 || strings.ContainsAny(s.Name, "[]:*?/\\") {
		return false
	}
	var b bytes.Buffer
	b.WriteString(`<worksheet xmlns="` + sheetNS + `"><sheetData>`)
	for i, row := range s.Rows {
		if len(row) == 0 || len(row) > MaxCols || i >= 1048576 {
			// 逐行核实输出宽度。
			return false
		}
		if !writeLine(&b, i+1, row) {
			return false
		}
	}
	b.WriteString("</sheetData></worksheet>")
	parts[name] = b.Bytes()
	return true
}

// writeLine 文本按显式字符类型输出。
func writeLine(b *bytes.Buffer, n int, row []string) bool {
	fmt.Fprintf(b, `<row r="%d">`, n)
	for j, v := range row {
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > 32767 {
			return false
		}
		fmt.Fprintf(b, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, position(j+1, n), escaped(v))
	}
	b.WriteString("</row>")
	return b.Len() <= MaxExpanded
}
