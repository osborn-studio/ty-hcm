// 同一自然人的独立名册查看不等于可办理本人。直接绑定与归并两端共用实际名单和授权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"reflect"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// emptySelf12 不仅列表无行，三个统计及分页总数也不得包含本人。
func emptySelf12(t *testing.T, page object) {
	t.Helper()
	if sizeOf(page["items"]) != 0 {
		t.Fatal("办理职责看到了本人")
	}
	for _, key := range []string{"total", "people", "employments", "segments"} {
		if v := page[key]; v != nil && fmt.Sprint(v) != "0" {
			t.Fatal("本人进入了办理统计", key)
		}
	}
}

// selfAccount12 从实际入职产生的人员建立独立实名账号，只授本次动作。
func (a *approvalEnv) selfAccount12(t *testing.T, action string) (*fixture, any) {
	t.Helper()
	person := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	registerPerson(t, person.PersonKey)
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "self_roster", person.PersonKey
	a.call(t, editorPath+"/preview", in, 200)
	id := a.call(t, editorPath+"/apply", in, 200)["id"]
	// 授权在实际登录前完成，不能依赖登录后的临时字段。
	perDirect(t, a.fixture, id, action)
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return perLoginHTTP(t, a.fixture, login), id
}

// TestPER0012SelfDuties 本人仅获查阅职责，另一个同店的人事成员可见，自己不可见。
func TestPER0012SelfDuties(t *testing.T) {
	for _, action := range []string{"handle", "storeView"} {
		t.Run(action, func(t *testing.T) {
			a, q, _ := fieldRoster(t, action)
			oneRoster(t, rosterQuery(t, a.checker, q))
			owner, _ := a.selfAccount12(t, action)
			emptySelf12(t, rosterQuery(t, owner, q))
		})
	}
}

// TestPER0012SelfRoster 普通名册单独可见，叠加经办资格不扩大返回或筛选权限。
func TestPER0012SelfRoster(t *testing.T) {
	a, q, _ := fieldRoster(t, "roster")
	owner, id := a.selfAccount12(t, "roster")
	first := selfRow12(t, owner, q["day"])
	perDirect(t, a.fixture, id, "handle")
	second := selfRow12(t, owner, q["day"])
	if !reflect.DeepEqual(c39RosterFacts(first), c39RosterFacts(second)) {
		t.Fatal("经办职责扩大了本人的名册列")
	}
	// 合并授权后，姓名原文仍不能成为本人筛选条件。
	p := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	emptySelf12(t, rosterQuery(t, owner, object{"day": q["day"], "name": p.DisplayName}))
	perDirect(t, a.fixture, id, "note")
	verifySelf12(t, owner, q["day"])
}

// TestPER0012RetainedSelf 保留人不能借合并前员工号走办理入口，普通名册可用旧员工号回查。
func TestPER0012RetainedSelf(t *testing.T) {
	a, q, _ := fieldRoster(t, "storeView")
	oneRoster(t, rosterQuery(t, a.checker, q))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPerson.Query().OnlyX(ctx)
	root := db.HcmPerPerson.Create().SetTenantID(old.TenantID).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetPersonKey("m2").SetPersonNo("P0033").SetDisplayName("合成保留人").SetProofRef("retained").SetState("ACTIVE").SaveX(ctx)
	db.HcmPerPerson.UpdateOne(old).SetState("MERGED").SetCanonicalID(root.ID).AddVersion(1).ExecX(ctx)
	emptySelf12(t, rosterQuery(t, a.checker, q))
	// 按原档查询仅带出保留人，仍不能改写原档或保留人的备注。
	perDirect(t, a.fixture, a.account, "roster")
	perDirect(t, a.fixture, a.account, "note")
	verifySelf12(t, a.checker, q["day"])
}

// selfRow12 通过原档员工号筛选，读回当前行键与同一快照详情。
func selfRow12(t *testing.T, who *fixture, day any) object {
	t.Helper()
	q := object{"day": day, "personNo": "P0007"}
	page := rosterQuery(t, who, q)
	row := oneRoster(t, page)
	if row["name"] != nil || fmt.Sprint(page["people"], page["employments"], page["segments"]) != "1 1 1" {
		t.Fatal("本人不可读姓名或统计被其他职责增补")
	}
	// 详情须重验同一身份和同一份名册依据。
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	detail := oneRoster(t, who.call(t, rosterPath+"detail", target, 200))
	if detail["name"] != row["name"] || detail["personNo"] != row["personNo"] {
		t.Fatal("本人详情与列表不一致")
	}
	return row
}

// verifySelf12 收到合法行键并单独授权 note 也不能通过历史号或保留人编号写本人。
func verifySelf12(t *testing.T, who *fixture, day any) {
	t.Helper()
	row := selfRow12(t, who, day)
	for _, id := range []any{"P0007", row["personNo"]} {
		q := object{"day": day, "personNo": id}
		page := rosterQuery(t, who, q)
		selected := oneRoster(t, page)
		q["snapshot"] = page["snapshot"]
		target := object{"query": q, "key": selected["key"]}
		in := object{"target": target, "expectedVersion": selected["version"], "requestId": rand.Text(), "updateMask": "note", "note": "本人不应写入"}
		denySelfNote12(t, who, in)
	}
}

// denySelfNote12 归并前后全部档案的备注、行版本、命令均不得变更。
func denySelfNote12(t *testing.T, who *fixture, in object) {
	t.Helper()
	db, ctx := who.db.Client, viewer.NewSystemViewerContext(t.Context())
	snapshot := func() map[int64]object {
		state := map[int64]object{}
		for _, p := range db.HcmPerPerson.Query().AllX(ctx) {
			state[p.ID] = object{"note": p.Note, "version": p.Version}
		}
		return state
	}
	before, commands := snapshot(), db.HcmCommand.Query().CountX(ctx)
	fieldClosed(t, who.call(t, rosterPath+"note", in, 404))
	if !reflect.DeepEqual(before, snapshot()) || commands != db.HcmCommand.Query().CountX(ctx) {
		t.Fatal("本人拒写改变了备注、版本或命令")
	}
}
