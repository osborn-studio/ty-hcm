// PRD P10 只允许返回获权原文。旧掩码许可不能变成查看、排序或导出姓名的资格。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0061NameProjection 姓名按本行独立核权，受限姓名不能靠另一职责进入文件。
func TestPER0061NameProjection(t *testing.T) {
	v := projection0012()
	limited := v[:1]
	full := "合成姓名"
	r := &api.PersonnelRosterItem{Name: &full, PersonNo: "P7"}
	limited.mask(r)
	if r.Name != nil || r.PersonNo != "P7" || limited.canQuery(&api.PersonnelRosterQuery{OrderBy: "name"}) {
		t.Fatal("无原文权限仍显示或排序姓名")
	}
	// 另有一份完整查阅资格时，仍不能扩大旧导出资格。
	r.Name = &full
	v.mask(r)
	if r.GetName() != "合成姓名" {
		t.Fatal("获权姓名未完整显示")
	}
	line := &rosterLine{output: r, permit: v[0], view: v}
	if _, err := rosterExportValues(line, []string{"name"}); err != roles.ErrForbidden {
		t.Fatal("跨职责借用姓名")
	}
}
