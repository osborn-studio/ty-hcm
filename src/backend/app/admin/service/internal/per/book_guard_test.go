// 先还原每段历史父链，再展开含下级的核算范围。
package per

import (
	"go-wind-admin/app/admin/service/internal/bookrule"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"testing"
	"time"
)

// coverageLink 从经营公司 2 开始含全部下级的真实时刻映射。
func coverageLink() BookLink {
	from := time.Date(2028, 1, 31, 16, 0, 0, 0, time.UTC)
	return BookLink{Org: 2, Children: true, Zone: "Asia/Shanghai", Revision: 1, Evidence: "批准",
		Mapping: bookrule.Mapping{TenantID: 1, BookID: 7, Purpose: "PRIMARY", Business: "HR", From: from}}
}

// TestPERCoverageExpand 祖先与直接映射重叠、双主账套及未来改隶均按真实路径判断。
func TestPERCoverageExpand(t *testing.T) {
	a := coverageAssignment()
	x, y := coverageLink(), coverageLink()
	y.Org, y.Mapping.BookID = 1, 8
	if _, err := ExpandBooks(a, coverageTree(), "HR", []BookLink{x, y}); err == nil {
		t.Fatal("两个祖先都取得主核算")
	}
	y.Mapping.Purpose = "SUMMARY"
	rows, err := ExpandBooks(a, changedTree(), "HR", []BookLink{x, y})
	if err != nil {
		t.Fatal(err)
	}
	// 迁出后不能继续沿用原公司的主核算映射。
	if len(rows) != 3 || rows[0].BookID != 7 || rows[0].Period.Until != "2030-05-01" || !rows[2].GroupOnly {
		t.Fatal("未按未来改隶日展开")
	}
	checkDirectBook(t, a, x)
}

// checkDirectBook 不含下级时只映射公司自身。
func checkDirectBook(t *testing.T, a orgfacts.Assignment, x BookLink) {
	t.Helper()
	x.Children = false
	rows, err := ExpandBooks(a, coverageTree(), "HR", []BookLink{x})
	if err != nil || len(rows) != 0 {
		t.Fatal("不含下级的责任错误覆盖门店")
	}
}

// TestPERCoverageMissingMapping 不可将缺失的生效时刻补成任职首日。
func TestPERCoverageMissingMapping(t *testing.T) {
	l := coverageLink()
	l.Mapping.From = time.Time{}
	if _, err := ExpandBooks(coverageAssignment(), coverageTree(), "HR", []BookLink{l}); err == nil {
		t.Fatal("缺失的核算生效时刻被任职日掩盖")
	}
}

// TestPERCoverageZoneChange 组织迁出按企业时区生效，不得默认成账套零点。
func TestPERCoverageZoneChange(t *testing.T) {
	l := coverageLink()
	l.Zone = "America/New_York"
	l.Mapping.From = time.Date(2028, 2, 1, 5, 0, 0, 0, time.UTC)
	a := coverageAssignment()
	if _, err := ExpandBooks(a, changedTree(), "HR", []BookLink{l}); err == nil {
		t.Fatal("跨区日内改隶缺归属被漏检")
	}
	l.End = DayDecision{At: time.Date(2030, 4, 30, 16, 0, 0, 0, time.UTC), From: "2030-04-30", Proof: "review"}
	rows, err := ExpandBooks(a, changedTree(), "HR", []BookLink{l})
	if err != nil || len(rows) != 1 || rows[0].Period.Until != l.End.From {
		t.Fatal("未采用核准的跨时区切换日", err)
	}
}
