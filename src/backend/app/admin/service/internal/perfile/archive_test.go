// 检查受控容器的内容及来源类型。
package perfile

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"testing"
)

// packTest 构造可替换任意内容的实际压缩包。
func packTest(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		// 按真实内容写入归档条目。
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestPERImportCheckArchive 严格限定内部路径和内容。
func TestPERImportCheckArchive(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte("x"), packTest(t, map[string][]byte{"../x": nil})} {
		if _, err := Unpack(raw); err == nil {
			t.Fatal("伪文件")
		}
	}
	entries := map[string][]byte{"[Content_Types].xml": []byte("<Types/>"), "_rels/.rels": []byte("<Relationships/>"), "xl/workbook.xml": []byte("<workbook/>"), "xl/_rels/workbook.xml.rels": []byte("<Relationships/>"), "xl/worksheets/sheet1.xml": []byte("<worksheet/>")}
	raw := packTest(t, entries)
	if _, err := Unpack(raw); err != nil {
		t.Fatal(err)
	}
	// 同时改本地文件头和中央目录加密位。
	raw[6] |= 1
	start := bytes.Index(raw, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint16(raw[start+8:], 1)
	if _, err := Unpack(raw); err == nil {
		t.Fatal("加密")
	}
	checkUnsafe(t, entries)
}

// checkUnsafe 文件名和 XML 属性均不可信。
func checkUnsafe(t *testing.T, entries map[string][]byte) {
	for name, data := range map[string]string{"../evil": "x", "xl/vbaProject.bin": "x", "xl/sharedStrings.xml": "PK\x03\x04", "xl/embeddings/a.zip": "x", "xl/styles.xml": "<a TargetMode='External'/>", "xl/theme/theme1.xml": "<a ContentType='application/macroEnabled'/>", "xl/externalLinks/a.xml": "<a/>"} {
		entries[name] = []byte(data)
		if _, err := Unpack(packTest(t, entries)); err == nil {
			t.Fatal("非法内容", name)
		}
		delete(entries, name)
	}
}
