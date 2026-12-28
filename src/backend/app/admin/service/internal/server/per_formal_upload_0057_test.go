// 文件上下界及公式、宏、嵌套、加密、外链必须在 HTTP 上传入口拒绝且不产生开户。
package server_test

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0057FormalUploadRejects 上下界与危险工作簿均从 HTTP 上传拒绝，不写入业务档案。
func TestPER0057FormalUploadRejects(t *testing.T) {
	// 规则发布正式入口尚由 756044-cfg 建设，本用例只暂用现有双签内部命令准备模板；上传与预检均走 HTTP。
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireFile57(t, x)
	raw, err := perfile.Workbook(sheet)
	require.NoError(t, err)
	before := counts57(t, x)
	// 文件大小上下界与展开、行、列上界分别经 HTTP 声明或预检拒绝。
	rangeCases57(t, x, raw)
	require.Equal(t, before, counts57(t, x))
	// 公式、宏、嵌入包、加密和外链均无法进入业务办理。
	structCases57(t, x, raw)
	require.Equal(t, before, counts57(t, x))
}

// rangeCases57 逐项提交越界文件，验证请求被拒且无开户副作用。
func rangeCases57(t *testing.T, x *formal0037, raw []byte) {
	t.Helper()
	// 空文件低于下界，超过 20 MiB 高于单文件上界。
	empty := object{"objectId": "a", "requestId": rand.Text(), "templateKey": "rule-ENTRY", "size": "0", "digest": fmt.Sprintf("%x", sha256.Sum256(nil))}
	x.reader.call(t, intakePath57+"begin", empty, 400)
	large := object{"objectId": "a", "requestId": rand.Text(), "templateKey": "rule-ENTRY", "size": fmt.Sprint(perfile.MaxFile + 1), "digest": strings.Repeat("a", 64)}
	x.reader.call(t, intakePath57+"begin", large, 400)
	// 解压超过 100 MiB、行超过 10000、列超过 100 均在预检被拒。
	expanded := strings.Repeat(" ", perfile.MaxExpanded+1024)
	rejectRaw57(t, x, expand57(t, raw, expanded), "expanded")
	rows := make([][]string, 0, perfile.MaxRows+2)
	rows = append(rows, []string{"人工列"})
	for range perfile.MaxRows + 1 {
		rows = append(rows, []string{"x"})
	}
	rowRaw, err := perfile.Workbook([]perfile.Sheet{{Name: string(perfile.HireLayout), Rows: rows}})
	require.NoError(t, err)
	rejectRaw57(t, x, rowRaw, "rows")
	// 100 列本身可被结构解析，但因不是已签认表头而返回受控报告；101 列在解包阶段拒绝。
	status, out := previewRaw57(t, x, wide57(t, raw, perfile.MaxCols))
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "FAILED", out["state"])
	rejectRaw57(t, x, wide57(t, raw, perfile.MaxCols+1), "cols")
}

// structCases57 从合法模板制造公式、宏、嵌入包、加密和外链样本。
func structCases57(t *testing.T, x *formal0037, raw []byte) {
	t.Helper()
	formula := formula57(t, raw)
	status, out := previewRaw57(t, x, formula)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "FAILED", out["state"])
	require.NotEmpty(t, out["content"])
	// 其余非法包在解包阶段统一拒绝，不泄露原件。
	for name, data := range map[string][]byte{
		"macro":     mutateZip57(t, raw, map[string][]byte{"xl/vbaProject.bin": []byte("macro")}),
		"nested":    mutateZip57(t, raw, map[string][]byte{"xl/embeddings/a.zip": []byte("PK\x03\x04")}),
		"nestedZip": mutateZip57(t, raw, map[string][]byte{"xl/sharedStrings.xml": []byte("PK\x03\x04")}),
		"encrypted": encrypted57(t, raw),
		"external":  mutateZip57(t, raw, map[string][]byte{"xl/_rels/workbook.xml.rels": externalRels57(t, raw)}),
	} {
		rejectRaw57(t, x, data, name)
	}
}

// rejectRaw57 断言预检以错误码拒绝，不进入受理。
func rejectRaw57(t *testing.T, x *formal0037, raw []byte, name string) {
	t.Helper()
	status, out := previewRaw57(t, x, raw)
	require.Equal(t, http.StatusBadRequest, status, name)
	require.NotEqual(t, "CHECKED", out["state"], name)
}

// previewRaw57 走正式 HTTP 上传并按原始状态码返回预检结果。
func previewRaw57(t *testing.T, x *formal0037, raw []byte) (int, object) {
	t.Helper()
	q := uploadRaw57(t, x, raw)
	body, err := json.Marshal(q)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+intakePath57+"preview", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+x.reader.token)
	out := httptest.NewRecorder()
	x.reader.http.ServeHTTP(out, req)
	var got object
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &got))
	return out.Code, got
}

// uploadRaw57 按正式分块协议上传任意字节，重复块与重放保持幂等。
func uploadRaw57(t *testing.T, x *formal0037, raw []byte) object {
	t.Helper()
	q := object{"objectId": "a", "requestId": rand.Text(), "templateKey": "rule-ENTRY", "size": fmt.Sprint(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
	first := x.reader.call(t, intakePath57+"begin", q, 200)
	require.Equal(t, first, x.reader.call(t, intakePath57+"begin", q, 200))
	for ordinal, offset := 1, 0; offset < len(raw); ordinal, offset = ordinal+1, offset+perstore.ChunkSize {
		end := min(offset+perstore.ChunkSize, len(raw))
		part := raw[offset:end]
		body := object{"objectId": "a", "requestId": q["requestId"], "ordinal": ordinal, "digest": fmt.Sprintf("%x", sha256.Sum256(part)), "content": base64.StdEncoding.EncodeToString(part)}
		x.reader.call(t, intakePath57+"part", body, 200)
		x.reader.call(t, intakePath57+"part", body, 200)
	}
	return object{"objectId": "a", "requestId": q["requestId"]}
}

// expand57 把 100 MiB 以上空白压缩进样式元数据，仍保持合法 zip 容器。
func expand57(t *testing.T, raw []byte, padding string) []byte {
	t.Helper()
	parts := splitZip57(t, raw)
	parts["docProps/app.xml"] = []byte("<x>" + padding + "</x>")
	return joinZip57(t, parts)
}

// wide57 生成 101 列工作表，验证列数上界先于模板校验拒绝。
func wide57(t *testing.T, raw []byte, cols int) []byte {
	t.Helper()
	parts := splitZip57(t, raw)
	var b strings.Builder
	// 首行写满指定列数，第二行副本用于通过最小行数检查。
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1">`)
	for i := 1; i <= cols; i++ {
		ref := columnName57(i) + "1"
		fmt.Fprintf(&b, `<c r="%s" t="inlineStr"><is><t>%d</t></is></c>`, ref, i)
	}
	b.WriteString(`</row><row r="2">`)
	// 数据行保持与首行同宽，避免先撞宽度校验。
	for i := 1; i <= cols; i++ {
		ref := columnName57(i) + "2"
		fmt.Fprintf(&b, `<c r="%s" t="inlineStr"><is><t>x</t></is></c>`, ref)
	}
	b.WriteString(`</row></sheetData></worksheet>`)
	parts["xl/worksheets/sheet1.xml"] = []byte(b.String())
	return joinZip57(t, parts)
}

// columnName57 生成一基列字母，最多到工作簿列上界附近。
func columnName57(col int) string {
	name := ""
	for col > 0 {
		col--
		name = string(rune('A'+col%26)) + name
		col /= 26
	}
	return name
}

// formula57 只在真实模板的登记号单元格写入公式节点。
func formula57(t *testing.T, raw []byte) []byte {
	t.Helper()
	parts := splitZip57(t, raw)
	xml := parts["xl/worksheets/sheet1.xml"]
	start := bytes.Index(xml, []byte(`<c r="A2"`))
	require.GreaterOrEqual(t, start, 0)
	stop := bytes.Index(xml[start:], []byte("</c>"))
	require.Greater(t, stop, 0)
	out := append([]byte(nil), xml[:start]...)
	out = append(out, []byte(`<c r="A2"><f>1</f><v>1</v>`)...)
	out = append(out, xml[start+stop:]...)
	parts["xl/worksheets/sheet1.xml"] = out
	return joinZip57(t, parts)
}

// externalRels57 在关系表追加外链目标，保留合法包内条目路径。
func externalRels57(t *testing.T, raw []byte) []byte {
	t.Helper()
	parts := splitZip57(t, raw)
	rels := string(parts["xl/_rels/workbook.xml.rels"])
	const link = `<Relationship Id="rId99" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/externalLink" Target="https://example.invalid/book.xlsx" TargetMode="External"/>`
	rels = strings.Replace(rels, "</Relationships>", link+"</Relationships>", 1)
	return []byte(rels)
}

// encrypted57 同时修改本地文件头和中央目录加密标记。
func encrypted57(t *testing.T, raw []byte) []byte {
	t.Helper()
	out := append([]byte(nil), raw...)
	out[6] |= 1
	start := bytes.Index(out, []byte("PK\x01\x02"))
	require.GreaterOrEqual(t, start, 0)
	binary.LittleEndian.PutUint16(out[start+8:], 1)
	return out
}

// mutateZip57 在真实模板包基础上追加或替换受检条目。
func mutateZip57(t *testing.T, raw []byte, changes map[string][]byte) []byte {
	t.Helper()
	parts := splitZip57(t, raw)
	maps.Copy(parts, changes)
	return joinZip57(t, parts)
}

// splitZip57 读取模板全部条目用于受控改造。
func splitZip57(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	out := map[string][]byte{}
	for _, f := range z.File {
		rc, err := f.Open()
		require.NoError(t, err)
		var buf bytes.Buffer
		_, err = buf.ReadFrom(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		out[f.Name] = buf.Bytes()
	}
	return out
}

// joinZip57 输出新的 zip 包，条目按固定顺序写入。
func joinZip57(t *testing.T, parts map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := make([]string, 0, len(parts))
	// 条目名固定排序，保证同一内容生成稳定摘要。
	for name := range parts {
		names = append(names, name)
	}
	sortStrings57(names)
	for _, name := range names {
		f, err := w.Create(name)
		require.NoError(t, err)
		// 每个条目只写一次，不重复归档。
		_, err = f.Write(parts[name])
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// sortStrings57 稳定排序包内条目名。
func sortStrings57(rows []string) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rows[j] < rows[j-1]; j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}

// openCounts57 业务档案与开户记录只读计数，用于断言拒绝后无副作用。
type openCounts57 struct {
	users, access, persons, jobs, cases, dockets int
}

// counts57 查询当前测试企业的开户及业务事实数量。
func counts57(t *testing.T, x *formal0037) openCounts57 {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	return openCounts57{
		users:   db.User.Query().CountX(ctx),
		access:  db.HcmPerEntryAccess.Query().CountX(ctx),
		persons: db.HcmPerPerson.Query().CountX(ctx),
		jobs:    db.HcmPerEmployment.Query().CountX(ctx),
		cases:   db.HcmCase.Query().CountX(ctx),
		dockets: db.HcmPerDocket.Query().CountX(ctx),
	}
}
