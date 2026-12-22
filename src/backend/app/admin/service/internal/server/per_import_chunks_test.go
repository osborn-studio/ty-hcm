// 分块不提高普通请求上限。
package server_test

import (
	"encoding/base64"
	"strings"
	"testing"
)

// TestPERImportCheckParts 重传、顺序、原始摘要和接收上限分别核对。
func TestPERImportCheckParts(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	data := []byte("来源键,来源版本,人员号,姓名\n" + strings.Repeat("s1,v1,0007,甲\n", 3100))
	q := importBody(data, "csv")
	q["content"], q["parts"] = base64.StdEncoding.EncodeToString(data[:40960]), 2
	if got := f.call(t, importPath+"upload", q, 200); got["state"] != "RECEIVING" {
		t.Fatal("分块提前受理")
	}
	f.call(t, importPath+"upload", q, 200)
	// 同一分块不能替换内容。
	q["content"] = base64.StdEncoding.EncodeToString(make([]byte, 40960))
	f.call(t, importPath+"upload", q, 409)
	q["content"], q["part"] = base64.StdEncoding.EncodeToString(data[40960:]), 2
	f.call(t, importPath+"upload", q, 200)
	got := importResult(t, f, object{"objectId": "a", "requestId": q["requestId"]})
	if got["count"] != float64(3100) {
		t.Fatal("分块未正确组装", got)
	}
}

// TestPERImportCheckReject 原文和声明不一致时不能获准。
func TestPERImportCheckReject(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	q := importBody([]byte("姓名\n员工"), "csv")
	q["digest"] = strings.Repeat("a", 64)
	f.call(t, importPath+"upload", q, 400)
	q["parts"] = 513
	f.call(t, importPath+"upload", q, 400)
	q = importBody([]byte("姓名\n员工"), "xlsx")
	f.call(t, importPath+"upload", q, 400)
}
