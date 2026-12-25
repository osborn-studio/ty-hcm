// 0001 第三项与 P03：真实账号只改岗位或停用前后，任职、工资依据和人数回读一致，账号端确实变化。
// 复用 C39 的合成夹具（真实入职、真实开户与绑定），全部为隔离库内的合成数据。
// 选账工作区内旧用户目录页不允许切换账号状态，停用只经账号管理页和账号编辑器。
package server_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/pkg/entgo/viewer"
)

// inv0001Env 复用 C39 的真实入职与本人账号，另记工资预览所需的入职规格和预建的兼岗候选。
type inv0001Env struct {
	*c39Env             // 真实入职、本人账号及 C39 基线
	spec    object      // 入职规格：业务日、账套与公司
	extra   any         // 上级品牌下记录基线前建立的兼岗候选
	before  inv0001Read // 操作前的任职、工资依据与人数读数
}

// inv0001Read 一次回读的人事读数，任一项变化都会体现。
type inv0001Read struct {
	facts   c39Facts // 人员、雇佣、任职段、名额、属性及各表行数
	basis   string   // 全部任职核准依据行的来源、版本、事实与摘要
	counts  string   // 经办人名册页的人数、雇佣、任职段、总数与行数
	row     object   // 经办人名册页唯一一行的人事字段
	payroll any      // 经办人工资预览的统计、结论、问题与含摘要的首行
	posts   string   // 目录各岗位的编号、编码与编制人数
}

// TestPER0001AccountPositionKeepsPersonnel 用户页只改主岗、只改兼岗集合：任职、工资依据与人数不变，账号端确实变化。
func TestPER0001AccountPositionKeepsPersonnel(t *testing.T) {
	e := inv0001Prepare(t)
	inv0001SwapPrimary(t, e)
	inv0001AddPosition(t, e)
}

// TestPER0001AccountDisableKeepsPersonnel 账号管理页真实停用再启用：任职、工资依据与人数不变，账号端确实变化。
func TestPER0001AccountDisableKeepsPersonnel(t *testing.T) {
	e := inv0001Prepare(t)
	inv0001RejectDirectoryDisable(t, e)
	inv0001Disable(t, e)
	inv0001Enable(t, e)
}

// inv0001RejectDirectoryDisable 先证实通用目录不能绕过正式账号操作。
func inv0001RejectDirectoryDisable(t *testing.T, e *inv0001Env) {
	t.Helper()
	f := e.a.fixture
	before := memberEntry(t, f, "users", e.id)
	denied := f.putDirectory(t, fmt.Sprint("users/", e.id), dirUpdate(before, "status", "DISABLED"), 403)
	after := memberEntry(t, f, "users", e.id)
	// 身份有效，拒绝原因必须是目录越权，人员及账号状态均不得推进。
	if denied["reason"] != "DIRECTORY_FORBIDDEN" || after["status"] != "NORMAL" || !reflect.DeepEqual(before, after) {
		t.Fatal("目录启停旁路未被明确拒绝，或拒绝后用户资料发生变化")
	}
	inv0001Epoch(t, e, e.base.epoch)
	inv0001Same(t, e, "目录拒绝停用")
}

// TestPER0001AccountEditorDisableKeepsPersonnel 账号编辑器以身份动作真实停用再启用：任职、工资依据与人数不变，账号端确实变化。
func TestPER0001AccountEditorDisableKeepsPersonnel(t *testing.T) {
	e := inv0001Prepare(t)
	inv0001EditorOff(t, e)
	inv0001EditorOn(t, e)
}

// inv0001Prepare 复用既有合成夹具：带工资预览资格的真实入职，再为同一人员开立并绑定真实账号。
func inv0001Prepare(t *testing.T) *inv0001Env {
	t.Helper()
	a, spec := livePayrollRoster(t)
	e := &inv0001Env{c39Env: &c39Env{a: a, day: spec["arrivalDate"]}, spec: spec}
	c39DirectoryOf(t, e.c39Env)
	// 兼岗候选在记录基线前建立，之后每一步只改动账号本身。
	data := object{"name": "巡检", "code": "INSPECT", "orgUnitId": e.brandA, "type": "REGULAR", "status": "ON"}
	e.extra = e.a.call(t, "positions", orgRequest(data), 200)["id"]
	c39Open(t, e.c39Env)
	c39Enter(t, e.c39Env)
	c39Record(t, e.c39Env)
	e.before = inv0001ReadOf(t, e)
	return e
}

// inv0001ReadOf 由经办人和隔离库回读任职、工资依据与人数，不使用本人账号的会话。
func inv0001ReadOf(t *testing.T, e *inv0001Env) inv0001Read {
	t.Helper()
	counts, row := inv0001Roster(t, e.a.reader, e.day)
	return inv0001Read{facts: c39FactsOf(t, e.a), basis: inv0001Basis(t, e.a), counts: counts, row: row,
		payroll: inv0001Payroll(t, e), posts: inv0001Posts(t, e.a.fixture)}
}

// inv0001Same 核对一步操作后的任职、工资依据与人数与操作前完全一致。
func inv0001Same(t *testing.T, e *inv0001Env, step string) {
	t.Helper()
	if got := inv0001ReadOf(t, e); !reflect.DeepEqual(got, e.before) {
		t.Fatalf("%s 后任职、核准依据、名册、工资预览或编制发生变化", step)
	}
}

// inv0001Roster 经办人读取业务日名册页，返回人数统计与唯一一行的人事字段。
func inv0001Roster(t *testing.T, f *fixture, day any) (string, object) {
	t.Helper()
	page := rosterQuery(t, f, object{"day": day})
	counts := fmt.Sprint(page["people"], page["employments"], page["segments"], page["total"], sizeOf(page["items"]))
	// 人数只能来自正式生效事实：1 人、1 份雇佣、1 段任职。
	if counts != "1 1 1 1 1" {
		t.Fatalf("名册统计不再是 1 人、1 份雇佣、1 段任职：%s", counts)
	}
	return counts, c39RosterFacts(oneRoster(t, page))
}

// inv0001Basis 按固定顺序汇总全部任职核准依据行，任一行的来源、版本、事实或摘要被改写都会体现。
func inv0001Basis(t *testing.T, a *approvalEnv) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 按类型、对象和主键升序读取，回读顺序与写入顺序无关。
	rows := db.HcmPerBasis.Query().Order(ent.Asc(hcmperbasis.FieldKind), ent.Asc(hcmperbasis.FieldObjectKey), ent.Asc(hcmperbasis.FieldID)).AllX(ctx)
	// 真实入职归档 11 行依据，数量不符说明依据被增删。
	if len(rows) != 11 {
		t.Fatalf("任职核准依据应为入职归档的 11 行，实际 %d", len(rows))
	}
	lines := make([]string, 0, len(rows))
	// 逐行列出归属、来源、版本、凭据、事实与摘要，在内存中拼接。
	for _, r := range rows {
		lines = append(lines, fmt.Sprint(r.ID, r.SegmentID, r.Kind, r.ObjectKey, r.SourceKey, r.SourceVersion, r.Evidence, r.Digest,
			string(r.Facts), r.OriginBookID, r.RevisionID, c39Moment(r.ValidFrom), c39Stamp(r.ValidUntil), c39Value(r.ReplacedBy)))
	}
	return strings.Join(lines, "|")
}

// inv0001Payroll 经办人经真实路由读取工资预览，返回人数统计、可采用结论、问题与含摘要的首行。
func inv0001Payroll(t *testing.T, e *inv0001Env) object {
	t.Helper()
	reply := payrollPreview(t, e.a.reader, payrollQuery(e.spec), 200)
	out := object{}
	// 快照每次请求独立生成，只保留稳定字段。
	for _, key := range []string{"people", "employments", "segments", "payable", "rows", "eligible", "issues"} {
		out[key] = reply[key]
	}
	out["row"] = oneRoster(t, reply)
	return out
}

// inv0001Posts 读取全部目录岗位的编号、编码与编制人数并排序，账号岗位变更不得改写任一岗位编制。
func inv0001Posts(t *testing.T, f *fixture) string {
	t.Helper()
	items := f.call(t, "positions?all=true", nil, 200)["items"].([]any)
	lines := make([]string, 0, len(items))
	// 每个岗位只取编号、编码和编制。
	for _, raw := range items {
		row := raw.(object)
		lines = append(lines, fmt.Sprint(row["id"], row["code"], row["headcount"]))
	}
	slices.Sort(lines)
	return strings.Join(lines, "|")
}

// swappedWant 只改主岗后的预期：组织、兼岗集合与角色不变，主岗换成上级品牌的兼岗候选。
func (e *inv0001Env) swappedWant() c39Want {
	return c39Want{orgs: []uint32{e.brandA, e.store}, posts: []uint32{c39ID(e.post), c39ID(e.manager)}, primary: c39ID(e.manager),
		roles: e.openedRoles(), entry: true}
}

// addedWant 只改兼岗集合后的预期：新增巡检岗，主岗、组织与角色保持不变。
func (e *inv0001Env) addedWant() c39Want {
	want := e.swappedWant()
	want.posts = []uint32{c39ID(e.post), c39ID(e.manager), c39ID(e.extra)}
	return want
}

// savePosition 通过单字段掩码写入，按编号回查并核对目录版本。
func (e *inv0001Env) savePosition(t *testing.T, row object, field string, value any) object {
	t.Helper()
	f := e.a.fixture
	receipt := f.putDirectory(t, fmt.Sprint("users/", e.id), dirUpdate(row, field, value), 200)
	saved := memberEntry(t, f, "users", e.id)
	version, ok := receipt["version"].(string)
	// 更新回执只含目标编号和审计版本，业务字段由独立查询断言。
	if receipt["id"] != e.id || !ok || version == "" || version == row["version"] || version != saved["version"] {
		t.Fatal("更新回执与用户回读的编号或版本不一致")
	}
	return saved
}

// inv0001SwapPrimary 掩码只含主岗：原兼岗改为主岗，组织、兼岗集合与角色均不提交。
func inv0001SwapPrimary(t *testing.T, e *inv0001Env) {
	t.Helper()
	f := e.a.fixture
	before, row := c39MemberRows(t, e.c39Env), memberEntry(t, f, "users", e.id)
	saved := e.savePosition(t, row, "primaryPositionId", e.manager)
	after := c39MemberRows(t, e.c39Env)
	// 账号端确实变化：用户页与成员表的主岗都由任职岗位换成兼岗候选，版本推进。
	if saved["primaryPositionId"] != e.manager || saved["version"] == row["version"] || after.primary != c39ID(e.manager) || before.primary == after.primary {
		t.Fatal("主岗切换后用户目录、版本或成员表未按预期变化")
	}
	inv0001Same(t, e, "只改主岗")
	c39Check(t, e.c39Env, e.swappedWant())
	t.Log("0001 只改主岗通过：用户页与成员表主岗已切换，任职、工资依据与人数未变")
}

// inv0001AddPosition 掩码只含兼岗集合：加入预建的巡检岗，主岗、组织与角色均不提交。
func inv0001AddPosition(t *testing.T, e *inv0001Env) {
	t.Helper()
	f := e.a.fixture
	row := memberEntry(t, f, "users", e.id)
	before := len(row["positionIds"].([]any))
	ids := append(c39Copy(row["positionIds"]), e.extra)
	saved := e.savePosition(t, row, "positionIds", ids)
	after := c39MemberRows(t, e.c39Env)
	// 账号端确实变化：用户页与成员表的岗位都多出一个，主岗保持上一步的值，版本推进。
	want := c39Sorted([]uint32{c39ID(e.post), c39ID(e.manager), c39ID(e.extra)})
	if saved["version"] == row["version"] || len(saved["positionIds"].([]any)) != before+1 || !slices.Equal(after.posts, want) || after.primary != c39ID(e.manager) {
		t.Fatal("兼岗集合变更后用户目录、版本或成员表未按预期变化")
	}
	inv0001Same(t, e, "只改兼岗集合")
	c39Check(t, e.c39Env, e.addedWant())
	t.Log("0001 只改兼岗集合通过：用户页与成员表岗位已增加，任职、工资依据与人数未变")
}

// inv0001Disable 经账号管理页预览并确认停用本人账号：回执即为停用，再复用统一的停用核对。
func inv0001Disable(t *testing.T, e *inv0001Env) {
	t.Helper()
	f := e.a.fixture
	row := detail(t, f, object{"id": e.id})
	e.owner.call(t, "me", nil, 200)
	receipt := f.call(t, changePath, confirmInput(t, f, actionInput(row, "DISABLE")), 200)
	// 账号端确实变化：受理回执即为停用。
	if receipt["status"] != "DISABLED" || receipt["id"] != e.id || receipt["version"] != fmt.Sprint(e.base.epoch+1) {
		t.Fatal("账号管理页停用回执的编号或状态不符")
	}
	inv0001AccountOff(t, e, "账号管理页停用")
}

// inv0001Enable 经账号管理页预览并确认重新启用：回执即为正常，再复用统一的启用核对。
func inv0001Enable(t *testing.T, e *inv0001Env) {
	t.Helper()
	f := e.a.fixture
	row := detail(t, f, object{"id": e.id})
	receipt := f.call(t, changePath, confirmInput(t, f, actionInput(row, "ENABLE")), 200)
	// 账号端确实变化：受理回执即为正常。
	if receipt["status"] != "NORMAL" || receipt["id"] != e.id || receipt["version"] != fmt.Sprint(e.base.epoch+2) {
		t.Fatal("账号管理页启用回执的编号或状态不符")
	}
	inv0001AccountOn(t, e, "账号管理页重新启用")
}

// inv0001EditorOff 账号编辑器以身份动作停用本人账号，随后复用统一的停用核对。
func inv0001EditorOff(t *testing.T, e *inv0001Env) {
	t.Helper()
	e.owner.call(t, "me", nil, 200)
	e.checkAction(t, "DISABLE", "DISABLED")
	inv0001AccountOff(t, e, "账号编辑器停用")
}

// inv0001EditorOn 账号编辑器以身份动作重新启用本人账号，随后复用统一的启用核对。
func inv0001EditorOn(t *testing.T, e *inv0001Env) {
	t.Helper()
	e.checkAction(t, "ENABLE", "NORMAL")
	inv0001AccountOn(t, e, "账号编辑器重新启用")
}

// checkAction 分别核对编辑器预览中的动作与目标状态、确认回执中的用户编号和目录版本。
func (e *inv0001Env) checkAction(t *testing.T, action, status string) {
	t.Helper()
	preview, receipt := editorAction(t, e.a.fixture, e.id, action)
	impact, ok := preview["identity"].(object)
	// 预览必须明确对应原动作，不能仅凭 HTTP 成功认定启停。
	if !ok || impact["action"] != action || impact["status"] != status {
		t.Fatalf("账号编辑器%s预览异常", action)
	}
	// 版本是十进制字符串，与另行核对的身份失效代次分开。
	if version, ok := receipt["version"].(string); receipt["id"] != e.id || !ok || version == "" {
		t.Fatalf("账号编辑器%s回执异常", action)
	}
}

// inv0001AccountOff 核对停用确实生效：账号页为停用、失效代次推进一次、登录与旧会话被拒，人事读数与人员关联不变。
func inv0001AccountOff(t *testing.T, e *inv0001Env, step string) {
	t.Helper()
	view := detail(t, e.a.fixture, object{"id": e.id})
	// 账号端确实变化：账号页为停用，失效代次恰好推进一次，人员关联保留。
	if view["status"] != "DISABLED" || view["version"] != fmt.Sprint(e.base.epoch+1) || view["personKey"] != e.key {
		t.Fatalf("%s 未生效或改动了人员关联", step)
	}
	inv0001Epoch(t, e, e.base.epoch+1)
	// 旧会话与重新登录均被拒绝。
	e.owner.call(t, "me", nil, 401)
	e.a.call(t, "login", e.login, 401)
	inv0001Same(t, e, step)
	t.Logf("%s 通过：账号已停用且无法登录，任职、工资依据与人数未变", step)
}

// inv0001AccountOn 核对重新启用：账号页为正常、失效代次再推进一次、登录恢复且人员关联保留，人事读数仍与操作前一致。
func inv0001AccountOn(t *testing.T, e *inv0001Env, step string) {
	t.Helper()
	view := detail(t, e.a.fixture, object{"id": e.id})
	// 账号端确实变化：状态恢复为正常，失效代次再推进一次，人员关联保留。
	if view["status"] != "NORMAL" || view["version"] != fmt.Sprint(e.base.epoch+2) || view["personKey"] != e.key {
		t.Fatalf("%s 后账号状态、版本或人员关联异常", step)
	}
	inv0001Epoch(t, e, e.base.epoch+2)
	e.a.call(t, "login", e.login, 200)
	inv0001Same(t, e, step)
	t.Logf("%s 通过：账号恢复登录，任职、工资依据与人数未变", step)
}

// inv0001Epoch 回读账号失效代次：停用和启用各推进一次。
func inv0001Epoch(t *testing.T, e *inv0001Env, want int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	if got := e.a.db.Client.HcmAccountEpoch.GetX(ctx, int64(e.id.(float64))).Version; got != want {
		t.Fatalf("账号失效代次应为 %d，实际 %d", want, got)
	}
}
