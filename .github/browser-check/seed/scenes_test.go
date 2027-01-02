//go:build uxacceptance

// 以演示企业「天沐餐饮集团」为底，各场景只补自己需要的核准来源和授权。
package localdb

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 演示目录的版本号，库里已有的直接授权按它核对。
const demoVersion = "integration-0004"

// demoScenes 场景名到造数动作。名称由脚本的组清单引用。
var demoScenes = map[string]func(x *otherRun){
	"demo":     func(x *otherRun) { x.demoCatalog() },
	"write":    func(x *otherRun) { x.demoCatalog(); x.policy("leaderId") },
	"rename":   func(x *otherRun) { x.demoCatalog(); x.policy("name") },
	"grant":    func(x *otherRun) { storesForBrowser(x.t) },
	"drawer":   func(x *otherRun) { storesForBrowser(x.t); x.policy("leaderId") },
	"history":  func(x *otherRun) { x.demoCatalog(); addStoreHistory(x.t, x.db) },
	"roles":    sceneRoles,
	"users":    sceneUsers,
	"access":   sceneAccess,
	"workflow": sceneWorkflow,
	"org":      sceneOrg,
	"cutover":  sceneCutover,
	"member":   sceneMember,
	"paged":    scenePaged,
}

// demoCatalog 使用仓库自带的演示目录原件。
func (x *otherRun) demoCatalog() {
	file, err := filepath.Abs("../uxisolation/testdata/demo-catalog.json")
	checkFixture(x.t, err)
	x.t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
}

// sql 只补演示企业缺少的基础行。
func (x *otherRun) sql(text string) {
	_, err := x.db.db.ExecContext(x.t.Context(), text)
	checkFixture(x.t, err)
}

// orgSource 组织核准资料的公共部分，核算事实默认为已核的空集。
func orgSource() kv {
	facts := kv{"rules": []kv{}, "assignments": []kv{}, "references": []kv{}, "postings": []kv{}, "costs": []kv{}}
	return kv{"tenantId": 1, "bookId": "1", "rootId": 1, "evidence": "独立测试", "reviewer": "first-review", "facts": facts}
}

// policy 只放行前厅部一个字段当日直接保存，有效期限于本次运行。
func (x *otherRun) policy(field string) {
	now := time.Now()
	src := orgSource()
	src["policies"] = []kv{{"tenantId": 1, "bookId": "1", "rootId": 6, "action": "UPDATE", "fields": []string{field},
		"approver": "ux-review", "evidence": "浏览器隔离样本", "version": "UX-TEST", "from": now.Add(-time.Hour), "until": now.Add(3 * time.Hour)}}
	x.publish("PLAT_ORG_APPROVAL_FILE", []kv{src})
}

// 目录里可授权的对象。
var (
	selfObject = kv{"id": "self", "name": "本人", "kind": "SELF", "key": "SELF", "group": ""}
	riverStore = kv{"id": "river", "name": "滨江店", "kind": "STORE", "key": "4", "group": ""}
	westStore  = kv{"id": "west", "name": "西湖店", "kind": "STORE", "key": "5", "group": ""}
	groupRoot  = kv{"id": "group-root", "name": "天沐餐饮集团", "kind": "GROUP", "key": "1", "group": ""}
)

// thing 一项业务事项及其可选对象。
func thing(id, name, resource, action string, objects ...kv) kv {
	return kv{"id": id, "name": name, "resource": resource, "action": action, "objects": objects}
}

// catalog 发布总账套目录，可转授人是演示管理员。
func (x *otherRun) catalog(items ...kv) kv {
	c := kv{"tenantId": 1, "bookId": "1", "version": demoVersion, "managers": []kv{{"userId": 1, "personKey": "demo-1"}},
		"items": append([]kv{thing("org.audit", "组织办理审计", "organization", "audit", groupRoot)}, items...)}
	x.publish("PLAT_SCOPE_CATALOG_FILE", []kv{c})
	return c
}

// people 发布已核准、还没有账号的人员。
func (x *otherRun) people(keys ...string) {
	rows := []kv{}
	for _, k := range keys {
		rows = append(rows, kv{"tenantId": 1, "bookId": "1", "personKey": k, "name": "合成人员" + k, "evidenceRef": k + "-proof"})
	}
	x.publish("PLAT_VERIFIED_PEOPLE_FILE", rows)
}

// shift 排班查看事项，含本人对象。
func shift() kv {
	return thing("schedule.view", "查看排班", "schedule", "view", selfObject, riverStore, westStore)
}

// selfRule 本人排班的模板规则。
func selfRule() kv { return kv{"itemId": "schedule.view", "objectIds": []string{"self"}} }

// sceneRoles HR 专员已有本人排班模板。角色编号以演示样本的插入顺序为准。
func sceneRoles(x *otherRun) {
	x.catalog(shift())
	x.signIn("demo_admin", "1").template(3, demoVersion, selfRule())
}

// sceneUsers 三个角色都有本人排班上限，另有一名已核准、未建账号的人员。
func sceneUsers(x *otherRun) {
	x.sql(`INSERT INTO sys_roles(tenant_id,status,name,code,type,is_protected) VALUES(1,'ON','薪酬专员','payroll_specialist','TENANT',false);
 INSERT INTO hcm_role_profile(role_id,tenant_id,name_key,kind,state) SELECT id,1,'薪酬专员','CUSTOM','ENABLED' FROM sys_roles WHERE code='payroll_specialist';`)
	x.reviewer(x.catalog(shift()), "review-001", "review-002")
	admin := x.signIn("demo_admin", "1")
	for _, role := range []int{3, 5, 6} {
		admin.template(role, demoVersion, selfRule())
	}
}

// caseRow 一条只在隔离环境可读的合成案例，业务日取账套当天。
func caseRow(id, item, title, text string) kv {
	day := time.Now().In(time.FixedZone("CST", 8*3600)).Format(time.DateOnly)
	return kv{"tenantId": 1, "bookId": "1", "id": id, "itemId": item, "objectId": "river", "title": title, "text": text, "day": day, "state": "OPEN"}
}

// sceneAccess 同一事项下尾号可读、原值不可读，另有一份可下载的核对单。
func sceneAccess(x *otherRun) {
	check := thing("attendance.check", "考勤异常核对", "attendance", "check", riverStore, westStore)
	check["profile"] = kv{"fields": kv{"card": []string{"masked"}}, "states": []string{"OPEN"}}
	export := thing("export.download", "下载考勤核对单", "export", "download", riverStore, westStore)
	export["profile"] = kv{"fields": kv{"card": []string{"export"}}, "states": []string{"OPEN"}}
	x.reviewer(x.catalog(check, export), "access-001")
	tail := caseRow("tail", "attendance.check", "考勤卡尾号核对", "合成考勤卡尾号 0928")
	tail["fields"] = kv{"card": []string{"masked"}}
	raw := caseRow("raw", "attendance.check", "考勤卡原值核对", "不应读到的合成原值")
	raw["fields"] = kv{"card": []string{"raw"}}
	file := caseRow("file", "export.download", "核对单下载", "合成核对单 205963 / 门店 35")
	file["fields"], file["filename"] = kv{"card": []string{"export"}}, "attendance-35.txt"
	x.publish("PLAT_ACCESS_CASE_FILE", []kv{tail, raw, file})
	x.vars["ACCESS_PERSON"] = "access-001"
}

// flowItems 组织流程的全部动作，名称按页面用例的写法。
func flowItems() []kv {
	out := []kv{}
	for _, v := range [][2]string{{"create", "发起下级新增"}, {"submit", "组织申请送审"}, {"download", "下载组织证明"}, {"approve", "批准组织变更"},
		{"return", "退回组织申请"}, {"withdraw", "撤回组织申请"}, {"review", "复核组织申请"}, {"recover", "恢复组织办理"}} {
		out = append(out, thing("org."+v[0], v[1], "organization", v[0], groupRoot))
	}
	return out
}

// sceneWorkflow 两名待建账号的核准人员，加一份组织设立证明。
func sceneWorkflow(x *otherRun) {
	x.reviewer(x.catalog(flowItems()...), "work-001", "work-002")
	x.publish("PLAT_ORG_APPROVAL_FILE", []kv{orgSource()})
	x.publish("PLAT_FLOW_SOURCE_FILE", []kv{{"tenant": 1, "book": 1, "id": 1122, "object": "group-root", "version": "1", "business": "CREATE",
		"title": "合成集团组织设立依据", "text": "合成集团组织设立依据，限工作流隔离验收。"}})
	x.vars["WORK_OWNER"], x.vars["WORK_REVIEWER"] = "work-001", "work-002"
}

// orgChange 一份已独立核准的门店事项。
func (x *otherRun) orgChange(src, change kv) {
	base := kv{"kind": "STORE", "name": "滨江店", "code": "BJ01", "reason": "合成门店核准"}
	for k, v := range change {
		base[k] = v
	}
	src["approvals"] = []kv{{"applicant": "demo-1", "approver": "independent", "evidence": "已复核", "change": base}}
	x.publish("PLAT_ORG_APPROVAL_FILE", []kv{src})
}

// sceneOrg 只留集团和两个品牌。第一步开店，第二步按新编号改隶，第三步沿用第二步的资料回读。
func sceneOrg(x *otherRun) {
	x.sql(`DELETE FROM sys_positions; DELETE FROM hcm_org_version WHERE org_id>3; DELETE FROM sys_org_units WHERE id>3;`)
	x.demoCatalog()
	day := time.Now().In(time.FixedZone("CST", 8*3600))
	today, tomorrow := day.Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly)
	x.orgChange(orgSource(), kv{"approvalId": "qa8-open", "action": "CREATE", "parentId": 2, "brand": "pine", "effectiveOn": today})
	x.next[2] = func() {
		var id int
		// 第一步没开成店就保留原资料，后端继续服务，由后两步自己报出失败。
		if err := x.db.db.QueryRowContext(x.t.Context(), "SELECT id FROM sys_org_units WHERE code='BJ01'").Scan(&id); err != nil {
			x.t.Logf("第一步没有开成门店，不换核准资料：%v", err)
			return
		}
		src := orgSource()
		src["facts"], src["factReaders"] = x.facts(id, today, tomorrow), []string{"demo-1"}
		src["previous"] = []kv{{"ID": id, "Code": "R-001", "Name": "滨江旧店", "Path": "天沐餐饮集团 / 滨江旧店"}}
		x.orgChange(src, kv{"approvalId": "qa8-move", "action": "MOVE", "orgId": id, "parentId": 3, "brand": "creek", "effectiveOn": tomorrow})
	}
}

// facts 沿用仓库自带的核算样本，只换组织、账套和当天期间。
func (x *otherRun) facts(org int, from, until string) json.RawMessage {
	raw, err := os.ReadFile("../orgfacts/testdata/sample.json")
	checkFixture(x.t, err)
	return json.RawMessage(strings.NewReplacer(`"orgId": 11`, fmt.Sprintf(`"orgId": %d`, org), `"bookId": "9"`, `"bookId": "1"`,
		"2028-02-01", from, "2028-03-01", until).Replace(string(raw)))
}

// fillers 补足填充用户，让用户列表超过一页。
func (x *otherRun) fillers(n int) {
	x.sql(fmt.Sprintf(`INSERT INTO sys_users(tenant_id,username,realname,status)
 SELECT 1,'demo_f'||lpad(n::text,2,'0'),'合成填充'||n,'NORMAL' FROM generate_series(1,%d) n;`, n))
}

// enroll 给演示五人以外的账号补上成员关系、会话版本和人员绑定。
func (x *otherRun) enroll() {
	x.sql(`INSERT INTO sys_memberships(tenant_id,user_id,is_primary,status) SELECT 1,id,true,'ACTIVE' FROM sys_users WHERE id>5 ORDER BY id;
 INSERT INTO hcm_account_epoch(user_id) SELECT id FROM sys_users WHERE id>5;
 INSERT INTO hcm_person_binding(user_id,person_key,bound_at,evidence_ref)
 SELECT id,'demo-'||id,'2026-11-07 00:00+08','人工演示身份' FROM sys_users WHERE id>5 ORDER BY id;`)
}

// scenePaged 岗位和用户都超过一页，供翻页和键盘用例使用。
func scenePaged(x *otherRun) {
	x.demoCatalog()
	x.fillers(25)
	x.enroll()
	x.sql(`INSERT INTO sys_positions(tenant_id,name,code,org_unit_id,status,type,headcount,is_key_position,sort_order)
 SELECT 1,'合成填充岗'||n,'FILL'||n,4,'ON','REGULAR',1,false,10+n FROM generate_series(1,25) n;`)
}

// sceneCutover 复原切换演练留下的事实：跨日改隶、培训部、翻到第二页的复核账号，以及一撤一留两笔直接授权。
func sceneCutover(x *otherRun) {
	addStoreHistory(x.t, x.db)
	// 列表按编号顺序、每页十条。演示五人加八个填充在前，复核账号正好落在第二页。
	x.fillers(8)
	x.sql(`INSERT INTO sys_users(tenant_id,username,realname,status) VALUES(1,'checker_827b13e5','组织复核人-827b13e5','NORMAL');`)
	x.enroll()
	x.sql(`INSERT INTO sys_org_units(tenant_id,name,code,status,type,parent_id,path) VALUES(1,'集团培训部-827b13e5','WF-827b13e5','ON','DEPARTMENT',1,'/9/');
 INSERT INTO hcm_org_version(tenant_id,org_id,parent_id,kind,brand,name,code,status,valid_from,effective_at,approval_id,actor_id,evidence,applied_at)
 SELECT 1,id,1,'DEPARTMENT','',name,code,'ON',DATE '2026-12-10',TIMESTAMPTZ '2026-12-10 00:00+08','demo-training',1,'模拟组织核准件',now()
 FROM sys_org_units WHERE code='WF-827b13e5';`)
	x.catalog(flowItems()...)
	var id int
	checkFixture(x.t, x.db.db.QueryRowContext(x.t.Context(), "SELECT id FROM sys_users WHERE username='checker_827b13e5'").Scan(&id))
	admin := x.signIn("demo_admin", "1")
	admin.direct(id, "org.approve", "group-root")
	admin.direct(id, "org.audit", "group-root")
	admin.revoke(id, "org.approve", "切换回退复验 205963-0011")
}

// copyGrant 把一名成员在某账套的直接授权原样复制到另一账套。
func (x *otherRun) copyGrant(user, from, to int) {
	const cols = `tenant_id,user_id,membership_id,binding_id,assigned_by,valid_from,valid_until,item_id,object_id,source_version,scope_kind,scope_key,
 date_from,date_to,permission_id,menu_id,menu_enabled,effect,resource_code,action_code,field_policy,state_set,ceiling,reason`
	x.sql(fmt.Sprintf(`INSERT INTO hcm_direct_grant(book_id,%s) SELECT %d,%s FROM hcm_direct_grant WHERE user_id=%d AND book_id=%d`, cols, to, cols, user, from))
}

// sceneMember 王欣在两个账套各有一笔授权，张三在总账套有一笔，管理员本人没有业务范围。
func sceneMember(x *otherRun) {
	first := kv{"tenantId": 1, "bookId": "1", "version": demoVersion, "managers": []kv{{"userId": 1, "personKey": "demo-1"}},
		"items": []kv{thing("org.audit", "组织办理审计", "organization", "audit", groupRoot), shift()}}
	second := kv{"tenantId": 1, "bookId": "2", "version": demoVersion, "managers": []kv{{"userId": 1, "personKey": "demo-1"}},
		"items": []kv{thing("schedule.view", "查看排班", "schedule", "view", riverStore)}}
	x.publish("PLAT_SCOPE_CATALOG_FILE", []kv{first, second})
	row := caseRow("shift", "schedule.view", "滨江店排班核对", "合成排班 08:00 至 16:00")
	delete(row, "state")
	x.publish("PLAT_ACCESS_CASE_FILE", []kv{row})
	admin := x.signIn("demo_admin", "1")
	admin.direct(4, "schedule.view", "river")
	admin.direct(5, "schedule.view", "river")
	// 品牌账套没有用户管理入口，第二笔照演示样本的写法直接入库，内容与第一笔相同。
	x.copyGrant(5, 1, 2)
	x.vars["HR01_BOOK_ID"], x.vars["HR01_NEXT_BOOK_ID"], x.vars["HR01_REVOKE_ITEM"] = 1, 2, "查看排班"
	// 四种身份都用演示账号，口令由脚本统一给出。
	who := kv{"EMPTY_MEMBER": "admin", "SCOPED_MEMBER": "zhang", "RESELECT_MEMBER": "wang", "OPERATOR": "admin"}
	for k, v := range who {
		x.vars["HR01_"+k+"_USER"] = fmt.Sprint("demo_", v)
	}
}
