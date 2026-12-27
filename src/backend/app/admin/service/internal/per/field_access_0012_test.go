// 使用合成授权逐格核对人事资料的读写上限和整笔拒绝。
package per_test

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// fieldRow12 按经办、审批、门店、到岗、本人五列记录独立预期。
type fieldRow12 struct {
	keys  string // 同一行拆开的实际字段路径
	cells string // w 可看可改，r 只看，短横线隐藏
	edit  string // 经办人对本行获准的具体动作
}

// fieldRows12 来自 6.12，拆开余额和原因、本人结果和后台明细。
var fieldRows12 = []fieldRow12{
	{"name phone", "wrrrw", "proxyFill"},
	{"identity.kind identity.number identity.photo", "wr-rw", "proxyFill"},
	{"bank.name bank.number bank.holder bank.photo", "w---w", "proxyFill"},
	{"registration materials", "wr--w", "proxyFill"},
	// 岗位记录中的金额另核工资权限，本人只见自己的入职结果。
	{"company department store position date supervisor relation", "wrrrr", "arrange"},
	{"staffNo status history.position", "rrr--", ""},
	{"history.salary", "rr---", ""},
	{"entryResult", "----r", ""},
	{"salary", "wr--r", "arrange"},
	{"payGroup", "wr---", "arrange"},
	// 编制余额只读，本人确认与经办人当面记录分权。
	{"balance", "rrr--", ""},
	{"exemptReason", "wrr--", "arrange"},
	{"proxyReason", "wr---", "proxyFill"},
	{"confirmation", "wr-rw", "inPerson"},
	{"confirmationDetail", "rr---", ""},
	{"verification", "wrrr-", "verify"},
	{"fillHint", "----r", ""},
	// 到岗、离职和独立备注。
	{"opinion", "rr---", ""},
	{"arrivalDate absenceReason", "rrrw-", ""},
	{"exitReason exitExplanation", "wr---", "exit"},
	{"handover", "wrr--", "exit"},
	{"changeProof", "wr---", "requestName"},
	{"note", "w----", "note"},
}

// fieldCase12 的授权、业务请求与字段事实每例独立构造。
type fieldCase12 struct {
	req    policy.Request  // 可信业务上下文
	access per.FieldAccess // 本单实际变更及资料归属
	grant  policy.Grant    // 单份完整合成授权
}

// TestPER0012FieldAccess 以单笔资料授权为单位核对矩阵、流程、范围和嵌套写入。
func TestPER0012FieldAccess(t *testing.T) {
	// 遍历每个字段与五个职责的组合。
	for _, row := range fieldRows12 {
		// 一行中的不同叶子字段必须分别受限。
		for _, key := range strings.Fields(row.keys) {
			// 每列分别验证读取、修改和缺权。
			for i, view := range []string{"handle", "approvalView", "storeView", "arrivalView", "selfView"} {
				t.Run(key+"/"+view, func(t *testing.T) { row.cell(t, key, i, view) })
			}
		}
	}
	// 交叉检查单格无法证明的整笔约束。
	t.Run("五维和拒绝优先", dimensions12)
	t.Run("动作与必看资料", actions12)
	t.Run("嵌套和掩码", nested12)
	t.Run("兼任与步骤", stages12)
	t.Run("混合资料", sources12)
}

// cell 先给足平台权限验证职责上限，再撤掉本字段确认不能照用旧权。
func (row fieldRow12) cell(t *testing.T, key string, col int, view string) {
	// 本人仅在办成后看入职结果。
	read := sample12(view, key, false)
	if key == "entryResult" && view == "selfView" {
		read.stage("COMPLETED")
	}
	read.checkCell(t, key, row.cells[col] != '-')
	// 用该列实际修改动作探测只读项与隐藏项。
	edit := []string{row.edit, view, view, "arrival", "selfFill"}[col]
	// 经办只读字段用有修改资格的安排动作反测。
	if edit == "" {
		edit = "arrange"
	}
	// 本人对代录结果另作确认或报错。
	if view == "selfView" && key == "confirmation" {
		edit = "selfConfirm"
	}
	sample12(edit, key, true).checkCell(t, key, row.cells[col] == 'w')
}

// checkCell 逐格验证完整授权、字段缺失和显式拒绝。
func (c fieldCase12) checkCell(t *testing.T, key string, want bool) {
	t.Helper()
	c.expect(t, want, c.grant)
	// 即便另有完整批准，字段拒绝仍优先。
	deny := c.grant
	deny.Deny, deny.Fields = true, map[string][]string{key: c.grant.Fields[key]}
	c.expect(t, false, c.grant, deny)
	// 模拟撤回该项后再次办理。
	delete(c.grant.Fields, key)
	c.expect(t, false, c.grant)
}

// expect 不输出字段内容，失败时只标动作及判断结果。
func (c fieldCase12) expect(t *testing.T, want bool, grants ...policy.Grant) {
	t.Helper()
	// 省略实参表示当前持有原始授权。
	if len(grants) == 0 {
		grants = []policy.Grant{c.grant}
	}
	// 每次从本次授权重算。
	if got := c.access.Allows(c.req, grants); got != want {
		t.Errorf("动作 %s 预期 %v，实际 %v", c.req.Action, want, got)
	}
}

// sample12 复用旧人事测试的时间、企业、账套、成员及范围。
func sample12(action, key string, edit bool) fieldCase12 {
	c := fieldCase12{req: accessRequest(action), grant: accessGrant(action)}
	c.access.Subject, c.req.Maker = "employee", "maker"
	c.grant.Fields = grants12()
	c.context()
	// 复合材料与核验结果取已分类的合成姓名作为所属项。
	if key == "registration" || key == "materials" || key == "verification" || key == "changeProof" || action == "inPerson" {
		c.access.Sources = []string{"name"}
	}
	// 写入使用真实结构和独立掩码，读取按完整内容或原件分别核权。
	if edit {
		c.patch(key)
	} else {
		// 原件与普通读取的用途单独核验。
		c.req.Fields = map[string]string{key: c.grant.Fields[key][0]}
	}
	return c
}

// grants12 为矩阵内各项同时提供读取和修改，确保默认隐藏不能靠平台勾选放开。
func grants12() map[string][]string {
	fields := map[string][]string{"verified": {"read"}}
	// 原件只给原件用途，避免普通读权混入。
	for _, row := range fieldRows12 {
		for _, key := range strings.Fields(row.keys) {
			fields[key] = []string{"read", "write"}
		}
	}
	// 本批可展示的文件类别。
	for _, key := range []string{"identity.photo", "bank.photo", "registration", "materials", "changeProof"} {
		fields[key][0] = "original"
	}
	return fields
}

// patch 构造单项清空及其完整路径，保留显式空值的授权要求。
func (c *fieldCase12) patch(key string) {
	c.access.UpdateMask, c.access.Fillable = []string{key}, []string{key}
	// 点分掩码在实际数据内必须是逐层对象。
	parent, leaf, nested := strings.Cut(key, ".")
	c.access.Data = map[string]any{key: nil}
	// 实际数据中用父子结构表达嵌套。
	if nested {
		c.access.Data = map[string]any{parent: map[string]any{leaf: nil}}
	}
}

// stage 同时改变可信状态和授权允许状态，用于验证业务上限。
func (c *fieldCase12) stage(state string) {
	c.req.State, c.grant.State = state, []string{state}
}

// context 为各类动作准备允许办理的阶段及本人关系。
func (c *fieldCase12) context() {
	stages := map[string]string{
		"approvalView": "APPROVING", "approve": "APPROVING", "receive": "APPROVING",
		"arrivalView": "ARRIVAL", "inspect": "ARRIVAL", "arrival": "ARRIVAL",
		"selfView": "FILL", "selfFill": "FILL", "proxyFill": "FILL", "arrange": "FILL",
		"selfConfirm": "VERIFY", "verify": "VERIFY", "inPerson": "ARRIVAL",
		"checkName": "VERIFY", "checkCard": "VERIFY", "exit": "EXIT",
	}
	// 在职操作沿用工作当前态。
	state := stages[c.req.Action]
	if state == "" {
		state = "ACTIVE"
	}
	c.stage(state)
	c.workflow()
}

// workflow 分清实际流程节点、经办人与本人。
func (c *fieldCase12) workflow() {
	flows := map[string]string{"approve": "approve", "receive": "confirm", "checkName": "review",
		"checkCard": "review", "requestName": "submit", "arrival": "submit"}
	// 节点由当前工作流提供，未限定节点的授权不得代替。
	if flow := flows[c.req.Action]; flow != "" {
		c.req.Flow, c.grant.Flow = flow, flow
		c.req.Node, c.grant.Node = "step1", "step1"
	}
	// 申请人只可处理本单。
	if strings.HasPrefix(c.req.Action, "self") {
		c.req.Actor = c.access.Subject
	}
}

// dimensions12 逐个破坏菜单、功能、数据、字段、流程及时间条件。
func dimensions12(t *testing.T) {
	c := sample12("approve", "name", false)
	c.expect(t, true)
	// 每次只撤掉一项。
	mutations := map[string]func(*policy.Grant){
		"菜单": func(g *policy.Grant) { g.Enabled = false }, "入口": func(g *policy.Grant) { g.Menu = "other" },
		"功能": func(g *policy.Grant) { g.Action = "receive" }, "对象": func(g *policy.Grant) { g.Objects = nil },
		"上限": func(g *policy.Grant) { g.Ceiling = nil }, "企业": func(g *policy.Grant) { g.Tenant++ },
		"账套": func(g *policy.Grant) { g.Book++ }, "成员": func(g *policy.Grant) { g.Member++ },
		// 期限取左闭右开，工资组不得跨用。
		"到期": func(g *policy.Grant) { g.Until = accessNow }, "业务日": func(g *policy.Grant) { g.Last = "2026-04-14" },
		"工资组": func(g *policy.Grant) { g.Groups = []string{"G2"} }, "状态": func(g *policy.Grant) { g.State = nil },
		"流程": func(g *policy.Grant) { g.Flow = "" }, "节点": func(g *policy.Grant) { g.Node = "" },
		"错节点": func(g *policy.Grant) { g.Node = "step2" }, "字段": func(g *policy.Grant) { g.Fields = nil },
	}
	checkMutations12(t, c, mutations)
	composition12(t)
}

// checkMutations12 核对单一缺项和空节点拒绝。
func checkMutations12(t *testing.T, c fieldCase12, changes map[string]func(*policy.Grant)) {
	for name, change := range changes {
		// 保留原授权以便每个子项独立运行。
		t.Run(name, func(t *testing.T) {
			incomplete := c.grant
			change(&incomplete)
			c.expect(t, false, incomplete)
		})
	}
	// 全节点拒绝在批准之前或之后都生效。
	deny := c.grant
	deny.Node, deny.Deny, deny.Fields = "", true, nil
	c.expect(t, false, deny, c.grant)
	c.expect(t, false, c.grant, deny)
	// 经办人自己不能审批。
	c.req.Actor = c.req.Maker
	c.expect(t, false)
}

// composition12 同一动作的多个对象、读写用途和字段都不能借另一份授权补齐。
func composition12(t *testing.T) {
	c := sample12("changePhone", "phone", true)
	read, write := c.grant, c.grant
	read.Fields, write.Fields = map[string][]string{"phone": {"read"}}, map[string][]string{"phone": {"write"}}
	c.expect(t, false, read, write)
	// 禁读也不能改，独立完整授权可用。
	c.expect(t, true, read, c.grant)
	read.Deny = true
	c.expect(t, false, c.grant, read)
	// 两个门店各一份授权不能合办。
	c.req.Objects = []string{"org:11", "org:12"}
	left, right := c.grant, c.grant
	left.Objects, right.Objects = c.req.Objects[:1], c.req.Objects[1:]
	c.expect(t, false, left, right)
	c.expect(t, true)
}

// actions12 按每个动作重建授权，逐项撤销必须查看的依据。
func actions12(t *testing.T) {
	required := map[string]string{
		"receive":   "name staffNo date position",
		"approve":   "name identity.number identity.photo salary",
		"checkName": "name identity.number identity.photo",
		"checkCard": "name bank.name bank.number bank.holder bank.photo",
		"inspect":   "name phone identity.kind identity.number identity.photo store position date relation confirmation",
	}
	// 各动作本身有权时才验证补充项。
	for action, keys := range required {
		t.Run(action, func(t *testing.T) { required12(t, action, strings.Fields(keys)) })
	}
	change12(t)
	separation12(t)
	limits12(t)
}

// required12 即使请求只列姓名，也不得跳过处理该步骤必须看到的字段。
func required12(t *testing.T, action string, keys []string) {
	c := sample12(action, "name", false)
	c.expect(t, true)
	// 两份授权各缺一项不得拼成整份。
	left, right := c.grant, c.grant
	left.Fields, right.Fields = grants12(), grants12()
	delete(left.Fields, keys[0])
	delete(right.Fields, keys[1])
	c.expect(t, false, left, right)
	// 无权查看原件时普通读取也不能补齐。
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			missing := sample12(action, "name", false)
			missing.grant.Fields[key] = []string{"masked"}
			missing.expect(t, false)
		})
	}
}

// separation12 代录、到岗查验、接收、审批、本人及逐项核对不得互相代授。
func separation12(t *testing.T) {
	actions := []string{"proxyFill", "inspect", "receive", "approve", "selfFill", "checkCard", "checkName"}
	// 交换动作逐对验证。
	for _, action := range actions {
		c := sample12(action, "name", action == "proxyFill" || action == "selfFill")
		c.expect(t, true)
		// 除动作外其它维度完全相同。
		for _, other := range actions {
			grant := c.grant
			grant.Action = other
			c.expect(t, action == other, grant)
		}
	}
}

// limits12 单独核对和接收不得扩看或修改。
func limits12(t *testing.T) {
	sample12("checkName", "bank.number", false).expect(t, false)
	sample12("checkCard", "identity.photo", false).expect(t, false)
	sample12("receive", "phone", false).expect(t, false)
	sample12("approve", "salary", true).expect(t, false)
	sample12("receive", "position", true).expect(t, false)
	sample12("checkCard", "bank.number", true).expect(t, false)
	sample12("inspect", "arrivalDate", true).expect(t, false)
	// 只认真实的原件用途，不能靠调整请求条件降级。
	c := sample12("approvalView", "identity.photo", false)
	c.req.Fields["identity.photo"] = "read"
	c.grant.Fields["identity.photo"] = []string{"read"}
	c.expect(t, false)
}

// change12 电话直改、姓名送审和独立备注不能交叉写入。
func change12(t *testing.T) {
	phone := sample12("changePhone", "phone", true)
	name := sample12("requestName", "name", true)
	phone.expect(t, true)
	name.expect(t, true)
	// 同样的平台字段授权不能放宽动作上限。
	sample12("changePhone", "name", true).expect(t, false)
	sample12("requestName", "phone", true).expect(t, false)
	sample12("note", "name", true).expect(t, false)
	sample12("proxyFill", "note", true).expect(t, false)
	// 不能通过剥离流程或借用代录改在职资料。
	name.req.Flow, name.req.Node, name.grant.Flow, name.grant.Node = "", "", "", ""
	name.expect(t, false)
	proxy := sample12("proxyFill", "name", true)
	proxy.stage("ACTIVE")
	proxy.expect(t, false)
}

// nested12 逐层核对真实提交内容、精确掩码及本次指定项目。
func nested12(t *testing.T) {
	c := sample12("selfFill", "bank.number", true)
	bank := c.access.Data["bank"].(map[string]any)
	bank["holder"] = "synthetic"
	c.expect(t, false)
	// 即便补上掩码，还要有补交资格和单份完整授权。
	c.access.UpdateMask = append(c.access.UpdateMask, "bank.holder")
	c.expect(t, false)
	c.access.Fillable = c.access.UpdateMask
	c.expect(t, true)
	delete(c.grant.Fields, "bank.holder")
	c.expect(t, false)
	// 嵌套多出的字段一律拒绝，不能仅检查第一项。
	malformed12(t)
	readOnly12(t)
}

// malformed12 非法路径、数组夹带、空父项和明示空值同样进入整笔校验。
func malformed12(t *testing.T) {
	c := sample12("proxyFill", "identity.number", true)
	for _, mask := range [][]string{nil, {"identity"}, {"identity.number", "identity.number"}, {"identity.number", "phone"}, {"identity.*"}, {"number"}} {
		c.access.UpdateMask = mask
		c.expect(t, false)
	}
	// 不接受数据内伪造点分键或变形对象。
	c.access.UpdateMask = []string{"identity.number"}
	for _, data := range []map[string]any{nil, {"identity.number": nil}, {"identity": map[string]any{}},
		{"identity": map[string]any{"number": nil, "hidden": nil}},
		{"identity": map[string]any{"number": map[string]any{"salary": nil}}},
		{"identity": []any{map[string]any{"number": nil, "bank": nil}}}} {
		c.access.Data = data
		c.expect(t, false)
	}
}

// readOnly12 读操作不能夹带实际修改，空白身份、空对象与空字段都要关闭。
func readOnly12(t *testing.T) {
	read := sample12("handle", "name", false)
	read.access.Data = map[string]any{"phone": nil}
	read.expect(t, false)
	read.access.Data = nil
	// 空请求不能仅凭菜单取得整份原件。
	read.req.Fields = nil
	read.expect(t, false)
	read.req.Fields = map[string]string{"name": "read"}
	// 组织和操作人分别不能为空。
	read.req.Actor = " "
	read.expect(t, false)
	read.req.Actor = "hr"
	read.req.Objects = []string{" "}
	read.expect(t, false)
}

// stages12 拒绝已失效步骤、自办、冒用办理人和本人改他人单。
func stages12(t *testing.T) {
	c := sample12("arrivalView", "identity.photo", false)
	for _, stage := range []string{"RESCHEDULING", "BLOCKED", "CANCELLED", "COMPLETED", "ACTIVE"} {
		c.stage(stage)
		c.expect(t, false)
	}
	// 本人只能改本单指定项目，办成后关闭写入。
	self := sample12("selfFill", "phone", true)
	self.stage("SUPPLEMENT")
	self.expect(t, true)
	self.stage("COMPLETED")
	self.expect(t, false)
	self.stage("FILL")
	self.req.Actor = "other"
	self.expect(t, false)
	subject12(t)
}

// subject12 兼任不得自办，配置角色和无效身份没有默认资料权。
func subject12(t *testing.T) {
	for _, action := range []string{"handle", "approve", "checkName", "storeView", "inspect", "receive"} {
		c := sample12(action, "name", false)
		c.req.Actor = c.access.Subject
		c.expect(t, false)
	}
	// 未知动作与字段即使平台给足条件也拒绝。
	sample12("admin", "name", false).expect(t, false)
	c := sample12("handle", "name", false)
	c.req.Fields = map[string]string{"unknown": "read"}
	c.grant.Fields["unknown"] = []string{"read"}
	c.expect(t, false)
	// 对象身份缺失时无法排除自办。
	c = sample12("handle", "name", false)
	c.access.Subject = " "
	c.expect(t, false)
}

// sources12 混合原件和所属资料取交集，岗位金额不可借用岗位列。
func sources12(t *testing.T) {
	c := sample12("approvalView", "materials", false)
	c.expect(t, true)
	c.access.Sources = []string{"name", "bank.number"}
	c.expect(t, false)
	// 未识别、未分类、原件降为普通读均不可取。
	c.access.Sources = nil
	c.expect(t, false)
	c.access.Sources = []string{"other"}
	c.expect(t, false)
	c = sample12("handle", "materials", false)
	c.grant.Fields["materials"] = []string{"read"}
	c.expect(t, false)
	// 隐藏资料只允许已核验的无明细结论。
	conclusions12(t)
}

// conclusions12 结论与明细、岗位与工资、当面核对与看卡分别验证。
func conclusions12(t *testing.T) {
	c := sample12("approvalView", "verified", false)
	c.expect(t, false)
	c.access.Verified = true
	c.expect(t, true)
	// 核验说明和材料跟随所属资料。
	detail := sample12("approvalView", "verification", false)
	detail.access.Sources = []string{"bank.number"}
	detail.expect(t, false)
	history := sample12("handle", "history.salary", false)
	delete(history.grant.Fields, "salary")
	history.expect(t, false)
	// 当面核对必须看全实际核对内容。
	face := sample12("inPerson", "confirmation", true)
	face.access.Sources = []string{"name", "bank.number"}
	face.expect(t, true)
	delete(face.grant.Fields, "bank.number")
	face.expect(t, false)
}
