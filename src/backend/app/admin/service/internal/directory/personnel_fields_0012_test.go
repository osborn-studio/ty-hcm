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
