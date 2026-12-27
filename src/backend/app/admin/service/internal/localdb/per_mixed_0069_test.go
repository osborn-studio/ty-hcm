//go:build perload

// 0069 额外的小样本只跑隔离模式，保留原计时样本和固定人数口径。
package localdb

import (
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0069Mixed 已离职、待入职各一人，兼岗和支援不重复计工作。
func TestPER0069Mixed(t *testing.T) {
	d := install69(t)
	if err := seedMixed69(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	verifyMixed69(t, d)
	if err := seedMixed69(t.Context(), d); err == nil {
		t.Fatal("重复写入额外样本")
	}
}

// verifyMixed69 业务日复查每种状态，不能只看插入成功。
func verifyMixed69(t *testing.T, d *Database) {
	t.Helper()
	rows, e := mixedWorks69(t.Context(), d)
	if e != nil || len(rows) != 9 {
		t.Fatal("合成工作及待入职", len(rows), e)
	}
	// 分页签核人数与工作数，兼岗和支援不应重复计人。
	for tab, want := range map[string]int{"ALL": 7, "ACTIVE": 5, "PENDING": 1, "EXITED": 1} {
		q := per.DailyQuery{Day: "2028-03-01", Tab: tab, Page: 1, Size: 20}
		got, err := q.Collect(rows)
		if err != nil || len(got.Lines) != want {
			t.Fatal("页签人数", tab, err, len(got.Lines))
		}
		if tab == "ACTIVE" && (got.Jobs != 5 || len(got.Active) != 7) {
			t.Fatal("兼岗或支援重复计人", got.Jobs, len(got.Active))
		}
	}
}
