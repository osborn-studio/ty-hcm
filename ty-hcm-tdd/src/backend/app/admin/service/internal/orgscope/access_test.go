// 以企业日历的完整历史核对上级、成员签发时刻、预约和账套映射的交集。
package orgscope

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// civil 本组测试使用相同的企业时区，便于逐一核对半开区间端点。
func civil(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }

// record 历史行使用核准的原始生效日和组织稳定编号。
func record(id, parent int64, kind string, day int) *ent.HcmOrgVersion {
	at := civil(day)
	row := &ent.HcmOrgVersion{ID: id*100 + int64(day), TenantID: 1, OrgID: id, Kind: kind, Code: fmt.Sprint(id), Name: fmt.Sprintf("组织%d", id),
		ApprovalID: fmt.Sprintf("baseline-%d", id), Status: "ON", ValidFrom: at, EffectiveAt: at, AppliedAt: &at}
	if parent > 0 {
		row.ParentID = &parent
	}
	if day > 1 {
		row.ApprovalID = fmt.Sprintf("approved-%d", day)
	}
	return row
}

// branchRows 直属门店的部门随门店一起转入公司，再转回原有集团直属。
func branchRows() []*ent.HcmOrgVersion {
	start, back := civil(2), civil(3)
	base := record(2, 1, "STORE", 1)
	base.ValidUntil = &start
	moved := record(2, 4, "STORE", 2)
	moved.ValidUntil = &back
	return []*ent.HcmOrgVersion{record(1, 0, "GROUP", 1), base, record(3, 2, "DEPARTMENT", 1),
		record(4, 1, "COMPANY", 1), moved, record(2, 1, "STORE", 3)}
}

// sampleView 账套一含集团下级，账套二仅覆盖公司本级。
func sampleView(t *testing.T, day int, rows []*ent.HcmOrgVersion) *View {
	t.Helper()
	v := &View{tenant: 1, published: map[int64]bool{}, boundaries: map[uint32]period{},
		mappings: map[int64][]*ent.HcmBookOrg{1: {{OrgID: 1, IncludeChildren: true}}, 2: {{OrgID: 4}}}}
	p := &ent.HcmProvision{RootOrgID: 1, TimeZone: "UTC"}
	if err := v.history(p, civil(day), rows); err != nil {
		t.Fatal(err)
	}
	return v
}

// original 部门范围曾由原集团直属门店签发。
func original() *ent.HcmMemberScope {
	return &ent.HcmMemberScope{TenantID: 1, BookID: 1, ScopeKind: "DEPARTMENT", ScopeKey: "3", ValidFrom: civil(1), CreatedAt: civil(1)}
}

// TestParentChange 既有部门在上级转店前有效，调回后也不得复用旧分配。
func TestParentChange(t *testing.T) {
	sc := original()
	before := sampleView(t, 1, branchRows())
	if end, ok := before.Until(sc, civil(1), civil(6)); !ok || !end.Equal(civil(2)) {
		t.Fatal("原部门范围没有按上级改隶日结束", end)
	}
	// 旧分配下模板换版即使生成了新行，也不代表再次明示授权。
	after := sampleView(t, 3, branchRows())
	sc.CreatedAt = civil(3)
	if _, ok := after.Until(sc, civil(1), civil(6)); ok {
		t.Fatal("调回后原分配自动复活")
	}
	if _, ok := after.Until(sc, civil(3), civil(6)); !ok {
		t.Fatal("新归属下重新签发的授权未生效")
	}
	sc.TenantID = 2
	if _, ok := after.Until(sc, civil(3), civil(6)); ok {
		t.Fatal("跨企业编号相同被误认")
	}
}

// TestMissingProjection 尚未落入 Holo 的新上级及停用门店没有可用的本期授权。
func TestMissingProjection(t *testing.T) {
	rows := branchRows()
	rows[4].AppliedAt = nil
	v := sampleView(t, 2, rows)
	if _, _, ok := v.access(1, "DEPARTMENT", "3"); ok {
		t.Fatal("未投影的上级仍可核准下级")
	}
	rows = branchRows()
	rows[4].Status, rows[2].Status = "OFF", "OFF"
	v = sampleView(t, 2, rows)
	if _, _, ok := v.access(1, "STORE", "2"); ok {
		t.Fatal("停用门店仍可选")
	}
}

// TestMappingBoundary 覆盖本级不能授予下级，重叠的有效映射按最后覆盖时刻截止。
func TestMappingBoundary(t *testing.T) {
	v := sampleView(t, 2, branchRows())
	if _, _, ok := v.access(2, "DEPARTMENT", "3"); ok {
		t.Fatal("擅自扩大为含下级")
	}
	if _, _, ok := v.access(2, "COMPANY", "4"); !ok {
		t.Fatal("漏掉本级公司")
	}
	first, last := civil(2).Add(time.Hour), civil(2).Add(2*time.Hour)
	v.mappings[2] = []*ent.HcmBookOrg{{OrgID: 4, IncludeChildren: true, ValidUntil: &first}, {OrgID: 2, ValidUntil: &last}}
	obj := scopecatalog.Object{Kind: "STORE", Key: "2"}
	if end, ok := v.End("2", obj, civil(7)); !ok || !end.Equal(last) {
		t.Fatal("实际覆盖截止不匹配", end)
	}
	if _, ok := v.End("bad", obj, civil(7)); ok {
		t.Fatal("接受陌生账套")
	}
	if _, _, ok := v.access(2, "STORE", "02"); ok {
		t.Fatal("非稳定编号被接受")
	}
}

// TestCatalogLeaves 组织范围不能替换本人或工资组，保留原目录的独立对象约束。
func TestCatalogLeaves(t *testing.T) {
	v := sampleView(t, 2, branchRows())
	objects := []scopecatalog.Object{{Kind: "STORE", Key: "2", Group: "g"}, {Kind: "SELF"}, {Kind: "PAY_GROUP"}, {Kind: "STALL", Key: "2"}}
	cat := scopecatalog.Catalog{TenantID: 1, BookID: "1", Items: []scopecatalog.Item{{Objects: objects}}}
	selected := v.Catalog(cat).Items[0].Objects
	if len(selected) != 3 || selected[0].Name != "组织2" || selected[0].Group != "g" || selected[1] != objects[1] || selected[2] != objects[2] {
		t.Fatal("目录交集不正确", selected)
	}
	if len(cat.Items[0].Objects) != 4 || objects[0].Name != "" {
		t.Fatal("核准目录被改写")
	}
	cat.TenantID = 2
	if len(v.Catalog(cat).Items) != 0 {
		t.Fatal("披露其他企业目录")
	}
}

// TestHistoryGap 旧版已截止且没有连续的后继版时，不能沿用截止前的授权。
func TestHistoryGap(t *testing.T) {
	rows := branchRows()
	rows = append(rows[:4], rows[5])
	// 同时去掉一直存在的下级，避免制造孤立关系。
	rows = append(rows[:2], rows[3:]...)
	sc := original()
	sc.ScopeKind, sc.ScopeKey = "STORE", "2"
	before := sampleView(t, 1, rows)
	if end, ok := before.Until(sc, civil(1), civil(6)); !ok || !end.Equal(civil(2)) {
		t.Error("缺少截止边界", end)
	}
	after := sampleView(t, 3, rows)
	if _, ok := after.Until(sc, civil(1), civil(6)); ok {
		t.Fatal("历史断档后权限复活")
	}
}
