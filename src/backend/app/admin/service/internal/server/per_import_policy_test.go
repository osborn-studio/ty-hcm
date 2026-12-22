// 核准依据变更不能追认旧任务。
package server_test

import (
	"crypto/sha256"
	"fmt"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERImportCheckPolicy 同一份文件的签认必须持续有效。
func TestPERImportCheckPolicy(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	m := &matchEnv{fixture: f, book: f.db.Client.HcmBook.Query().OnlyX(ctx)}
	spec := object{"bookId": fmt.Sprint(m.book.ID), "store": "S1", "source": "staff", "template": perfile.Version,
		"mode": "CREATE", "tab": "人员", "mapping": fmt.Sprintf("%x", sha256.Sum256([]byte("[null]")))}
	rule := m.policy(t, "TEMPLATE", "staff", spec)
	q := importSample()
	f.call(t, importPath+"upload", q, 200)
	query := object{"objectId": "a", "requestId": q["requestId"]}
	if importResult(t, f, query)["eligible"] != true {
		t.Fatal("有效模板未签认")
	}
	// 签认失效，原始受理仍在，不再有正式采用资格。
	rule.Update().SetValidUntil(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)).ExecX(ctx)
	if importResult(t, f, query)["eligible"] == true {
		t.Fatal("规则失效后仍可采用")
	}
}
