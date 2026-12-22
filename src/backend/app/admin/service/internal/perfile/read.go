// 按工作簿声明的关系定位工作表和共享字符串。
package perfile

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

// 工作簿名称与内部文件通过关系编号连接。
type sheetRef struct {
	Name  string `xml:"name,attr"`
	ID    string `xml:"id,attr"`
	State string `xml:"state,attr"`
}
type bookXML struct {
	XMLName xml.Name   `xml:"workbook"`
	Tabs    []sheetRef `xml:"sheets>sheet"`
}

// 工作表不假定按文件名排序。
type relXML struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
}
type linksXML struct {
	XMLName xml.Name `xml:"Relationships"`
	Refs    []relXML `xml:"Relationship"`
}

// ReadWorkbook 所有表共用一个批次行数限制。
func ReadWorkbook(data []byte) ([]Sheet, error) {
	parts, err := Unpack(data)
	if err != nil {
		return nil, err
	}
	var book bookXML
	links, ok := bookLinks(parts)
	if !ok || xml.Unmarshal(parts[required[2]], &book) != nil || len(book.Tabs) == 0 || len(book.Tabs) != len(links) {
		// 先验证关系再使用字符串索引。
		return nil, ErrFormat
	}
	shared, err := readShared(parts["xl/sharedStrings.xml"])
	if err != nil {
		return nil, err
	}
	return readTabs(book.Tabs, links, shared, parts)
}

// bookLinks 主文档和工作表必须来自本包，不采信文件名猜测的顺序。
func bookLinks(parts map[string][]byte) (map[string]string, bool) {
	var root, children linksXML
	if xml.Unmarshal(parts[required[1]], &root) != nil || xml.Unmarshal(parts[required[3]], &children) != nil {
		return nil, false
	}
	if !validRoot(root) {
		return nil, false
	}
	return worksheetLinks(parts, children)
}

// validRoot 只允许唯一的主工作簿引用。
func validRoot(root linksXML) bool {
	main := 0
	for _, l := range root.Refs {
		if l.Type == relNS+"/officeDocument" && strings.TrimPrefix(l.Target, "/") == "xl/workbook.xml" {
			main++
		}
	}
	return main == 1
}

// worksheetLinks 包内真实工作表数量必须匹配。
func worksheetLinks(parts map[string][]byte, children linksXML) (map[string]string, bool) {
	out := map[string]string{}
	for _, r := range children.Refs {
		if r.Type != relNS+"/worksheet" {
			continue
		}
		path := "xl/" + strings.TrimPrefix(r.Target, "/xl/")
		if r.ID == "" || out[r.ID] != "" || !strings.HasPrefix(path, "xl/worksheets/") || parts[path] == nil {
			// 同一引用不得覆盖多个目标。
			return nil, false
		}
		out[r.ID] = path
	}
	count := 0
	for name := range parts {
		if strings.HasPrefix(name, "xl/worksheets/") {
			count++
		}
	}
	return out, count == len(out) && bytes.Contains(parts[required[0]], []byte(mimePrefix+"sheet.main+xml"))
}

// readTabs 重复和隐藏表一律退回来源核实。
func readTabs(tabs []sheetRef, links map[string]string, shared []string, parts map[string][]byte) ([]Sheet, error) {
	used, names := map[string]bool{}, map[string]bool{}
	var out []Sheet
	left := MaxRows
	for _, tab := range tabs {
		key := strings.ToLower(tab.Name)
		path := links[tab.ID]
		if key == "" || names[key] || path == "" || used[path] || tab.State != "" && tab.State != "visible" {
			// 名称忽略大小写后仍须唯一。
			return nil, ErrFormat
		}
		used[path], names[key] = true, true
		s := Sheet{Name: tab.Name}
		if !s.parse(parts[path], shared, left) {
			return nil, ErrFormat
		}
		left -= len(s.Rows) - 1
		out = append(out, s)
	}
	return out, nil
}

// 字符串既可以是直接文本也可以分成多个富文本段。
type richText struct {
	Direct string   `xml:"t"`
	Runs   []string `xml:"r>t"`
}

// value 拼接单元格的原始文本。
func (v richText) value() string { return v.Direct + strings.Join(v.Runs, "") }

// readShared 仅在出现共享字符串时读取，限制共享表的项数。
func readShared(data []byte) ([]string, error) {
	if data == nil {
		return nil, nil
	}
	return stringsFrom(xml.NewDecoder(bytes.NewReader(data)))
}

// stringsFrom 逐个读取字符串，禁止越过最大可引用位置。
func stringsFrom(d *xml.Decoder) ([]string, error) {
	var out []string
	for {
		tok, err := d.Token()
		if err != nil {
			return endShared(out, err)
		}
		start, ok := tok.(xml.StartElement)
		// 其他标签不占字符串索引。
		if !ok || start.Name.Local != "si" {
			continue
		}
		var v richText
		if len(out) >= (MaxRows+99)*MaxCols || d.DecodeElement(&v, &start) != nil {
			return nil, ErrFormat
		}
		out = append(out, v.value())
	}
}

// endShared 非完整文档不能沿用已解析的部分。
func endShared(out []string, err error) ([]string, error) {
	if err == io.EOF {
		return out, nil
	}
	return nil, ErrFormat
}

// 单元格按 XML 类型解析，禁止重新推断文本编号。
type cellXML struct {
	Ref   string    `xml:"r,attr"`
	Type  string    `xml:"t,attr"`
	Value string    `xml:"v"`
	Text  *richText `xml:"is"`
}

// value 非文本单元格保留原始类型交给字段规则。
func (c cellXML) value(shared []string) (string, bool, bool) {
	switch c.Type {
	case "s":
		n, err := strconv.Atoi(c.Value)
		if err == nil && n >= 0 && n < len(shared) && c.Text == nil {
			return shared[n], false, true
		}
	case "inlineStr":
		// 保留内联文本的原始字符。
		if c.Text != nil && c.Value == "" {
			return c.Text.value(), false, true
		}
	case "", "n":
		return c.Value, c.Value != "", c.Text == nil
	}
	return "", false, false
}
