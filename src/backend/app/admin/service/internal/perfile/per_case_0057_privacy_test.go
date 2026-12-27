// 用有真实列错误的合成文件验证问题清单，不依赖压缩后字节串的偶然分布。
package perfile

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

// TestPER0057SensitiveReport 完整经过读表、逐列预检和问题工作簿生成。
func TestPER0057SensitiveReport(t *testing.T) {
	row := openingExample()
	row[1], row[3], row[11], row[13] = "188000000000012345", "123456789e8", "87654321.789", "00009999000088880000"
	sheet := Sheet{Name: string(OpeningLayout), Rows: [][]string{openingColumns, row}}
	rows, e := OpeningLayout.Check(importBook(t, sheet))
	if e != nil || len(rows) != 1 || len(rows[0].Issues) != 4 {
		t.Fatal("受限字段没有全部命中", e)
	}
	// 连修正提示也故意夹带全部原文，拒绝信任调用方的自由文本。
	blocked := []string{row[1], row[3], row[11], row[13]}
	for i := range rows[0].Issues {
		rows[0].Issues[i].Fix = strings.Join(blocked, " ")
	}
	raw, e := OpeningLayout.Report(rows)
	if e != nil {
		t.Fatal("未生成受控清单", e)
	}
	checkReportLocations(t, raw)
	checkReportArchive(t, raw, blocked)
}

// checkReportLocations 四项必须各有一条准确定位的错误，不能以空报告伪装安全。
func checkReportLocations(t *testing.T, raw []byte) {
	t.Helper()
	book, e := ReadWorkbook(raw)
	if e != nil || len(book) != 1 || len(book[0].Rows) != 5 {
		t.Fatal("报告未完整回读", e)
	}
	want := map[string]bool{"2": true, "4": true, "12": true, "14": true}
	for _, r := range book[0].Rows[1:] {
		if len(r) != 4 || r[0] != "2" || !want[r[1]] || r[2] == "" || r[3] == "" {
			t.Fatal("位置、原因或改法错误")
		}
		delete(want, r[1])
	}
}

// checkReportArchive 检查每个解压条目及其路径，包含共享字符串、元数据和不在可见单元格中的副本。
func checkReportArchive(t *testing.T, raw []byte, blocked []string) {
	t.Helper()
	book, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	for _, part := range book.File {
		data := reportEntry(t, part)
		// 不在测试错误中回显受限正文。
		for i, text := range blocked {
			if strings.Contains(part.Name, text) || bytes.Contains(data, []byte(text)) {
				t.Errorf("报告残留受限字段 %d", i)
			}
		}
	}
}

// reportEntry 只解开本测试刚生成的合成问题清单条目。
func reportEntry(t *testing.T, part *zip.File) []byte {
	t.Helper()
	r, e := part.Open()
	if e != nil {
		t.Fatal(e)
	}
	data, err := io.ReadAll(r)
	if closeErr := r.Close(); err != nil || closeErr != nil {
		t.Fatal("报告解包失败")
	}
	return data
}
