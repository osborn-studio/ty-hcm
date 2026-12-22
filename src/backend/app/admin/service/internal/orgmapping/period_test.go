// 对同一份原始账套映射按企业业务日和核算时区检查移动前后是否重复核算。
package orgmapping

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// instant 所有样本以同一世界时刻表示，避免依赖执行机器的时区。
func instant(day, hour int) time.Time {
	return time.Date(2028, time.March, day, hour, 0, 0, 0, time.UTC)
}

// timeline 3 月 2 日上海零点，原甲门店转到乙品牌，稳定编号不变。
func timeline() Query {
	return Query{TenantID: 1, Root: 1, Zone: "Asia/Shanghai", At: instant(1, 7), Rows: []orgperiod.Node{
		{ID: 1, Code: "G", Name: "集团", Kind: "GROUP", Status: "ON", From: "2028-01-01"},
		{ID: 2, ParentID: 1, Code: "A", Name: "甲品牌", Kind: "BRAND", Brand: "a", Status: "ON", From: "2028-01-01"},
		{ID: 3, ParentID: 1, Code: "B", Name: "乙品牌", Kind: "BRAND", Brand: "b", Status: "ON", From: "2028-01-01"},
		{ID: 4, ParentID: 2, Code: "S", Name: "门店", Kind: "STORE", Brand: "a", Status: "ON", From: "2028-01-02", Until: "2028-03-02"},
		{ID: 4, ParentID: 3, Code: "S", Name: "门店", Kind: "STORE", Brand: "b", Status: "ON", From: "2028-03-02", Version: 1},
		{ID: 5, ParentID: 4, Code: "D", Name: "店内部门", Kind: "DEPARTMENT", Status: "ON", From: "2028-01-02"},
	}}
}

// ledger 两本账套采用不同核算日历。
func ledger() []*ent.HcmBook {
	return []*ent.HcmBook{
		{ID: 7, TenantID: 1, Status: "ENABLED", TimeZone: "Asia/Tokyo"},
		{ID: 8, TenantID: 1, Status: "ENABLED", TimeZone: "America/New_York"},
	}
}

// link 构造已经存在的组织核算依据。
func link(book, unit int64, descend bool) *ent.HcmBookOrg {
	return &ent.HcmBookOrg{BookID: book, OrgID: unit, TenantID: 1, Purpose: "PRIMARY", Business: "HR", IncludeChildren: descend, ValidFrom: instant(1, 6)}
}

// check 同时断言冲突及计数，拒绝时不返回部分结果。
func check(t *testing.T, rows []*ent.HcmBookOrg, count int, want error) {
	t.Helper()
	got, err := Check(timeline(), rows, ledger())
	if !errors.Is(err, want) || got != count {
		t.Fatalf("得到 %d %v，预期 %d %v", got, err, count, want)
	}
}

// TestFutureMove 仅在改隶后存在重复主核算，不能按当前树放行。
func TestFutureMove(t *testing.T) {
	direct, brand := link(7, 5, false), link(8, 3, true)
	rows := []*ent.HcmBookOrg{direct, brand}
	check(t, rows, 0, ErrConflict)
	// 失效时刻对应上海 3 月 2 日零点，纽约账套此时仍是 3 月 1 日。
	end := instant(1, 16)
	direct.ValidUntil = &end
	check(t, rows, 2, nil)
	end = end.Add(time.Nanosecond)
	check(t, rows, 0, ErrConflict)
	// 公司改为纽约时区，营业日零点延后，同一条映射已到期。
	q := timeline()
	q.Zone = "America/New_York"
	n, err := Check(q, rows, ledger())
	if err != nil || n != 2 {
		t.Fatalf("账套日期覆盖了企业生效日 %d %v", n, err)
	}
}

// TestMappingWindows 预约、汇总、独立业务和未勾选下级不能被误判为重叠。
func TestMappingWindows(t *testing.T) {
	a, b := link(7, 4, false), link(8, 3, false)
	rows := []*ent.HcmBookOrg{a, b}
	check(t, rows, 2, nil)
	b.IncludeChildren = true
	b.ValidFrom = instant(2, 12)
	b.Purpose = "SUMMARY"
	check(t, rows, 2, nil)
	b.Purpose = "PRIMARY"
	b.Business = "ATTENDANCE"
	check(t, rows, 2, nil)
	b.Business = "HR"
	check(t, rows, 0, ErrConflict)
	// 时刻相接时只有新映射生效。
	a.ValidUntil = &b.ValidFrom
	check(t, rows, 2, nil)
}
