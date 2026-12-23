// 入口范围只从当前账套已核准的来源推导。
package directory

import (
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"testing"
	"time"
)

// entryFixture 固定虚构业务日和已核准的名册事项，不装载员工数据。
func entryFixture() personnelRead {
	at := time.Date(2028, 3, 12, 9, 0, 0, 0, time.UTC)
	r := personnelRead{q: policy.Request{Tenant: 1, Book: 2, Member: 3, Actor: "actor", At: at, Date: "2028-03-12"}}
	// 允许按工号查询，姓名只授掩码。
	fields := map[string][]string{"staffNo": {"read"}, "name": {"masked"}}
	profile := &scopecatalog.Profile{Fields: fields, States: []string{"STATELESS"}}
	it := scopecatalog.Item{ID: "per.roster", Resource: "personnel", Action: "roster", Profile: profile}
	r.cat = scopecatalog.Catalog{Version: "1", Items: []scopecatalog.Item{it}}
	// 已核准的受限组直授，十点到期。
	r.proof.Rows = []scopeproof.Row{{DirectID: 11, ItemID: it.ID, BookID: 2, ObjectID: "a", Key: "store-a", Kind: "STORE", Group: "X",
		First: "2028-03-01", Last: "2028-03-31", Until: at.Add(time.Hour)}}
	return r
}

// TestPEREntryScopeSingleSource 核对直授受限和角色全店两种独立授权。
func TestPEREntryScopeSingleSource(t *testing.T) {
	r := entryFixture()
	entries := r.entryScopes()
	// 仅受限也可以进入。
	if len(entries) != 1 || entries[0].object != "a" || !entries[0].restricted || entries[0].until.Hour() != 10 {
		t.Fatal("缺受限入口")
	}
	row := &r.proof.Rows[0]
	row.DirectID, row.GrantID, row.Group = 0, 42, ""
	r.cat.Items[0].Profile.Fields["name"] = []string{"read"}
	// 全店授权不能误写为受限。
	if all := r.entryScopes(); len(all) != 1 || all[0].restricted {
		t.Fatal("缺全店入口")
	}
}

// TestPEREntryScopeDeny 仅有管理身份或两份残缺授权不能推断入口。
func TestPEREntryScopeDeny(t *testing.T) {
	cases := map[string]func(*personnelRead){
		"缺绑定":  func(r *personnelRead) { r.q.Actor = "" },
		"无版本":  func(r *personnelRead) { r.cat.Version = "" },
		"异账":   func(r *personnelRead) { r.proof.Rows[0].BookID++ },
		"无门店":  func(r *personnelRead) { r.proof.Rows[0].Kind = "GROUP" },
		"无菜单":  func(r *personnelRead) { r.cat.Items[0].Resource = "else" },
		"仅备注":  func(r *personnelRead) { r.cat.Items[0].Action = "note" },
		"状态":   func(r *personnelRead) { r.cat.Items[0].Profile.States = []string{"DRAFT"} },
		"仅管理":  func(r *personnelRead) { r.proof.Rows = nil },
		"拆分字段": entrySplit,
	}
	// 各自从同一完整样本剔除一个条件。
	for name, change := range cases {
		r := entryFixture()
		change(&r)
		if len(r.entryScopes()) != 0 {
			t.Errorf("%s 意外放行", name)
		}
	}
}

// entrySplit 一条仅工号，一条仅姓名。
func entrySplit(r *personnelRead) {
	it, row := r.cat.Items[0], r.proof.Rows[0]
	delete(it.Profile.Fields, "name")
	it.ID, row.ItemID = "per.name", "per.name"
	it.Profile = &scopecatalog.Profile{States: []string{"STATELESS"}, Fields: map[string][]string{"name": {"read"}}}
	r.cat.Items = append(r.cat.Items, it)
	r.proof.Rows = append(r.proof.Rows, row)
}

// TestPEREntryScopeUntil 截止不包含端点，不同期限不可按门店合并。
func TestPEREntryScopeUntil(t *testing.T) {
	r := entryFixture()
	early := r.proof.Rows[0]
	late := early
	late.Group, late.Until = "Y", r.q.At.Add(9*time.Hour)
	r.proof.Rows = []scopeproof.Row{late, early, early}
	// 逆序和重复来源仍得到两条可复核的截止。
	if x := r.entryScopes(); len(x) != 2 || x[0].until.Hour() != 10 || x[1].until.Hour() != 18 {
		t.Error("期限被合并或乱序")
	}
	r.q.At = early.Until
	if x := r.entryScopes(); len(x) != 1 || x[0].until.Hour() != 18 {
		t.Error("十点应只剩乙")
	}
	r.q.At = late.Until
	if len(r.entryScopes()) != 0 {
		t.Error("十八点应无授权")
	}
	checkEntryDay(t)
}

// checkEntryDay 纽约进入夏令时的当天只有二十三小时。
func checkEntryDay(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	r := entryFixture()
	r.q.At = time.Date(2028, 3, 12, 0, 0, 0, 0, loc)
	r.proof.Rows[0].Until = r.q.At.Add(48 * time.Hour)
	// 次日零点应为 UTC 四点。
	expected := time.Date(2028, 3, 13, 4, 0, 0, 0, time.UTC)
	if x := r.entryScopes(); len(x) != 1 || !x[0].until.Equal(expected) {
		t.Error("账套业务日截止错误")
	}
}

// TestPEREntryScopeRecheck 检查旧选账无法进入读取，混合期限缺失不能只保留另一组。
func TestPEREntryScopeRecheck(t *testing.T) {
	var a SelfAccess
	a.User.SelectionEnabled = true
	a.User.MembershipID = 3
	// 未持有本轮选账凭据时必须在读取之前拦截。
	if out, err := a.Personnel(t.Context()); err == nil || out != nil {
		t.Fatal("过期选账返回了能力")
	}
	r := entryFixture()
	bad := r.proof.Rows[0]
	bad.Group, bad.Until = "Y", time.Time{}
	r.proof.Rows = append(r.proof.Rows, bad)
	// 无截止不同于已经正常到期，不能静默丢弃坏项。
	if len(r.entryScopes()) != 0 {
		t.Error("截止缺失却返回了部分范围")
	}
	r = entryFixture()
	r.q.Date = "2028-03-13"
	if len(r.entryScopes()) != 0 {
		t.Error("业务日与核准时刻不一致")
	}
}
