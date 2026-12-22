// 人事能力预检按服务端目录补齐动作条件，再交统一授权判定权限交集与拒绝优先。样本均为合成数据。
package per_test

import (
	"maps"
	"reflect"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// accessNow 是合成的授权时刻，业务日落在授权有效期之内。
var accessNow = time.Date(2026, time.April, 15, 8, 0, 0, 0, time.UTC)

// accessCase 描述一个人事能力预检场景。
type accessCase struct {
	name   string         // 场景名称
	q      policy.Request // 来自可信上下文的请求
	grants []policy.Grant // 现有授权
	want   bool           // 期望的预检结果
}

// accessRequest 返回来自可信上下文的人事请求，菜单、字段、状态和流程刻意不填。
func accessRequest(action string) policy.Request {
	return policy.Request{Tenant: 1, Book: 1, Member: 7, At: accessNow, Date: "2026-04-15",
		Actor: "hr", Objects: []string{"org:11"}, Group: "G1", Action: action}
}

// accessGrant 返回与请求同企业、账套、成员、人事菜单和动作的授权底稿，尚未限定状态、流程和字段。
func accessGrant(action string) policy.Grant {
	return policy.Grant{Tenant: 1, Book: 1, Member: 7, Menu: "personnel", Action: action, Enabled: true,
		From: accessNow, Until: accessNow.Add(time.Hour), First: "2026-04-01", Last: "2026-04-30",
		Ceiling: []string{"org:11", "org:12"}, Objects: []string{"org:11", "org:12"}}
}

// rosterGrant 补齐名册查看的服务端条件：无状态、没有流程、工号可读、姓名按掩码查看。
func rosterGrant() policy.Grant {
	g := accessGrant("roster")
	g.State, g.Fields = []string{"STATELESS"}, map[string][]string{"staffNo": {"read"}, "name": {"masked"}}
	return g
}

// entryGrant 补齐入职提交的服务端条件：草稿、submit 流程的 submit 节点、工号和姓名可写。
func entryGrant() policy.Grant {
	g := accessGrant("entry")
	g.State, g.Flow, g.Node = []string{"DRAFT"}, "submit", "submit"
	g.Fields = map[string][]string{"staffNo": {"write"}, "name": {"write"}}
	return g
}

// runPERAccess 逐个场景调用能力预检，便于定位到具体动作和条件。
func runPERAccess(t *testing.T, cases []accessCase) {
	t.Helper()
	for _, tc := range cases {
		// 每个场景独立运行。
		t.Run(tc.name, func(t *testing.T) { checkPERAccess(t, tc.q, tc.grants, tc.want) })
	}
}

// checkPERAccess 核对预检结果，失败信息只含动作和期望，不含任何人员资料。
func checkPERAccess(t *testing.T, q policy.Request, grants []policy.Grant, want bool) {
	t.Helper()
	if got := per.Allows(q, grants); got != want {
		t.Errorf("动作 %s 期望 %v，实际 %v", q.Action, want, got)
	}
}

// TestPERAccessAllowsCatalogActions 名册查看和入职提交在各自完整授权下获准，作为后续拒绝场景的基准。
func TestPERAccessAllowsCatalogActions(t *testing.T) {
	runPERAccess(t, []accessCase{
		{name: "名册查看", q: accessRequest("roster"), grants: []policy.Grant{rosterGrant()}, want: true},
		{name: "入职提交", q: accessRequest("entry"), grants: []policy.Grant{entryGrant()}, want: true},
	})
}

// TestPERAccessIgnoresRequestConditions 请求自带的菜单、字段、状态和流程一律不采信，只按服务端目录判定。
func TestPERAccessIgnoresRequestConditions(t *testing.T) {
	// 弱条件：状态为已批准、只读工号、没有流程，菜单仍是 personnel。
	weak := accessRequest("entry")
	weak.State, weak.Fields = "APPROVED", map[string]string{"staffNo": "read"}
	// 把菜单也换成组织目录，其余与弱条件相同。
	other := weak
	other.Menu = "org"
	personnel, otherMenu := accessGrant("entry"), accessGrant("entry")
	personnel.State, personnel.Fields = []string{"APPROVED"}, map[string][]string{"staffNo": {"read"}}
	otherMenu.Menu, otherMenu.State, otherMenu.Fields = "org", []string{"APPROVED"}, map[string][]string{"staffNo": {"read"}}
	runPERAccess(t, []accessCase{
		{name: "条件留空按目录获准", q: accessRequest("entry"), grants: []policy.Grant{entryGrant()}, want: true},
		{name: "弱条件不影响目录授权", q: weak, grants: []policy.Grant{entryGrant()}, want: true},
		{name: "只覆盖弱条件的授权不能获准", q: weak, grants: []policy.Grant{personnel}, want: false},
		{name: "其他菜单的授权不能获准", q: other, grants: []policy.Grant{otherMenu}, want: false},
	})
}

// TestPERAccessRejectsUnknownAction 未列入服务端目录的动作一律拒绝，授权能覆盖空条件或请求自带条件也不能获准。
func TestPERAccessRejectsUnknownAction(t *testing.T) {
	cases := []accessCase{{name: "空动作", q: accessRequest(""), want: false}}
	// 大小写不同、相近拼写和其他模块动作都不在目录内。
	for _, action := range []string{"Entry", "ENTRY", "approve", "rosters", "submit", "payroll"} {
		q := accessRequest(action)
		q.State, q.Flow, q.Node = "DRAFT", "submit", "submit"
		q.Fields = map[string]string{"staffNo": "write", "name": "write"}
		// 一份授权可覆盖空条件，另一份可覆盖请求自带的类入职条件。
		empty, fitting := accessGrant(action), accessGrant(action)
		empty.State = []string{""}
		fitting.State, fitting.Flow, fitting.Node = []string{"DRAFT"}, "submit", "submit"
		fitting.Fields = map[string][]string{"staffNo": {"write"}, "name": {"write"}}
		cases = append(cases, accessCase{name: action, q: q, grants: []policy.Grant{empty, fitting}, want: false})
	}
	runPERAccess(t, cases)
}

// blankObjectGrant 返回一份覆盖空白对象的授权，用于证明拒绝来自预检本身而不是缺少授权。
func blankObjectGrant() policy.Grant {
	g := rosterGrant()
	g.Ceiling, g.Objects = []string{"  "}, []string{"  "}
	return g
}

// TestPERAccessRequiresActorAndObjects 缺少办理自然人键或对象列表非法时拒绝，只有空白同样视为缺失。
func TestPERAccessRequiresActorAndObjects(t *testing.T) {
	blankActor, blankObject := accessRequest("roster"), accessRequest("roster")
	blankActor.Actor, blankObject.Objects = "  ", []string{"  "}
	noActor, entryNoActor := accessRequest("roster"), accessRequest("entry")
	noActor.Actor, entryNoActor.Actor = "", ""
	noObjects, emptyObject := accessRequest("roster"), accessRequest("roster")
	noObjects.Objects, emptyObject.Objects = nil, []string{"org:11", ""}
	grants := []policy.Grant{rosterGrant(), entryGrant()}
	// 身份和对象必须同时可核验。
	runPERAccess(t, []accessCase{
		{name: "名册缺少办理人", q: noActor, grants: grants, want: false},
		{name: "入职缺少办理人", q: entryNoActor, grants: grants, want: false},
		{name: "名册办理人只有空白", q: blankActor, grants: grants, want: false},
		{name: "没有对象", q: noObjects, grants: grants, want: false},
		{name: "对象含空值", q: emptyObject, grants: grants, want: false},
		{name: "对象只有空白", q: blankObject, grants: []policy.Grant{blankObjectGrant()}, want: false},
	})
}

// TestPERAccessNoGrantComposition 多份各自不完整的授权不能拼成一次获准。
func TestPERAccessNoGrantComposition(t *testing.T) {
	rosterNumber, rosterName := rosterGrant(), rosterGrant()
	rosterNumber.Fields, rosterName.Fields = map[string][]string{"staffNo": {"read"}}, map[string][]string{"name": {"masked"}}
	// 一份入职授权有字段没有流程，另一份有流程却缺姓名写入。
	entryFields, entryFlow := entryGrant(), entryGrant()
	entryFields.Flow, entryFields.Node = "", ""
	entryFlow.Fields = map[string][]string{"staffNo": {"write"}}
	splitA, splitB := rosterGrant(), rosterGrant()
	splitA.Objects, splitB.Objects = []string{"org:11"}, []string{"org:12"}
	both := accessRequest("roster")
	both.Objects = []string{"org:11", "org:12"}
	runPERAccess(t, []accessCase{
		{name: "名册字段分属两份", q: accessRequest("roster"), grants: []policy.Grant{rosterNumber, rosterName}, want: false},
		{name: "入职流程与字段分属两份", q: accessRequest("entry"), grants: []policy.Grant{entryFields, entryFlow}, want: false},
		{name: "对象范围分属两份", q: both, grants: []policy.Grant{splitA, splitB}, want: false},
	})
}

// TestPERAccessDenyPrecedesAllow 适用的显式拒绝覆盖完整授权且与顺序无关，上限不含请求对象的拒绝不适用。
func TestPERAccessDenyPrecedesAllow(t *testing.T) {
	rosterDeny, entryDeny := rosterGrant(), entryGrant()
	rosterDeny.Deny, rosterDeny.Enabled, rosterDeny.Objects = true, false, nil
	rosterDeny.Fields = map[string][]string{"name": {"masked"}}
	entryDeny.Deny, entryDeny.Enabled, entryDeny.Objects = true, false, nil
	entryDeny.Fields = map[string][]string{"staffNo": {"write"}}
	// 拒绝按角色上限生效，上限不含请求对象的拒绝不适用。
	otherScope := rosterDeny
	otherScope.Ceiling = []string{"org:99"}
	runPERAccess(t, []accessCase{
		{name: "名册拒绝在先", q: accessRequest("roster"), grants: []policy.Grant{rosterDeny, rosterGrant()}, want: false},
		{name: "名册拒绝在后", q: accessRequest("roster"), grants: []policy.Grant{rosterGrant(), rosterDeny}, want: false},
		{name: "入职拒绝在后", q: accessRequest("entry"), grants: []policy.Grant{entryGrant(), entryDeny}, want: false},
		{name: "上限不含对象不拒绝", q: accessRequest("roster"), grants: []policy.Grant{rosterGrant(), otherScope}, want: true},
	})
}

// TestPERAccessServerFlowConditions 流程条件由服务端目录给定：名册没有流程，入职必须是 submit 节点的 submit。
func TestPERAccessServerFlowConditions(t *testing.T) {
	rosterFlow, entryNone, entryNode, entryWithdraw := rosterGrant(), entryGrant(), entryGrant(), entryGrant()
	rosterFlow.Flow, rosterFlow.Node = "submit", "submit"
	entryNone.Flow, entryNone.Node = "", ""
	entryNode.Node, entryWithdraw.Flow = "leader", "withdraw"
	forged := accessRequest("entry")
	forged.Flow, forged.Node = "approve", "leader"
	// 请求条件和真实授予条件分开验证。
	runPERAccess(t, []accessCase{
		{name: "名册授权带流程不适用", q: accessRequest("roster"), grants: []policy.Grant{rosterFlow}, want: false},
		{name: "入职授权没有流程不适用", q: accessRequest("entry"), grants: []policy.Grant{entryNone}, want: false},
		{name: "入职授权节点不符", q: accessRequest("entry"), grants: []policy.Grant{entryNode}, want: false},
		{name: "入职授权是撤回流程", q: accessRequest("entry"), grants: []policy.Grant{entryWithdraw}, want: false},
		{name: "请求自带其他流程仍按目录获准", q: forged, grants: []policy.Grant{entryGrant()}, want: true},
	})
}

// TestPERAccessServerStateAndFields 状态和字段用途按目录精确核对，原值、掩码和写入不能互相替代。
func TestPERAccessServerStateAndFields(t *testing.T) {
	rosterDraft, rosterRaw, entryOpen, entryRead, entryMasked := rosterGrant(), rosterGrant(), entryGrant(), entryGrant(), entryGrant()
	rosterDraft.State, entryOpen.State = []string{"DRAFT"}, []string{"STATELESS"}
	rosterRaw.Fields = map[string][]string{"staffNo": {"read"}, "name": {"read"}}
	entryRead.Fields = map[string][]string{"staffNo": {"read"}, "name": {"write"}}
	entryMasked.Fields = map[string][]string{"staffNo": {"write"}, "name": {"masked"}}
	// 逐个改变受控用途或状态。
	runPERAccess(t, []accessCase{
		{name: "名册不是无状态", q: accessRequest("roster"), grants: []policy.Grant{rosterDraft}, want: false},
		{name: "名册姓名原值不能替代掩码", q: accessRequest("roster"), grants: []policy.Grant{rosterRaw}, want: false},
		{name: "入职不是草稿", q: accessRequest("entry"), grants: []policy.Grant{entryOpen}, want: false},
		{name: "入职工号只读不能写入", q: accessRequest("entry"), grants: []policy.Grant{entryRead}, want: false},
		{name: "入职姓名掩码不能写入", q: accessRequest("entry"), grants: []policy.Grant{entryMasked}, want: false},
	})
}

// TestPERAccessTrustedContextMismatch 企业、账套、成员、工资组、授权时刻和业务日取自可信上下文，任一不符即拒绝。
func TestPERAccessTrustedContextMismatch(t *testing.T) {
	otherTenant, otherBook, otherMember, otherGroup := rosterGrant(), rosterGrant(), rosterGrant(), rosterGrant()
	otherTenant.Tenant, otherBook.Book, otherMember.Member, otherGroup.Groups = 2, 2, 8, []string{"G9"}
	late, offDay, forged := accessRequest("roster"), accessRequest("roster"), accessRequest("roster")
	late.At, offDay.Date, forged.Tenant = accessNow.Add(time.Hour), "2026-05-01", 2
	// 任一可信维度不符都应拒绝。
	runPERAccess(t, []accessCase{
		{name: "其他企业授权", q: accessRequest("roster"), grants: []policy.Grant{otherTenant}, want: false},
		{name: "其他账套授权", q: accessRequest("roster"), grants: []policy.Grant{otherBook}, want: false},
		{name: "其他成员授权", q: accessRequest("roster"), grants: []policy.Grant{otherMember}, want: false},
		{name: "工资组不在授权范围", q: accessRequest("roster"), grants: []policy.Grant{otherGroup}, want: false},
		{name: "授权已到期", q: late, grants: []policy.Grant{rosterGrant()}, want: false},
		{name: "业务日超出授权", q: offDay, grants: []policy.Grant{rosterGrant()}, want: false},
		{name: "请求企业没有授权", q: forged, grants: []policy.Grant{rosterGrant()}, want: false},
	})
}

// TestPERAccessReadOnly 预检不修改传入的请求和授权，请求自带的额外字段被目录替换而不参与判定。
func TestPERAccessReadOnly(t *testing.T) {
	q := accessRequest("entry")
	q.Fields, q.State, q.Menu = map[string]string{"wage": "raw"}, "APPROVED", "org"
	before := q
	before.Fields = maps.Clone(q.Fields)
	grants := []policy.Grant{entryGrant()}
	allowed := per.Allows(q, grants)
	// 纯函数不得改写请求及其字段映射，也不得改写授权切片。
	if !reflect.DeepEqual(q, before) || !reflect.DeepEqual(grants, []policy.Grant{entryGrant()}) {
		t.Fatal("能力预检修改了传入的请求或授权")
	}
	// 请求自带的工资原值字段不是入职提交的条件，不参与判定。
	if !allowed {
		t.Fatal("请求自带的额外字段不应影响目录授权")
	}
}
