// 通过普通限额内的文件分块核验原请求与重启恢复。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
	"time"
)

// importBody 文件原始摘要由服务器再次计算。
func importBody(raw []byte, format string) object {
	return object{"objectId": "a", "tab": "人员", "format": format, "version": perfile.Version, "mode": "CREATE", "source": "staff",
		"first": "2026-01-01", "last": "2026-12-31", "requestId": rand.Text(), "digest": fmt.Sprintf("%x", sha256.Sum256(raw)),
		"part": 1, "parts": 1, "content": base64.StdEncoding.EncodeToString(raw)}
}

// importResult 只沿用原请求号回查。
func importResult(t *testing.T, f *fixture, q object) object {
	t.Helper()
	for start := time.Now(); time.Since(start) < 20*time.Second; {
		out := f.call(t, importPath+"progress", q, 200)
		if out["state"] != "RECEIVED" && out["state"] != "CHECKING" {
			return out
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("预检未完成")
	return nil
}

// TestPERImportCheckUploadCSV 受理不生效，重复请求仍回原批。
func TestPERImportCheckUploadCSV(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	raw := []byte("\ufeff来源键,来源版本,人员号,姓名\ns1,v1,0007,\"张,\"\"七\"\"\"")
	q := importBody(raw, "csv")
	first := f.call(t, importPath+"upload", q, 200)
	query := object{"requestId": q["requestId"], "objectId": "a"}
	out := importResult(t, f, query)
	if out["batchId"] == nil || out["state"] != "WAITING" || out["count"] != float64(1) || out["eligible"] == true {
		t.Fatal("无签认模板只能预检", out)
	}
	// 原受理复用与跨店隔离。
	if first["batchId"] != out["batchId"] || f.call(t, importPath+"upload", q, 200)["batchId"] != first["batchId"] {
		t.Fatal("重传重复办理")
	}
	query["objectId"] = "b"
	f.call(t, importPath+"progress", query, 403)
}

// TestPERImportCheckUploadBook 错误报告必须是原批次可真实解开的工作簿。
func TestPERImportCheckUploadBook(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	raw, err := perfile.Workbook([]perfile.Sheet{{Name: "人员", Rows: [][]string{{"来源键", "来源版本", "人员号", "姓名"}, {"s1", "v1", "0007", ""}, {"s2", "v1", "0008", "甲"}}}})
	ensure(t, err)
	q := importBody(raw, "xlsx")
	f.call(t, importPath+"upload", q, 200)
	query := object{"requestId": q["requestId"], "objectId": "a"}
	// 用同一个请求号读取原有错误数。
	out := importResult(t, f, query)
	if out["errors"] != float64(1) || out["count"] != float64(2) {
		t.Fatal("错误行数", out)
	}
	checkImportDownload(t, f, query)
}

// checkImportDownload 下载后独立打开检查错误位置。
func checkImportDownload(t *testing.T, f *fixture, query object) {
	report := f.call(t, importPath+"report", query, 200)
	content, err := base64.StdEncoding.DecodeString(report["content"].(string))
	ensure(t, err)
	sheets, err := perfile.ReadWorkbook(content)
	ensure(t, err)
	if r := sheets[0].Rows[1]; r[0] != "人员" || r[1] != "2" || r[2] != "4" || r[3] != "REQUIRED" {
		t.Fatal("行列失真")
	}
}
