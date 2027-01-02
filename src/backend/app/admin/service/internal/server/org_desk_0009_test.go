// 四种人实际登录，核对组织待办的菜单和直接调用接口的结果。
package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
)

// deskTeam0009 同一账套里的四种人，各自独立登录。
type deskTeam0009 struct {
	*orgFixture
	org    *fixture // 只管组织，发起人
	hr     *fixture // 只管人事
	both   *fixture // 两样都管，也是审批人
	none   *fixture // 都不管
	bothID any      // 两样都管的账号，供撤权
	orgOK  object   // 组织审批授权回执
	hrOK   object   // 人事授权回执
}

// deskPeople0009 登记四位已核实的同账套人员。
func deskPeople0009(t *testing.T, f *fixture) {
	t.Helper()
	book := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	people := []object{}
	for _, key := range []string{"m1", "m2", "m3", "m4"} {
		people = append(people, object{"tenantId": book.TenantID, "bookId": fmt.Sprint(book.ID), "personKey": key, "name": "虚构成员", "evidenceRef": key + "desk"})
	}
	data, err := json.Marshal(people)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "verified.json")
	require.NoError(t, os.WriteFile(file, data, 0600))
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", file)
}

// deskScope0009 在同一份目录里同时登记组织动作和一项人事动作。
func deskScope0009(t *testing.T) *orgFixture {
	t.Helper()
	x := orgScenario(t)
	c := allocationCase{fixture: x.fixture}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	stores := items[0]["objects"]
	scopes := []object{{"id": "root", "kind": "GROUP", "name": "合成集团", "key": "1"}, {"id": "brand", "kind": "COMPANY", "name": "品牌甲", "key": "2"}}
	for _, code := range []string{"create", "submit", "approve", "return", "read"} {
		items = append(items, object{"id": "org." + code, "resource": "organization", "action": code, "name": "组织" + code, "objects": scopes})
	}
	entry := object{"fields": object{"staffNo": []string{"write"}, "name": []string{"write"}}, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
	c.source["items"] = append(items, object{"id": "per.entry", "resource": "personnel", "action": "entry", "name": "办理入职", "objects": stores, "profile": entry})
	c.publish(t)
	deskPeople0009(t, x.fixture)
	return x
}

// deskLogin0009 先开户授权再登录，会话里才有可选的账套。
func deskLogin0009(t *testing.T, x *orgFixture, key string, grant func(id any)) *fixture {
	t.Helper()
	in := editorInput(t, x.fixture)
	in["personKey"] = key
	data := in["directory"].(object)["data"].(object)
	data["username"] = "desk_" + key
	grant(hireLinked(t, x.fixture, in))
	return directLogin(t, x.fixture, object{"username": data["username"], "password": data["password"], "grant_type": "password"})
}

// deskSetup0009 给四种人各自授权。都不管的人只有一项无关的查看权限，能正常登录。
func deskSetup0009(t *testing.T) *deskTeam0009 {
	t.Helper()
	x := deskScope0009(t)
	out := &deskTeam0009{orgFixture: x}
	_, out.org = workAccount(t, x, "m1", "create", "submit")
	out.both = deskLogin0009(t, x, "m2", func(id any) {
		out.bothID = id
		workGrant(t, x, id, "return")
		out.orgOK = workGrant(t, x, id, "approve")
		out.hrOK = perDirect(t, x.fixture, id, "entry")
	})
	out.hr = deskLogin0009(t, x, "m3", func(id any) { perDirect(t, x.fixture, id, "entry") })
	out.none = deskLogin0009(t, x, "m4", func(id any) { directCommit(t, x.fixture, directRequest(t, x.fixture, id, "GRANT")) })
	return out
}

// send 发起人提交一张组织变更，交给两样都管的人审批。
func (d *deskTeam0009) send(t *testing.T) object {
	t.Helper()
	target := object{"mode": "PERSON", "personKey": "m2"}
	d.call(t, workflowRoot+"save-rule", workRuleRequest(t, d.orgFixture, target), 200)
	workProof(t)
	form := workDraft(d.orgFixture)
	form["form"].(object)["evidenceId"] = "117"
	draft := d.org.call(t, workflowRoot+"change", form, 200)
	return workConfirm(t, d.org, workAction(draft, "SUBMIT"))
}

// TestORGDesk0009Menus 只有两样都管的人多一项，归在根菜单的组织页后面。
func TestORGDesk0009Menus(t *testing.T) {
	d := deskSetup0009(t)
	for _, v := range []struct {
		who   string   // 哪种人
		f     *fixture // 登录会话
		split bool     // 工作台是否换成人事清单
		entry bool     // 是否有组织待办
	}{{"只管组织", d.org, false, false}, {"只管人事", d.hr, true, false}, {"两样都管", d.both, true, true}, {"都不管", d.none, false, false}, {"管理员", d.fixture, false, false}} {
		menus := pageRoutes1(entryRoot(t, v.f, "3"))
		require.Contains(t, menus, "WorkspaceHome", v.who)
		_, split := menus["PersonnelPending"]
		_, entry := menus["OrganizationDesk"]
		require.Equal(t, v.split, split, v.who)
		require.Equal(t, v.entry, entry, v.who)
		// 旧版页面和没有声明版本的页面都不多出一项。
		require.NotContains(t, pageRoutes1(entryRoot(t, v.f)), "OrganizationDesk", v.who)
		require.NotContains(t, pageRoutes1(entryRoot(t, v.f, "1")), "OrganizationDesk", v.who)
	}
}

// TestORGDesk0009Calls 菜单之外直接调用接口，结果仍只看本人授权。
func TestORGDesk0009Calls(t *testing.T) {
	d := deskSetup0009(t)
	r := d.send(t)
	require.Equal(t, "1", d.both.call(t, workflowRoot+"desk", nil, 200)["pending"])
	mine := d.org.call(t, workflowRoot+"desk?tab=mine", nil, 200)
	require.EqualValues(t, 1, sizeOf(mine["items"]))
	for _, f := range []*fixture{d.hr, d.none} {
		for _, tab := range []string{"pending", "mine"} {
			desk := f.call(t, workflowRoot+"desk?tab="+tab, nil, 200)
			require.Zero(t, sizeOf(desk["items"]))
			require.Zero(t, sizeOf(desk["forms"]))
			require.Contains(t, []any{nil, "0", ""}, desk["pending"])
		}
		// 无权的单据和不存在的单据回复相同，不能借此试出单号。
		real := f.call(t, fmt.Sprint(workflowRoot, "detail?caseId=", r["caseId"]), nil, 403)
		none := f.call(t, workflowRoot+"detail?caseId=987654", nil, 403)
		require.Equal(t, none["reason"], real["reason"])
		require.Equal(t, none["message"], real["message"])
		f.call(t, workflowRoot+"change", workStep(workInspect(t, d.both, r), "APPROVE"), 403)
	}
	// 审批规则只有管理员能看，多了入口也不放宽。
	for _, f := range []*fixture{d.org, d.hr, d.both, d.none} {
		f.call(t, workflowRoot+"rules", nil, 403)
	}
	done := workConfirm(t, d.both, workStep(workInspect(t, d.both, r), "APPROVE"))
	require.Equal(t, "APPROVED", done["state"])
	require.Contains(t, []any{nil, "0", ""}, d.both.call(t, workflowRoot+"desk", nil, 200)["pending"])
}

// TestORGDesk0009Revoke 撤回哪一边，就只收回哪一边的入口，不留重复的一项。
func TestORGDesk0009Revoke(t *testing.T) {
	d := deskSetup0009(t)
	r := d.send(t)
	workInspect(t, d.both, r)
	// 人事授权撤回后，工作台恢复成原来的组织待办。
	revokeEntry(t, d.fixture, d.bothID, d.hrOK)
	menus := pageRoutes1(entryRoot(t, d.both, "3"))
	require.Contains(t, menus, "WorkspaceHome")
	require.NotContains(t, menus, "PersonnelPending")
	require.NotContains(t, menus, "OrganizationDesk")
	workInspect(t, d.both, r)
	// 重新给人事授权，再撤回组织审批，单独持有的退回不构成办理资格。
	perDirect(t, d.fixture, d.bothID, "entry")
	require.Contains(t, pageRoutes1(entryRoot(t, d.both, "3")), "OrganizationDesk")
	revokeEntry(t, d.fixture, d.bothID, d.orgOK)
	require.NotContains(t, pageRoutes1(entryRoot(t, d.both, "3")), "OrganizationDesk")
	d.both.call(t, fmt.Sprint(workflowRoot, "detail?caseId=", r["caseId"]), nil, 403)
	require.Zero(t, sizeOf(d.both.call(t, workflowRoot+"desk", nil, 200)["items"]))
}

// TestORGDesk0009ReadOnly 只能查看组织的人事经办没有组织待办。
func TestORGDesk0009ReadOnly(t *testing.T) {
	x := deskScope0009(t)
	id, f := workAccount(t, x, "m1", "read")
	perDirect(t, x.fixture, id, "entry")
	menus := pageRoutes1(entryRoot(t, f, "3"))
	require.Contains(t, menus, "PersonnelPending")
	require.NotContains(t, menus, "OrganizationDesk")
}
