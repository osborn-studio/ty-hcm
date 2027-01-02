// 目录补登对外动作名以后，菜单与核卡资格只认本人实际获授的动作。
package directory

import (
	"errors"
	"maps"
	"testing"

	"google.golang.org/protobuf/proto"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// menuRead 本人在一家虚构门店只有一项授权，状态和字段按门店负责人查阅写全。
func menuRead(action string) personnelRead {
	r := entryFixture()
	row, it := &r.proof.Rows[0], &r.cat.Items[0]
	it.ID, it.Action = "per."+action, action
	it.Profile.States, it.Profile.Fields["name"] = []string{"ACTIVE"}, []string{"read"}
	// 授权覆盖全店，不带工资组限制。
	row.ItemID, row.Group = it.ID, ""
	it.Objects = []scopecatalog.Object{{ID: row.ObjectID, Kind: row.Kind, Key: row.Key}}
	return r
}

// cardRead 把单项授权换成核对工资卡所需的状态、节点和字段。
func cardRead(action string) personnelRead {
	r := menuRead(action)
	row, it := &r.proof.Rows[0], &r.cat.Items[0]
	row.Key, it.Objects[0].Key = "1001", "1001"
	// 卡面资料只读，照片须有原件权限。
	it.Profile = &scopecatalog.Profile{Flow: "review", Node: "card", States: []string{"VERIFY"}, Fields: map[string][]string{
		"name": {"read"}, "bank.name": {"read"}, "bank.number": {"read"}, "bank.holder": {"read"}, "bank.photo": {"original"}}}
	return r
}

// cardSession 虚构公司当前只有这一名办理人。
func cardSession(r personnelRead) *fieldSession {
	m := &scopeproof.Colleague{MembershipID: uint32(r.q.Member), BindingID: 8, Person: r.q.Actor, Rows: r.proof.Rows}
	s := &fieldSession{workSession: &workSession{}, fieldTarget: fieldTarget{company: "co1"}, day: r.q.Date,
		people: map[uint32]string{m.MembershipID: m.Person}}
	// 授权时刻和目录与菜单核对使用同一份。
	s.Now = r.q.At
	s.team = scopeproof.Team{Members: map[uint32]*scopeproof.Colleague{m.MembershipID: m}, Catalog: r.cat}
	return s
}

// cardPeople 用一张虚构的待核工资卡单，计算有核卡资格的人数。
func cardPeople(r personnelRead) int {
	id, people := int64(9), map[string]bool{}
	x := &fieldQueue{fieldPlan: &fieldPlan{fieldSession: cardSession(r), next: per.InitialFieldMatrix(),
		preview: &api.FieldPreview{Affected: []uint32{1001}}}}
	x.tenant = r.q.Tenant
	// 办理人已在待办候选中，是否计入只取决于授权。
	x.pool = []*ent.HcmPerTaskPool{{ReviewID: &id, Generation: 1, BookID: r.q.Book, MemberID: r.q.Member, BindingID: 8, ActorKey: r.q.Actor}}
	doc := &ent.HcmPerDocket{BookID: r.q.Book, CompanyKey: "co1", OrgID: 1001, SubjectKey: "employee"}
	review := &ent.HcmPerReview{ID: id, BookID: r.q.Book, Kind: "CARD", ActorKey: "maker", Generation: 1}
	x.reviewCandidates(doc, review, people)
	return len(people)
}

// TestPERCatalogCardMenu 只有核卡权的人看得到工作台，只授内部名不算有权。
func TestPERCatalogCardMenu(t *testing.T) {
	for action, want := range map[string]map[string]bool{
		"card_check": {"Roster": false, "Desk": true},
		"checkCard":  {"Roster": false},
	} {
		if got := cardRead(action).pageMenus(); !maps.Equal(got, want) {
			t.Errorf("只授予 %s 时菜单不符：%v", action, got)
		}
	}
}

// TestPERCatalogCardChecker 候选核卡人与实际核卡使用同一个授权名称。
func TestPERCatalogCardChecker(t *testing.T) {
	for action, want := range map[string]int{"card_check": 1, "checkCard": 0, "storeView": 0} {
		if got := cardPeople(cardRead(action)); got != want {
			t.Errorf("只授予 %s 时核卡人数应为 %d，实际 %d", action, want, got)
		}
	}
}

// TestPERCatalogStoreMenu 门店负责人只看得到花名册。入职页同时读取能力接口，该接口仍会拒绝，所以不能提供入职入口。
func TestPERCatalogStoreMenu(t *testing.T) {
	r := menuRead("storeView")
	if got := r.pageMenus(); !maps.Equal(got, map[string]bool{"Roster": true}) {
		t.Errorf("只授予门店查看时菜单不符：%v", got)
	}
	// 能力接口放开以后，须重新决定是否提供入职入口。
	if _, err := personnelProjection(r.q, r.cat, r.proof); !errors.Is(err, roles.ErrForbidden) {
		t.Errorf("能力接口对门店查看的处理已变：%v", err)
	}
}

// registerNames 只在目录里补登对外动作名，不改动本人的授权来源。
func registerNames(r *personnelRead) {
	base := r.cat.Items[0]
	for _, action := range []string{"relation_change", "pay_approve", "phone_edit", "identity_edit", "card_edit", "card_check"} {
		it := base
		it.ID, it.Action = "per."+action, action
		r.cat.Items = append(r.cat.Items, it)
	}
}

// TestPERCatalogNoExtraAccess 目录补登前后，原有人员的菜单和可办动作完全相同，也不会成为核卡人。
func TestPERCatalogNoExtraAccess(t *testing.T) {
	roster := func() personnelRead {
		r := entryFixture()
		r.proof.Rows[0].Group = ""
		return r
	}
	// 名册授权能通过能力核对，用来确认比较的不是两次拒绝。
	if old, err := personnelProjection(roster().q, roster().cat, roster().proof); err != nil || len(old.Items) != 1 {
		t.Fatalf("对照授权本身无效：%v", err)
	}
	compareAccess(t, roster(), roster())
	for _, action := range []string{"storeView", "changePhone", "requestCard", "checkCard", "pay_change"} {
		compareAccess(t, cardRead(action), cardRead(action))
	}
}

// compareAccess 仅向第二份目录补登名称，再逐项比较两份结果。
func compareAccess(t *testing.T, before, after personnelRead) {
	t.Helper()
	action := before.cat.Items[0].Action
	registerNames(&after)
	if !maps.Equal(before.pageMenus(), after.pageMenus()) || cardPeople(after) != 0 {
		t.Errorf("补登后 %s 的菜单或核卡资格发生变化", action)
	}
	// 可办动作按对象和截止时间逐项相同，原来被拒绝的仍然拒绝。
	old, oldErr := personnelProjection(before.q, before.cat, before.proof)
	got, gotErr := personnelProjection(after.q, after.cat, after.proof)
	if !errors.Is(gotErr, oldErr) || !proto.Equal(old, got) {
		t.Errorf("补登后 %s 的可办动作发生变化", action)
	}
}
