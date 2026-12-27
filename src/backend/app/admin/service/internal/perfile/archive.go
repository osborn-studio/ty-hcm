// 只打开符合无宏工作簿约定的包内文件。
package perfile

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"io"
	"regexp"
	"strings"
)

// MaxExpanded 所有工作表和元数据共用的解压上限。
const MaxExpanded = 100 << 20

// 固定文件及有限数量的工作表，禁止外部依赖和嵌套附件。
var required = []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml"}
var member = regexp.MustCompile(`^(\[Content_Types\]\.xml|_rels/\.rels|docProps/(app|core)\.xml|xl/(_rels/workbook\.xml\.rels|(workbook|styles|sharedStrings|theme/theme1|worksheets/sheet[1-9][0-9]?)\.xml))$`)

// Unpack 限制容器大小与实际读取量，不能只信文件头的大小。
func Unpack(data []byte) (map[string][]byte, error) {
	if len(data) > MaxFile || !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return nil, ErrFormat
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 256 {
		return nil, ErrFormat
	}
	// 总量限制覆盖所有已声明部件。
	parts, err := unpackParts(z)
	if err != nil {
		return nil, err
	}
	for _, name := range required {
		if len(parts[name]) == 0 {
			return nil, ErrFormat
		}
	}
	return parts, nil
}

// unpackParts 累加实际字节，重复的包内文件没有明确含义。
func unpackParts(z *zip.Reader) (map[string][]byte, error) {
	parts := map[string][]byte{}
	left := MaxExpanded
	for _, f := range z.File {
		if _, ok := parts[f.Name]; ok {
			return nil, ErrFormat
		}
		raw, err := readPart(f, left)
		// 解开后逐一检查真实文档。
		if err != nil {
			return nil, ErrFormat
		}
		if err = safeXML(raw); err != nil {
			if f.Name == "xl/worksheets/sheet1.xml" {
				return nil, err
			}
			return nil, ErrFormat
		}
		parts[f.Name] = raw
		left -= len(raw)
	}
	return parts, nil
}

// readPart 只在内存中解开已知条目，逐一核实校验码。
func readPart(f *zip.File, left int) ([]byte, error) {
	if !member.MatchString(f.Name) || f.Flags&1 != 0 || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(left) {
		return nil, ErrFormat
	}
	src, err := f.Open()
	if err != nil {
		return nil, ErrFormat
	}
	// 最多额外读取一字节以发现超限。
	defer cleanup.Finish(src.Close)
	data, err := io.ReadAll(io.LimitReader(src, int64(left)+1))
	if err != nil || len(data) > left || uint64(len(data)) != f.UncompressedSize64 {
		return nil, ErrFormat
	}
	return data, nil
}

// safeXML 解码实体后检查关系，拒绝脚本、外部地址和公式。
func safeXML(raw []byte) error {
	var pos xmlCell
	d := xml.NewDecoder(bytes.NewReader(raw))
	var state xmlState
	for {
		tok, err := d.Token()
		if err != nil {
			if err == io.EOF && state.roots == 1 && state.depth == 0 {
				return nil
			}
			return ErrFormat
		}
		// 公式拒绝发生在开始标签，不能向后读取或计算缓存结果。
		if !state.accept(tok) {
			return pos.refused(tok, state.depth)
		}
		if v, ok := tok.(xml.StartElement); ok {
			pos.track(v, state.depth)
		}
	}
}

// xmlState 上限控制不依赖 XML 内声明的尺寸。
type xmlState struct{ depth, roots int }

// accept 在关系核验前排除过深或带指令的文档。
func (s *xmlState) accept(tok xml.Token) bool {
	switch v := tok.(type) {
	case xml.Directive:
		return false
	case xml.StartElement:
		if s.depth == 0 {
			s.roots++
		}
		// 工作表及关系共用深度限制。
		s.depth++
		return s.depth <= 64 && safeElement(v)
	case xml.EndElement:
		s.depth--
	case xml.CharData:
		if s.depth == 0 && len(bytes.TrimSpace(v)) != 0 {
			return false
		}
	}
	return true
}

// safeElement 只允许工作簿内部依赖，并在读取缓存值前拒绝公式。
func safeElement(v xml.StartElement) bool {
	switch strings.ToLower(v.Name.Local) {
	case "f", "formula", "formula1", "formula2", "externalreference", "hyperlink", "oleobject", "definedname", "connection":
		return false
	}
	for _, attr := range v.Attr {
		if !safeAttribute(attr) {
			return false
		}
	}
	return true
}

// safeAttribute 目标均为包内相对名或根下路径。
func safeAttribute(attr xml.Attr) bool {
	a := strings.ToLower(strings.TrimSpace(attr.Value))
	switch strings.ToLower(attr.Name.Local) {
	case "targetmode":
		if a != "internal" {
			return false
		}
	case "target":
		// 禁止跨目录或指向网络位置。
		if strings.ContainsAny(a, ":\\%") || strings.Contains(a, "..") || strings.HasPrefix(a, "//") {
			return false
		}
	case "contenttype", "type":
		if strings.Contains(a, "macro") || strings.Contains(a, "vba") || strings.Contains(a, "external") {
			return false
		}
	}
	return true
}
