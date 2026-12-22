// 指定人员须同时出现在当前账套的受控对象和本企业可核对的人员绑定中。
package orgscope

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// personCatalog 同时包含受控人员、未绑定人员和稳定编号同名的门店。
func (f *example) personCatalog(t *testing.T) scopecatalog.Catalog {
	t.Helper()
	objects := []scopecatalog.Object{
		{ID: "person1", Name: "核准人员", Kind: "PERSON", Key: "bound", Group: "p1"},
		{ID: "person2", Name: "未核实人员", Kind: "PERSON", Key: "missing"},
		{ID: "person3", Name: "同名键", Kind: "PERSON", Key: "4"},
		{ID: "shop", Name: "保留门店", Kind: "STORE", Key: "4"},
		{ID: "self", Name: "本人", Kind: "SELF", Key: "SELF"},
	}
	c := scopecatalog.Catalog{TenantID: 1, BookID: strconv.FormatInt(f.book, 10), Version: "approved",
		Items: []scopecatalog.Item{{ID: "lookup", Name: "查询", Resource: "attendance", Action: "read", Objects: objects}}}
	raw, err := json.Marshal([]scopecatalog.Catalog{c})
	if err != nil {
		t.Fatal(err)
	}
	// 只读测试合成材料。
	file := filepath.Join(t.TempDir(), "approved.json")
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
	return c
}

// personView 没有组织历史的旧企业也必须检查真实绑定。
func (f *example) personView(t *testing.T) *View {
	t.Helper()
	view, err := Load(f.ctx, f.db, Query{TenantID: 1, At: f.at, Books: []int64{f.book}})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

// TestPersonCatalog 受控目录只能缩小候选。已绑定但没有核准对象也不自动补进目录。
func TestPersonCatalog(t *testing.T) {
	f := postgres(t)
	f.directSubject()
	c := f.personCatalog(t)
	v := f.personView(t)
	input := c.Items[0].Objects
	rows := v.Catalog(c).Items[0].Objects
	if !slices.Equal(rows, []scopecatalog.Object{input[0], input[3], input[4]}) {
		t.Fatal("混入未核实人员或覆盖原旧目录", rows)
	}
	// 受控人员键相同但工资组被篡改，也不能在别的账套放行。
	obj := input[0]
	if _, ok := v.End("2", obj, f.at.Add(time.Hour)); ok {
		t.Fatal("使用其他账套的指定人员")
	}
	obj.Group = ""
	if _, ok := v.End(c.BookID, obj, f.at.Add(time.Hour)); ok {
		t.Fatal("指定人员工资组约束被扩大")
	}
	if len(c.Items[0].Objects) != 5 {
		t.Fatal("目录原文被改动")
	}
}

// TestPersonPeriod 目标人员的成员期限限定个人授权；旧绑定签发的权限不能随换绑恢复。
func TestPersonPeriod(t *testing.T) {
	f := postgres(t)
	f.directSubject()
	c := f.personCatalog(t)
	end := f.at.Add(time.Hour)
	f.db.Membership.UpdateOneID(3).SetEndAt(end).ExecX(f.ctx)
	v := f.personView(t)
	obj := c.Items[0].Objects[0]
	if got, ok := v.End(c.BookID, obj, end.Add(time.Hour)); !ok || !got.Equal(end) {
		t.Fatal("人员期限不正确", got)
	}
	// 账号绑定在核准前才建立，不采纳更早的旧分配。
	sc := &ent.HcmMemberScope{TenantID: 1, BookID: f.book, ScopeKind: "PERSON", ScopeKey: "bound", SourceVersion: c.Version,
		GroupKey: &obj.Group, CreatedAt: f.at, ValidFrom: f.at}
	if _, ok := v.Until(sc, f.at.Add(-2*time.Hour), end); ok {
		t.Fatal("旧绑定的分配被重新采用")
	}
	if got, ok := v.Until(sc, f.at, end.Add(time.Hour)); !ok || !got.Equal(end) {
		t.Fatal("有效绑定未获得明确截止")
	}
	checkForeign(t, sc, v, f.at)
}

// checkForeign 对象标识相同也不能跨企业。
func checkForeign(t *testing.T, sc *ent.HcmMemberScope, v *View, at time.Time) {
	t.Helper()
	sc.TenantID = 2
	if _, ok := v.Until(sc, at, at.Add(time.Hour)); ok {
		t.Fatal("跨企业人员误用")
	}
}
