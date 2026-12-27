// 目录索引和实际授权不能互相覆盖或从别的事项借用门店。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"strings"
	"testing"
)

// TestPER0012ConfigProjection 查询没有具体待核件，完整的单店核对资格可以展示，不能用于实际决定。
func TestPER0012ConfigProjection(t *testing.T) {
	r := configRead11()
	got, err := personnelProjection(r.q, r.cat, r.proof)
	if err != nil || len(got.Items) != 2 || got.Items[0].Action != per.ConfigConfirm ||
		got.Items[0].ObjectId != "org:11" || got.Items[1].ObjectId != "org:12" {
		t.Fatalf("核对能力未按可见门店返回 %v", err)
	}
	// 即使能力已展示，办理入口仍须从真实待核规则读取准备人。
	if configLeaf(r.q, r.cat.Items[0], r.proof.Rows[0]) {
		t.Fatal("没有准备人却能走实际核对")
	}
	for name, alter := range invalidCapabilities12() {
		t.Run(name, func(t *testing.T) {
			rejectCapability12(t, alter)
		})
	}
}

// invalidCapabilities12 单独破坏一项必要条件。
func invalidCapabilities12() map[string]func(*personnelRead) {
	return map[string]func(*personnelRead){
		"错节点":   func(r *personnelRead) { r.cat.Items[0].Profile.Node = "other" },
		"空节点":   func(r *personnelRead) { r.cat.Items[0].Profile.Node = "" },
		"错流程":   func(r *personnelRead) { r.cat.Items[0].Profile.Flow = "submit" },
		"错状态":   func(r *personnelRead) { r.cat.Items[0].Profile.States = []string{"CONFIRMED"} },
		"错字段":   func(r *personnelRead) { r.cat.Items[0].Profile.Fields["config"] = []string{"write"} },
		"无本人":   func(r *personnelRead) { r.q.Actor = " " },
		"授权到期":  func(r *personnelRead) { r.proof.Rows[0].Until = r.q.At },
		"错账套":   func(r *personnelRead) { r.proof.Rows[0].BookID++ },
		"限工资组":  func(r *personnelRead) { r.proof.Rows[0].Group = "payroll" },
		"错门店":   func(r *personnelRead) { r.proof.Rows[0].Key = "12" },
		"无完整分配": func(r *personnelRead) { r.proof.Rows[0].GrantID = 0 },
	}
}

// rejectCapability12 只剩一份不完整授权时不泄露门店或空能力列表。
func rejectCapability12(t *testing.T, alter func(*personnelRead)) {
	t.Helper()
	r := configRead11()
	r.proof.Rows = r.proof.Rows[:1]
	alter(&r)
	if out, err := personnelProjection(r.q, r.cat, r.proof); out != nil || err != roles.ErrForbidden {
		t.Fatalf("不完整核对授权仍可见 %v", err)
	}
}

// TestPER0012DuplicateItem 目录标识和动作各自唯一，出现歧义时整份目录关闭。
func TestPER0012DuplicateItem(t *testing.T) {
	for _, sameID := range []bool{true, false} {
		r := entryFixture()
		item := r.cat.Items[0]
		// 分别制造跨资源标识复用、同一动作重复登记。
		if sameID {
			item.Resource = "other"
		} else {
			item.ID = "per.other"
		}
		r.cat.Items = append(r.cat.Items, item)
		// 任一歧义都不能选择第一条继续授权。
		if len(r.entryScopes()) != 0 {
			t.Fatal("重复目录仍然提供名册入口")
		}
	}
}

// TestPER0012RoleProof 角色与个人直授使用同一精确叶子，不能替换成别的门店或工资组。
func TestPER0012RoleProof(t *testing.T) {
	r := entryFixture()
	row, it := r.proof.Rows[0], r.cat.Items[0]
	row.GrantID, row.DirectID = 33, 0
	it.Action = "storeView"
	it.Profile.States = []string{"ACTIVE"}
	it.Profile.Fields["name"] = []string{"read"}
	it.Objects = []scopecatalog.Object{{ID: row.ObjectID, Kind: row.Kind, Key: row.Key, Group: row.Group}}
	r.proof.Rows[0], r.cat.Items[0] = row, it
	if len(r.entryScopes()) != 1 {
		t.Fatal("真实角色获权行不能进入")
	}
	checkRoleReference(t, r)
}

// checkRoleReference 调整单个键不能复用原目录对象。
func checkRoleReference(t *testing.T, r personnelRead) {
	t.Helper()
	row := r.proof.Rows[0]
	for _, key := range []string{"store-b", ""} {
		r.proof.Rows[0].Key = key
		if len(r.entryScopes()) != 0 {
			t.Fatal("门店键变化后仍然授予")
		}
	}
	r.proof.Rows[0].Key, r.proof.Rows[0].Group = row.Key, ""
	if len(r.entryScopes()) != 0 {
		t.Fatal("个人范围扩大到全店")
	}
}

// TestPER0012NoteScope 一店有写权、二店只有读权时，写入二店与不存在的行不可区分。
func TestPER0012NoteScope(t *testing.T) {
	key := strings.Repeat("a", 64)
	r := entryFixture()
	write := rosterPermit{Action: "note", Row: r.proof.Rows[0]}
	read := &rosterLine{item: per.RosterItem{Store: "store-b"}, permit: rosterPermit{Action: "roster"},
		day: r.q.Date, primary: true, currentOrg: 2, person: &ent.HcmPerPerson{ID: 31}}
	x := rosterSession{access: r, rows: map[string]*rosterLine{key: read}, query: &api.PersonnelRosterQuery{Day: r.q.Date}}
	// 尚无独立写权限时不得进入对象查询。
	if _, err := x.noteTarget(key); err != roles.ErrForbidden {
		t.Fatal("没有备注动作却能定位人员")
	}
	x.permits = []rosterPermit{write}
	// 另店的写权不能用来区分真实键和虚构键。
	for _, k := range []string{key, strings.Repeat("b", 64)} {
		if _, err := x.noteTarget(k); err != roles.ErrNotFound {
			t.Fatal("备注可枚举范围外对象")
		}
	}
}
