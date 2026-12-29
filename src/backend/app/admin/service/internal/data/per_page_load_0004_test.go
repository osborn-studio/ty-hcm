// 同批用途按同一账套时刻核对，避免逐份加载时区文件。
package data

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERPage0004Zone 同一账套内复用时区校验，未知时区仍须待核。
func TestPERPage0004Zone(t *testing.T) {
	now := time.Now()
	due, subject, company := now.Add(time.Hour), "applicant", "company"
	f := retentionBatch{at: now, zones: map[int64]string{1: "Asia/Shanghai", 2: "Local"}, reports: map[int64]bool{1: true}}
	v := &ent.HcmPerRetention{ID: 1, BookID: 1, DueAt: &due, SubjectKey: &subject, CompanyKey: &company}
	// 首次解析后只做本份用途判定。
	n := testing.AllocsPerRun(10, func() {
		if f.decide(v) != PurgeKeep {
			t.Fatal("有效期限被拒")
		}
	})
	v.BookID = 2
	if n != 0 || f.decide(v) != PurgePending {
		t.Fatalf("账套时区未隔离复用，每份分配 %.0f 次", n)
	}
}
