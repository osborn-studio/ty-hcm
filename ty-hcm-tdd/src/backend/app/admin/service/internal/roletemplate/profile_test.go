// 管理页面只获得核准字段和业务条件，不传输自然人稳定键。
package roletemplate

import (
	"slices"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestProfileTemplate 目录须提供权限及节点的实际标识和完整状态，不泄漏指定人员内部键。
func TestProfileTemplate(t *testing.T) {
	p := &scopecatalog.Profile{Fields: map[string][]string{"wage": {"read", "masked"}, "card": {"masked"}}, States: []string{"pending"}, Flow: "review", Node: "manager"}
	obj := scopecatalog.Object{Kind: "PERSON", Key: "private-key", Name: "合成同事", ID: "person-1", Group: "day"}
	item := scopecatalog.Item{ID: "review", Name: "复核", Resource: "pay", Action: "review", Profile: p, Objects: []scopecatalog.Object{obj}}
	legacy := scopecatalog.Item{ID: "view", Name: "原查询", Resource: "attendance", Action: "view"}
	out := catalogs([]rolepolicy.Catalog{{BookID: 1, SourceVersion: "v1", Items: []scopecatalog.Item{item, legacy}}})[0]
	v := out.Items[0]
	if v.Resource != "pay" || v.Action != "review" || v.Node != "manager" || v.Flow != "review" || !slices.Equal(v.States, p.States) {
		t.Fatal("模板丢失原子动作、节点或状态", v)
	}
	if len(v.Fields) != 2 || v.Fields[0].Name != "card" || v.Fields[1].Name != "wage" || !slices.Equal(v.Fields[1].Uses, []string{"masked", "read"}) {
		t.Fatal("字段用途丢失或顺序不稳定", v)
	}
	if v.Objects[0].Kind != "PERSON" || v.Objects[0].Group != "day" || strings.Contains(v.String(), obj.Key) {
		t.Fatal("人员键泄露或完整条件缺失")
	}
	if !slices.Equal(out.Items[1].States, []string{"STATELESS"}) || len(out.Items[1].Fields) != 0 {
		t.Fatal("旧事项被错误展示")
	}
}
