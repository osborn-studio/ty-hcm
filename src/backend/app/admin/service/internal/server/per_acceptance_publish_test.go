// 七条发布路径以同一份真实合法正文核对：无发布权限者被真实拒绝且零写入，有权者各发布一次，重放不再写入。
package server_test

import (
	// 规范正文按实际发送的字节序列化，回执时刻按 RFC3339 解析后与落库值比较。
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	// 隔离库回读沿用系统身份，谓词直接取自生成的实体包。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/pkg/entgo/viewer"
)

// publishKindDone 是发布成功的日志标记，只用于失败信息和日志。
const publishKindDone = "发布成功"

// publishKindSeen 是可见待办的日志标记，把可见待办与允许空结果分开记录。
const publishKindSeen = "可见待办"

// publishForm 是一条发布路径及其在服务端固定的表单键。
type publishForm struct {
	path string // 复用各模块已有的路径常量，不含管理端前缀
	form string // 服务端为该入口固定的表单键
}

// publishReceipt 保存一份实际发布成功的原始正文、请求号和回执，供重放与回读核对。
type publishReceipt struct {
	form  publishForm     // 所属发布路径与表单
	key   string          // 该次发布的请求号
	raw   string          // 实际发布成功的原始正文
	reply acceptanceReply // 发布成功回执
}

// publishActors 汇总管理员、经办人和审批人的真实会话，全部指向同一处理器。
type publishActors struct {
	env      *approvalEnv       // 管理员夹具，含经办人与独立审批人
	admin    acceptanceClient   // 具备管理资格，可以发布
	business []acceptanceClient // 有效业务登录但无发布权限：经办人与审批人
	done     []publishReceipt   // 已实际发布的各表单
}

// publishCounts 是发布相关各表的一次性回读，循环内不再查库。
type publishCounts struct {
	rules    int   // 已发布的固定审批规则
	commands int   // 工作流受理记录
	events   int   // 账套内全部业务与审计事件，只记录不判定
	guard    int64 // 企业配置版本
}

// publishForms 按验收清单列出七条发布路径，路径常量与各模块用例共用。
func publishForms() []publishForm {
	return []publishForm{
		{approvalPath + "publish", "entry"}, {transferPath + "publish", "transfer"}, {exitPath + "publish", "exit"},
		{importPath + "history/publish", "history"}, {resolutionPath + "publish", "resolution"},
		{loanPath + "publish", "secondment"}, {termPath + "publish", "term"},
	}
}

// publishTarget 是七条路径共用的合法审批节点：指定同企业的独立审批人。
func publishTarget() object {
	return object{"mode": "PERSON", "personKey": "m2"}
}

// publishSetup 复用入职夹具：管理员有管理资格，经办人和审批人只有业务授权，三者均经真实登录。
func publishSetup(t *testing.T) *publishActors {
	t.Helper()
	env := approvalSetup(t)
	// 先证实两名业务身份的会话当前有效，随后的拒绝才归因于授权而不是登录失效。
	for _, f := range []*fixture{env.reader, env.checker} {
		f.call(t, "me", nil, 200)
	}
	// 三种身份各用独立的真实会话，令牌只保存在客户端内。
	business := []acceptanceClient{acceptanceLoopback(t, env.http, env.reader.token), acceptanceLoopback(t, env.http, env.checker.token)}
	return &publishActors{env: env, admin: acceptanceLoopback(t, env.http, env.token), business: business}
}

// reader 是只有经办授权的业务会话，没有任何审批或发布权限。
func (p *publishActors) reader() acceptanceClient { return p.business[0] }

// checker 是只有审批授权的业务会话，没有发布权限。
func (p *publishActors) checker() acceptanceClient { return p.business[1] }

// publishProbe 组成携带有效会话的回环请求，路径沿用各模块常量。
func publishProbe(path, body string) acceptanceProbe {
	return acceptanceProbe{method: http.MethodPost, path: "/admin/v1/" + path, body: body, session: acceptanceValid}
}

// publishEmpty 是允许空结果的预期：状态 200，不携带业务原因。
func publishEmpty() acceptanceSpec {
	return acceptanceOf("", http.StatusOK, "", acceptanceKindEmpty)
}

// publishDone 是发布成功的预期：状态 200，不携带业务原因。
func publishDone() acceptanceSpec {
	return acceptanceOf("", http.StatusOK, "", publishKindDone)
}

// legal 按最新配置版本组成本入口的完整合法正文，返回原始字节及其请求号。
func (p *publishActors) legal(t *testing.T) (string, string) {
	t.Helper()
	body := approvalRule(t, p.env.matchEnv, publishTarget())
	raw, err := json.Marshal(body)
	ensure(t, err)
	// 请求号只用于随后按请求号回读受理记录。
	return string(raw), body["change"].(object)["requestKey"].(string)
}

// refuse 让全部无发布权限的会话以同一正文请求，只能得到真实的授权拒绝。
func (p *publishActors) refuse(t *testing.T, path, body string) {
	t.Helper()
	probe := publishProbe(path, body)
	// 逐个业务身份核对，任何一类被放行或被当作解析错误都会立即失败。
	for _, c := range p.business {
		acceptanceWant(t, probe, c.send(t, probe), acceptanceDeny(body))
	}
}

// parsed 同一业务会话附带身份覆盖查询串时只是解析错误，不计作授权拒绝。
func (p *publishActors) parsed(t *testing.T, path, body string) {
	t.Helper()
	probe := publishProbe(path, body)
	probe.path += acceptanceOverride
	acceptanceWant(t, probe, p.reader().send(t, probe), acceptanceInvalid(""))
}

// publishSnapshot 各表只发一次查询；循环内的请求结束后统一回读。
func publishSnapshot(t *testing.T, a *approvalEnv) publishCounts {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	scope := hcmflowrule.BookID(a.book.ID)
	// 事件总数只用于日志，是否写入以规则、受理和配置版本判定。
	return publishCounts{rules: db.HcmFlowRule.Query().Where(scope).CountX(ctx),
		commands: db.HcmCommand.Query().Where(hcmcommand.BookID(a.book.ID)).CountX(ctx),
		events:   db.HcmEvent.Query().Where(hcmevent.BookID(a.book.ID)).CountX(ctx),
		guard:    db.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(a.book.TenantID))).OnlyX(ctx).Version}
}

// publishUnchanged 核对两次回读：规则、受理和配置版本完全不变；事件增量只记入日志。
func publishUnchanged(t *testing.T, before, after publishCounts) {
	t.Helper()
	// 任一业务表或配置版本有变化，说明被拒或只读的请求仍产生了写入。
	if before.rules != after.rules || before.commands != after.commands || before.guard != after.guard {
		t.Fatalf("期间产生业务写入：前 %+v 后 %+v", before, after)
	}
	// 拒绝是否留下审计事件属于审计实现，只记录增量，不作为拒绝成立的依据。
	t.Logf("规则 %d、受理 %d、配置版本 %d 均未变，事件增量 %d", after.rules, after.commands, after.guard, after.events-before.events)
}

// publishGrown 核对有权者发布后的变化：每个表单恰增一条规则、一条受理并推进一次配置版本。
func publishGrown(t *testing.T, before, after publishCounts, forms int) {
	t.Helper()
	// 规则、受理与配置版本必须与发布次数一一对应，重放不得计入。
	if after.rules != before.rules+forms || after.commands != before.commands+forms || after.guard != before.guard+int64(forms) {
		t.Fatalf("发布写入数量不符：前 %+v 后 %+v", before, after)
	}
}

// publishDocumented 核对七条路径都来自真实生成的 OpenAPI，且均声明为 POST。
func publishDocumented(t *testing.T) {
	t.Helper()
	routes := acceptanceRoutes(t, acceptanceSpecs())
	// 只在内存中比对路径与方法，不发起请求。
	for _, f := range publishForms() {
		i := slices.IndexFunc(routes, func(r acceptanceRoute) bool { return r.path == "/admin/v1/"+f.path })
		// 缺失或方法不符说明清单与真实契约脱节。
		if i < 0 || routes[i].method != http.MethodPost {
			t.Fatalf("发布路径 %s 未出现在真实 OpenAPI 或不是 POST", f.path)
		}
	}
}

// publishUserID 经本人查询取得真实账号编号，不沿用夹具内对编号的任何假定。
func publishUserID(t *testing.T, f *fixture) int64 {
	t.Helper()
	return int64(f.call(t, "me", nil, 200)["id"].(float64))
}

// publishMoment 解析回执中的 RFC3339 时刻，解析失败直接终止。
func publishMoment(t *testing.T, value any) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, fmt.Sprint(value))
	ensure(t, err)
	return at
}

// TestPERAcceptancePublishDeniedThenPublished 七条发布路径：无权者以完整合法正文被真实拒绝且零写入，有权者各发布一次，重放不再写入。
func TestPERAcceptancePublishDeniedThenPublished(t *testing.T) {
	p := publishSetup(t)
	publishDocumented(t)
	before := publishSnapshot(t, p.env)
	// 第一阶段只由无权者发布，此时库里没有任何规则，拒绝不得留下业务写入。
	publishDeniedOnly(t, p)
	publishUnchanged(t, before, publishSnapshot(t, p.env))
	// 第二阶段同一正文先被无权者拒绝，再由有权者发布，无权者重放仍被拒。
	publishInterleaved(t, p)
	// 第三阶段其余表单发布后配置版本已变，有权者以原正文重放仍只回读原规则。
	grown := publishSnapshot(t, p.env)
	p.publishReplayed(t)
	publishUnchanged(t, grown, publishSnapshot(t, p.env))
	publishStored(t, p)
}

// publishDeniedOnly 第一阶段只由无权者发布：七条路径各发完整合法正文，另发一次身份覆盖以区分解析错误。
func publishDeniedOnly(t *testing.T, p *publishActors) {
	t.Helper()
	// 循环内只发回环请求，数据库核对在循环结束后统一进行。
	for _, f := range publishForms() {
		body, _ := p.legal(t)
		p.refuse(t, f.path, body)
		p.parsed(t, f.path, body)
	}
}

// publishInterleaved 第二阶段逐个表单完成拒绝、发布与重放，并在循环外核对写入数量。
func publishInterleaved(t *testing.T, p *publishActors) {
	t.Helper()
	before := publishSnapshot(t, p.env)
	// 循环内只发回环请求，数据库核对在循环结束后统一进行。
	for _, f := range publishForms() {
		p.publishOnce(t, f)
	}
	publishGrown(t, before, publishSnapshot(t, p.env), len(publishForms()))
}

// publishOnce 单个表单的全过程只经回环 HTTP：正文先被两名无权者拒绝，管理员以同一正文发布并立即重放，无权者重放仍被拒。
func (p *publishActors) publishOnce(t *testing.T, f publishForm) {
	t.Helper()
	body, key := p.legal(t)
	probe, done := publishProbe(f.path, body), publishDone()
	// 无权者先以该正文发布。
	p.refuse(t, f.path, body)
	out := p.admin.send(t, probe)
	acceptanceWant(t, probe, out, done)
	// 有权者立即重放同一正文，只能回读同一发布版本。
	again := p.admin.send(t, probe)
	acceptanceWant(t, probe, again, done)
	publishSameRule(t, out, again)
	// 规则已存在后，无权者重放同一正文不得借原请求号读到规则。
	p.refuse(t, f.path, body)
	p.done = append(p.done, publishReceipt{form: f, key: key, raw: body, reply: out})
}

// publishReplayed 第三阶段由有权者以原正文重放：配置版本已变，仍只回读原规则。
func (p *publishActors) publishReplayed(t *testing.T) {
	t.Helper()
	// 循环内只发回环请求，是否新增写入由调用方在循环外核对。
	for _, r := range p.done {
		probe := publishProbe(r.form.path, r.raw)
		again := p.admin.send(t, probe)
		acceptanceWant(t, probe, again, publishDone())
		publishSameRule(t, r.reply, again)
	}
}

// publishSameRule 核对两次回执是同一条已发布规则：编号一致，业务、门店与指定人节点与所发正文一致。
func publishSameRule(t *testing.T, out, again acceptanceReply) {
	t.Helper()
	id, replay := fmt.Sprint(out.body["id"]), fmt.Sprint(again.body["id"])
	node, replayNode := publishNode(t, out), publishNode(t, again)
	// 编号必须是真实规则编号；任何一项不符都说明发布或重放结果偏离正文。
	if id == "" || id == "<nil>" || replay != id || out.body["business"] != "PER" || out.body["objectId"] != "a" {
		t.Fatalf("发布回执或重放编号不一致：%s / %s", id, replay)
	}
	if node["mode"] != "PERSON" || node["personKey"] != "m2" || replayNode["personKey"] != "m2" {
		t.Fatalf("发布节点与所发正文不一致：%v", node)
	}
}

// publishNode 取回执中唯一的审批节点，节点数不是一时直接终止。
func publishNode(t *testing.T, reply acceptanceReply) object {
	t.Helper()
	nodes, _ := reply.body["nodes"].([]any)
	// 正文只发了一个指定人节点，回执必须恰好对应。
	if len(nodes) != 1 {
		t.Fatalf("发布回执应恰好一个节点，实际 %d", len(nodes))
	}
	return nodes[0].(object)
}

// publishStored 全部发布与重放结束后一次回读：规则逐条对应回执且均由管理员发布，每个请求号恰有一条管理员受理。
func publishStored(t *testing.T, p *publishActors) {
	t.Helper()
	db, ctx := p.env.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmFlowRule.Query().Where(hcmflowrule.BookID(p.env.book.ID)).Order(ent.Asc(hcmflowrule.FieldID)).AllX(ctx)
	admin := publishUserID(t, p.env.fixture)
	// 行数必须等于本轮发布数，多出的行只能来自无权写入或重复发布。
	if len(rows) != len(p.done) {
		t.Fatalf("规则共 %d 条，预期 %d 条", len(rows), len(p.done))
	}
	publishRuleRows(t, p, rows, admin)
	publishCommands(t, p, admin)
}

// publishRuleRows 逐行核对规则：每个表单恰好一行，并与该表单的发布回执及管理员一致。
func publishRuleRows(t *testing.T, p *publishActors, rows []*ent.HcmFlowRule, admin int64) {
	t.Helper()
	seen := map[string]bool{}
	// 只在已读入内存的行上循环，不查库。
	for _, row := range rows {
		// 同一表单出现第二行即为重复发布。
		if seen[row.FormKey] {
			t.Fatalf("表单 %s 落库了第二条规则", row.FormKey)
		}
		seen[row.FormKey] = true
		publishRuleRow(t, p.receipt(t, row.FormKey), row, admin)
	}
}

// receipt 按表单键取出该表单实际发布的回执，找不到时直接终止。
func (p *publishActors) receipt(t *testing.T, form string) publishReceipt {
	t.Helper()
	// 只在内存中查找，不查库。
	for _, r := range p.done {
		if r.form.form == form {
			return r
		}
	}
	t.Fatalf("落库规则的表单 %s 不在本轮发布之内", form)
	return publishReceipt{}
}

// publishRuleRow 单条规则必须与该表单的发布回执一致，并由管理员发布到同一法人与门店。
func publishRuleRow(t *testing.T, r publishReceipt, row *ent.HcmFlowRule, admin int64) {
	t.Helper()
	// 编号、业务、法人、发布人和首发版本逐项对应。
	if fmt.Sprint(row.ID) != fmt.Sprint(r.reply.body["id"]) || row.BusinessCode != "PER" || row.CompanyKey != "co1" || row.PublishedBy != admin || row.RevisionNo != 1 {
		t.Fatalf("表单 %s 的规则与发布回执不一致", r.form.form)
	}
	// 门店范围只含所发正文里的目录对象。
	if string(row.ScopeSpec) != `["a"]` {
		t.Fatalf("表单 %s 的规则门店范围与正文不一致：%s", r.form.form, row.ScopeSpec)
	}
	// 有效窗口取自回执的 RFC3339 时刻，落库值必须与之相同。
	if !row.ValidFrom.Equal(publishMoment(t, r.reply.body["from"])) || !row.ValidUntil.Equal(publishMoment(t, r.reply.body["until"])) {
		t.Fatalf("表单 %s 的规则有效窗口与回执不一致", r.form.form)
	}
}

// publishKeys 汇总本轮全部请求号，只在内存中遍历。
func publishKeys(p *publishActors) []string {
	keys := make([]string, 0, len(p.done))
	// 逐个表单取出请求号。
	for _, r := range p.done {
		keys = append(keys, r.key)
	}
	return keys
}

// publishCommands 每个实际发布的请求号恰好有一条受理记录，且全部由管理员完成。
func publishCommands(t *testing.T, p *publishActors, admin int64) {
	t.Helper()
	keys := publishKeys(p)
	rows := p.env.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKeyIn(keys...)).AllX(viewer.NewSystemViewerContext(t.Context()))
	// 多出的行说明重放或无权者重复受理；任何一行不是管理员完成都说明写入归属错误。
	prefix := fmt.Sprintf("user:%d:member:", admin)
	for _, row := range rows {
		if !strings.HasPrefix(row.ActorKey, prefix) || row.Outcome != "COMPLETED" {
			t.Fatalf("请求号 %s 的受理归属或结果不符", row.RequestKey)
		}
	}
	// 行数必须与请求号一一对应。
	if len(rows) != len(keys) {
		t.Fatalf("受理共 %d 条，预期 %d 条", len(rows), len(keys))
	}
}
