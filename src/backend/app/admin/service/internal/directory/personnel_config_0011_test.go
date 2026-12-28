// 规则授权按同一份真实分配覆盖全范围，不能跨分配、跨动作拼接。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// configRead11 目录中的两家店属于同一企业，原分配和直授逐项核对。
func configRead11() personnelRead {
	at := time.Date(2028, 1, 2, 12, 0, 0, 0, time.UTC)
	q := policy.Request{Tenant: 1, Book: 1, Member: 3, Actor: "A", At: at, Date: "2028-01-02"}
	p := &scopecatalog.Profile{States: []string{"REQUESTED"}, Flow: "confirm", Node: "config", Fields: map[string][]string{"config": {"read"}}}
	item := scopecatalog.Item{ID: "i", Resource: "personnel", Action: per.ConfigConfirm, Profile: p}
	r := personnelRead{q: q}
	// 目录和当前真实对象须一一对应。
	for _, k := range []string{"11", "12"} {
		item.Objects = append(item.Objects, scopecatalog.Object{ID: "org:" + k, Kind: "STORE", Key: k})
		r.proof.Rows = append(r.proof.Rows, scopeproof.Row{AssignmentID: 8, GrantID: 9, RoleID: 10, ItemID: "i", BookID: 1, Key: k, Kind: "STORE",
			ObjectID: "org:" + k, First: q.Date, Last: q.Date, Until: at.Add(time.Hour)})
	}
	r.cat.Items = []scopecatalog.Item{item}
	return r
}

// TestPER0011ConfigGrant 只认核对节点、两人和同一份完整授权。
func TestPER0011ConfigGrant(t *testing.T) {
	r := configRead11()
	g := perstore.PolicyGrant{Tenant: 1, Book: 1, Actor: "A", Maker: "B", Books: []int64{1}, Units: []int64{11, 12}, Action: per.ConfigConfirm}
	if !r.canConfigure(g) {
		t.Fatal("同一分配的完整核对授权被拒")
	}
	g.Maker = "A"
	if r.canConfigure(g) {
		t.Fatal("允许自然人复核自己")
	}
	g.Maker = "B"
	noConfigMerge(t, r, g)
}

// noConfigMerge 同一角色同一批准项的两次分配也不能拼成一次授权。
func noConfigMerge(t *testing.T, r personnelRead, g perstore.PolicyGrant) {
	t.Helper()
	r.proof.Rows[1].AssignmentID++
	if r.canConfigure(g) {
		t.Fatal("发起人拼接两份不同分配")
	}
	r.proof.Rows[1].AssignmentID--
	g.Action = per.ConfigLoad
	if r.canConfigure(g) {
		t.Fatal("核对可代替准备")
	}
}

// TestPER0011ConfigScope 不能从其他账套、限组直授或者伪造组织取得核对资格。
func TestPER0011ConfigScope(t *testing.T) {
	r := configRead11()
	g := perstore.PolicyGrant{Tenant: 1, Book: 1, Actor: "A", Maker: "B", Books: []int64{1}, Units: []int64{11}, Action: per.ConfigConfirm}
	row := &r.proof.Rows[0]
	row.AssignmentID, row.GrantID, row.RoleID, row.DirectID = 0, 0, 0, 9
	if !r.canConfigure(g) {
		t.Fatal("独立直授被拒")
	}
	// 限组只证明该组，不代表全店。
	row.Group = "payroll"
	if r.canConfigure(g) {
		t.Fatal("限组授权被扩大")
	}
	row.Group = ""
	noOtherScope(t, r, g)
}

// noOtherScope 账套及组织不能复用另一范围的授权。
func noOtherScope(t *testing.T, r personnelRead, g perstore.PolicyGrant) {
	t.Helper()
	g.Books = []int64{1, 2}
	if r.canConfigure(g) {
		t.Fatal("跨账套授权")
	}
	g.Books = []int64{1}
	g.Units = []int64{13}
	if r.canConfigure(g) {
		t.Fatal("借用其他组织")
	}
}

// TestPERConfigViewMergedMaker 核对人必须与准备人分属不同归并根，链损坏时拒绝。
func TestPERConfigViewMergedMaker(t *testing.T) {
	v := policyViewer{r: configRead11(), aliases: map[string]string{"A": "old", "old": "root", "B": "root", "loop": "loop", "missing": ""}}
	row := &ent.HcmPerPolicy{Kind: "TEMPLATE", PolicyKey: "entry"}
	d := perstore.PolicyDescriptor{Books: []int64{1}, Units: []int64{11}}
	for _, maker := range []string{"A", "old", "root", "B", "loop", "missing", ""} {
		if v.authorize(row, d, maker) {
			t.Fatalf("错误允许核对查看 %s", maker)
		}
	}
	// 不同自然人且授权覆盖完整门店时仍可查看。
	if !v.authorize(row, d, "other") {
		t.Fatal("拒绝了独立核对人")
	}
	v.admin = true
	if !v.authorize(row, d, "B") {
		t.Fatal("管理查看不应获得核对人的回避限制")
	}
}

// TestPERConfigReadinessStores 同一公司跨店时，仅本店事实能够消除本店缺项。
func TestPERConfigReadinessStores(t *testing.T) {
	r := configRead11()
	r.proof.Rows = r.proof.Rows[:1]
	scope := r.readinessStores()
	for _, tc := range []struct {
		ids     []int64
		allowed bool
	}{{[]int64{11}, true}, {[]int64{12}, false}, {[]int64{11, 12}, false}, {nil, false}} {
		if scope.covers(tc.ids) != tc.allowed {
			t.Fatal("门店事实判定不符", tc.ids)
		}
	}
	// 工资组授权不能扩大为整个门店。
	r.proof.Rows[0].Group = "limited"
	if r.readinessStores().covers([]int64{11}) {
		t.Fatal("限组授权越界")
	}
}

// TestPERConfigReadinessAssignments 两份独立授权不能合并查看跨店规则。
func TestPERConfigReadinessAssignments(t *testing.T) {
	r := configRead11()
	both := []int64{11, 12}
	if !r.readinessStores().covers(both) {
		t.Fatal("整条规则均获授权")
	}
	r.proof.Rows[1].AssignmentID++
	scope := r.readinessStores()
	if scope.covers(both) || !scope.covers(both[:1]) || !scope.covers(both[1:]) {
		t.Fatal("独立授权只能分别覆盖本店")
	}
}
