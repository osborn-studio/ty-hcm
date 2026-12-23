// C39 与 P03：同一人员账号的组织、主兼岗和角色成员关系经真实入口变更后，人事数据保持不变。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	// 仅按稳定编码读取合成目录，不直接写入任何账号关系。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// c39Directory 保存账号可选的组织、岗位与角色，均经真实接口建立。
type c39Directory struct {
	brandA  uint32 // 品牌甲组织，任职门店的上级
	brandB  uint32 // 品牌乙组织，账号迁往的另一品牌
	store   uint32 // 任职所在门店组织
	storeID string // 核准目录中的一店对象编号
	source  string // 一店对象所属的核准目录版本
	post    any    // 任职岗位在目录中的编号
	manager any    // 品牌甲下的兼岗候选
	recept  any    // 品牌乙下的兼岗候选
	preset  uint32 // 受账套分配管理的预设角色
	first   uint32 // 开户时选择的通用角色
	second  uint32 // 中途新增的通用角色
}

// c39Baseline 保存账号编辑前的读数，供每一步编辑后逐项比对。
type c39Baseline struct {
	facts  c39Facts // 人员、雇佣、任职、名额与工资组等业务表事实
	reader object   // 经办人读到的名册行人事字段
	mine   object   // 本人读到的名册行人事字段
	power  []string // 本人的能力投影
	epoch  int64    // 本人账号的身份代次
}

// c39Env 在同一根夹具内保存真实入职、本人账号及编辑前的基线。
type c39Env struct {
	c39Directory              // 可选的组织、岗位与角色
	a            *approvalEnv // 管理员、经办人与审批人的真实会话
	id           any          // 人员本人账号编号
	owner        *fixture     // 本人账号的真实登录会话
	login        object       // 本人账号的登录材料
	key          string       // 人员键，账号据此与自然人绑定
	day          any          // 入职业务日，名册按此日回读
	base         c39Baseline  // 编辑前的人事与授权基线
}

// TestPERAcceptanceC39PreservePersonnel 真实入职后验证预设保护，再撤销保护并完成两个页面的通用角色变更。
func TestPERAcceptanceC39PreservePersonnel(t *testing.T) {
	e := c39Prepare(t)
	// 先拒绝对受保护账号的角色变更，再由编辑器撤保护，最后执行原角色增减。
	c39MoveAccount(t, e)
	c39RejectRole(t, e)
	c39EditorSave(t, e)
	c39GrantRole(t, e)
	c39RevokeRole(t, e)
}

// c39Prepare 真实入职后为同一人员开立账号并记录基线，全程只建一次根夹具。
func c39Prepare(t *testing.T) *c39Env {
	t.Helper()
	a, spec := liveRoster(t)
	e := &c39Env{a: a, day: spec["arrivalDate"]}
	c39DirectoryOf(t, e)
	c39Open(t, e)
	c39Enter(t, e)
	c39Record(t, e)
	return e
}

// c39DirectoryOf 经真实接口准备可选的组织、岗位与角色，不再新建根夹具。
func c39DirectoryOf(t *testing.T, e *c39Env) {
	t.Helper()
	f, db, ctx := e.a.fixture, e.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e.brandA, e.brandB = db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx), db.OrgUnit.Query().Where(orgunit.Code("B")).OnlyIDX(ctx)
	e.store = db.OrgUnit.Query().Where(orgunit.Code("S1")).OnlyIDX(ctx)
	e.manager = f.call(t, "positions", orgPosition(e.brandA), 200)["id"]
	// 兼岗候选设在另一品牌，任职岗位沿用入职核准的门店岗位。
	data := object{"name": "接待", "code": "RECEPT", "orgUnitId": e.brandB, "type": "REGULAR", "status": "ON"}
	e.recept = f.call(t, "positions", orgRequest(data), 200)["id"]
	e.post = c39Position(t, f, e.store, "post1")
	// 三个角色都从本测试实际核准目录选择同一家门店。
	c39CustomRoles(t, e)
	c39PresetRole(t, e)
}

// c39CustomRoles 两个通用角色使用一店核准模板，保留原来的角色增减语义。
func c39CustomRoles(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	first := bookRoleAction(t, f, object{"action": "CREATE", "name": "排班核对员", "code": "roster-read", "description": "门店排班核对"})
	e.first, e.storeID, e.source = c39ApproveRole(t, f, first, "view")
	bookRoleAction(t, f, object{"action": "ENABLE", "id": e.first, "expectedVersion": "2"})
	// 第二角色须解析到同一实际门店与目录版本。
	second := bookRoleAction(t, f, object{"action": "CREATE", "name": "门店协作员", "code": "roster-helper", "description": "二店协作"})
	var store, source string
	e.second, store, source = c39ApproveRole(t, f, second, "view")
	if store != e.storeID || source != e.source {
		t.Fatal("两个通用角色的核准门店或目录版本不一致")
	}
	bookRoleAction(t, f, object{"action": "ENABLE", "id": e.second, "expectedVersion": "2"})
}

// c39PresetRole 预设人事角色只核准实际一店的入职事项。
func c39PresetRole(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	role := f.call(t, definitions+"?query=hcm:hr", nil, 200)["items"].([]any)[0].(object)
	approvedRoleFile(t, role, "approved1", []object{})
	var store, source string
	e.preset, store, source = c39ApproveRole(t, f, role, "per.entry")
	if store != e.storeID || source != e.source {
		t.Fatal("人事角色与通用角色的核准门店或目录版本不一致")
	}
}

// c39ApproveRole 复用模板预览与确认，不直接写入角色业务上限。
func c39ApproveRole(t *testing.T, f *fixture, role object, item string) (uint32, string, string) {
	t.Helper()
	id := uint32(role["id"].(float64))
	view := f.roleView(t, id)
	rule, store := c39TemplateRule(t, view, item)
	f.approveTemplate(t, templateRequest(view, "EDIT", []object{rule}))
	return id, store, rule["sourceVersion"].(string)
}

// c39TemplateRule 从接口回读目录定位事项，再选择实际的一店对象。
func c39TemplateRule(t *testing.T, view object, itemID string) (object, string) {
	t.Helper()
	for _, raw := range view["catalogs"].([]any) {
		catalog := raw.(object)
		// 在每个目录版本内定位本次需要核准的事项。
		for _, row := range catalog["items"].([]any) {
			item := row.(object)
			if item["id"] == itemID {
				store := c39TemplateStore(t, item)
				return c39TemplateRuleAt(catalog, itemID, store), store
			}
		}
	}
	t.Fatalf("核准目录缺少事项 %s", itemID)
	return nil, ""
}

// c39TemplateStore 只选择核准对象中真实存在的一家门店。
func c39TemplateStore(t *testing.T, item object) string {
	t.Helper()
	for _, raw := range item["objects"].([]any) {
		row := raw.(object)
		if id, ok := row["id"].(string); ok && id != "" && row["kind"] == "STORE" {
			return id
		}
	}
	t.Fatalf("事项 %v 没有核准门店", item["id"])
	return ""
}

// c39TemplateRuleAt 模板提交沿用回读的账套、事项和目录版本。
func c39TemplateRuleAt(catalog object, itemID, store string) object {
	return object{"bookId": catalog["bookId"], "sourceVersion": catalog["sourceVersion"], "itemId": itemID,
		"objectIds": []string{store}, "until": time.Now().UTC().Add(6 * time.Hour).Format(time.RFC3339)}
}

// c39Position 从门店的岗位列表按编码取回任职岗位的目录编号。
func c39Position(t *testing.T, f *fixture, org uint32, code string) any {
	t.Helper()
	items, _ := f.call(t, fmt.Sprintf("positions?all=true&orgUnitId=%d", org), nil, 200)["items"].([]any)
	for _, row := range items {
		if item := row.(object); item["code"] == code {
			return item["id"]
		}
	}
	t.Fatalf("组织 %d 下未找到岗位 %s", org, code)
	return nil
}

// c39Open 在用户页开立并绑定本人账号：两个组织、主兼岗、预设角色与自定义角色。
func c39Open(t *testing.T, e *c39Env) {
	t.Helper()
	f, db, ctx := e.a.fixture, e.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e.key = db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx).PersonKey
	registerPerson(t, e.key)
	in := editorInput(t, f)
	data := in["directory"].(object)["data"].(object)
	// 主岗沿用任职岗位，另选上级品牌的兼岗和通用角色。
	data["username"], data["orgUnitIds"] = "c39_owner", []uint32{e.brandA, e.store}
	data["positionIds"], data["primaryPositionId"], data["roleIds"] = []any{e.post, e.manager}, e.post, []any{e.first}
	in["personKey"] = e.key
	in["allocations"] = []object{c39Allocation(e)}
	f.call(t, editorPath+"/preview", in, 200)
	e.id = f.call(t, editorPath+"/apply", in, 200)["id"]
	e.login = object{"username": data["username"], "password": data["password"], "grant_type": "password"}
}

// c39Allocation 预设角色不进入通用分工，按实际一店及目录版本分配入职事项。
func c39Allocation(e *c39Env) object {
	allocation := editorAllocation(e.preset, e.storeID)
	allocation["sourceVersion"] = e.source
	allocation["choices"] = []object{choice("per.entry", e.storeID)}
	return allocation
}

// c39Enter 为本人账号单独授予名册资格，再用该账号真实登录。
func c39Enter(t *testing.T, e *c39Env) {
	t.Helper()
	grant := directRequest(t, e.a.fixture, e.id, "GRANT")
	grant["itemId"], grant["objectId"] = "per.roster", e.storeID
	directCommit(t, e.a.fixture, grant)
	e.owner = perLoginHTTP(t, e.a.fixture, e.login)
}

// c39Record 核对开户结果，并记录业务表、两份名册、身份代次与能力投影的基线。
func c39Record(t *testing.T, e *c39Env) {
	t.Helper()
	e.base.facts = c39FactsOf(t, e.a)
	e.base.reader, e.base.mine = c39Roster(t, e.a.reader, e.day), c39Roster(t, e.owner, e.day)
	uid := int64(e.id.(float64))
	e.base.epoch = e.a.db.Client.HcmAccountEpoch.GetX(viewer.NewSystemViewerContext(t.Context()), uid).Version
	e.base.power = c39Projection(t, e.owner)
	// 开户即持有实际一店的入职事项与名册查看，顺序按动作名固定。
	entry, roster := "entry@"+e.storeID+" ", "roster@"+e.storeID+" "
	if len(e.base.power) != 2 || !strings.HasPrefix(e.base.power[0], entry) || !strings.HasPrefix(e.base.power[1], roster) {
		t.Fatal("本人账号的初始能力不是一店的入职事项与名册", e.base.power)
	}
	c39Check(t, e, e.openedWant())
}

// openedRoles 开户时的角色集合：受分配管理的预设角色和一个通用角色。
func (e *c39Env) openedRoles() []uint32 { return []uint32{e.preset, e.first} }

// openedWant 开户后的预期：品牌甲与门店两个组织，任职岗位为主岗、上级品牌岗位为兼岗。
func (e *c39Env) openedWant() c39Want {
	return c39Want{orgs: []uint32{e.brandA, e.store}, posts: []uint32{c39ID(e.post), c39ID(e.manager)}, primary: c39ID(e.post),
		roles: e.openedRoles(), entry: true}
}

// movedWant 账号迁往品牌乙后的预期：只剩接待岗并为主岗。
func (e *c39Env) movedWant(roles []uint32) c39Want {
	return c39Want{orgs: []uint32{e.brandB}, posts: []uint32{c39ID(e.recept)}, primary: c39ID(e.recept), roles: roles, entry: true}
}

// editorWant 原步骤四后的预期：回到两个组织并换主兼岗，入职资格消失且名册直授保留。
func (e *c39Env) editorWant(roles []uint32) c39Want {
	return c39Want{orgs: []uint32{e.brandA, e.store}, posts: []uint32{c39ID(e.post), c39ID(e.manager)}, primary: c39ID(e.manager),
		roles: roles, entry: false}
}

// c39MoveAccount 第一步：用户页一次保存，账号迁往另一品牌，主岗与兼岗同时更换。
func c39MoveAccount(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	row := memberEntry(t, f, "users", e.id)
	change := object{"requestKey": rand.Text(), "expectedVersion": row["version"], "updateMask": []string{"orgUnitIds", "positionIds", "primaryPositionId"},
		"data": object{"orgUnitIds": []any{e.brandB}, "positionIds": []any{e.recept}, "primaryPositionId": e.recept}}
	f.putDirectory(t, fmt.Sprint("users/", e.id), change, 200)
	c39Check(t, e, e.movedWant(e.openedRoles()))
	t.Log("C39 步骤一通过：用户页改组织与主兼岗后，人员、雇佣、任职、名额和工资组未变")
}

// c39RejectRole 保护期间沿用原步骤二请求，新增通用角色必须拒绝且所有读数无副作用。
func c39RejectRole(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	row := memberEntry(t, f, "users", e.id)
	if row["protected"] != true {
		t.Fatal("预设人事角色未将账号标记为受保护")
	}
	guard, audits := memberVersions(t, f)
	roles := append(c39Copy(row["roleIds"]), e.second)
	f.putDirectory(t, fmt.Sprint("users/", e.id), dirUpdate(row, "roleIds", roles), 403)
	// 拒绝后用户版本、企业授权版本与目录审计数均不得变化。
	saved := memberEntry(t, f, "users", e.id)
	afterGuard, afterAudits := memberVersions(t, f)
	if saved["version"] != row["version"] || afterGuard != guard || afterAudits != audits {
		t.Fatalf("受保护请求产生副作用：用户版本 %v → %v，企业版本 %d → %d，审计数 %d → %d",
			row["version"], saved["version"], guard, afterGuard, audits, afterAudits)
	}
	c39Check(t, e, e.movedWant(e.openedRoles()))
	t.Log("C39 保护检查通过：预设人事角色保留时新增通用角色返回 403，全部读数无副作用")
}

// c39GrantRole 原步骤二延后到撤保护后：用户页新增 second，first 与直授名册资格保留。
func c39GrantRole(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	row := memberEntry(t, f, "users", e.id)
	if row["protected"] != false {
		t.Fatal("撤销预设分配后账号仍受保护")
	}
	roles := append(c39Copy(row["roleIds"]), e.second)
	f.putDirectory(t, fmt.Sprint("users/", e.id), dirUpdate(row, "roleIds", roles), 200)
	c39Check(t, e, e.editorWant([]uint32{e.first, e.second}))
	t.Log("C39 原步骤二通过：撤保护后用户页新增角色，两处成员关系一致且人事数据未变")
}

// c39RevokeRole 原步骤三延后到撤保护后：角色成员页按用户版本与 roleIds 掩码撤销 first。
func c39RevokeRole(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	row := memberEntry(t, f, "users", e.id)
	f.putDirectory(t, fmt.Sprint("users/", e.id), dirUpdate(row, "roleIds", c39Without(row["roleIds"], e.first)), 200)
	c39Check(t, e, e.editorWant([]uint32{e.second}))
	t.Log("C39 原步骤三通过：撤保护后角色成员页撤回 first，second 与人事数据保持不变")
}

// c39EditorSave 原步骤四提前执行：编辑器改组织、换主兼岗并撤销预设角色，通用角色 first 保留。
func c39EditorSave(t *testing.T, e *c39Env) {
	t.Helper()
	f := e.a.fixture
	in := editExisting(t, f, e.id)
	d := in["directory"].(object)
	// 主兼岗互换：原兼岗改为主岗，原主岗转为兼岗；预设角色在同一笔里撤销。
	d["data"] = object{"orgUnitIds": []uint32{e.brandA, e.store}, "positionIds": []any{e.post, e.manager}, "primaryPositionId": e.manager}
	d["updateMask"] = []string{"orgUnitIds", "positionIds", "primaryPositionId"}
	in["allocations"] = []object{{"action": "REVOKE", "roleId": e.preset, "sourceVersion": e.source}}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	c39Check(t, e, e.editorWant([]uint32{e.first}))
	t.Log("C39 原步骤四通过：first 与直授名册资格保留，entry 消失且人事数据未变")
}

// c39ID 把接口返回的编号转为无符号整数，缺省字段按零处理。
func c39ID(v any) uint32 {
	number, _ := v.(float64)
	return uint32(number)
}

// c39Copy 复制接口返回的编号数组，避免改动回读结果。
func c39Copy(v any) []any {
	values, _ := v.([]any)
	return append([]any{}, values...)
}

// c39Without 返回去掉指定编号后的数组，未涉及的角色原样保留。
func c39Without(v any, drop uint32) []any {
	out := []any{}
	for _, value := range c39Copy(v) {
		if c39ID(value) != drop {
			out = append(out, value)
		}
	}
	return out
}
