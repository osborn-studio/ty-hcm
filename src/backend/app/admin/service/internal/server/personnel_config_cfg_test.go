// 配置命令从受控文件入口核验平台身份，业务读取另经现有 HTTP 路由。
package server_test

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/roles"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"crypto/rand"

	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perconfig"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// cfgAccount 是测试中已绑定自然人的平台登录账号和已知口令。
type cfgAccount struct {
	name   string // 登录名
	secret string // 已知测试口令
}

// cli 通过配置命令入口读取文件与管道口令，返回解析后的 JSON 回执。
func (a *approvalEnv) cli(t *testing.T, acc cfgAccount, input map[string]any) (map[string]any, error) {
	t.Helper()
	raw, err := json.Marshal(input)
	ensure(t, err)
	// 命令内容只放在本测试私有文件。
	path := filepath.Join(t.TempDir(), "config.json")
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_PER_CONFIG_FILE", path)
	inR, inW, err := os.Pipe()
	ensure(t, err)
	_, err = inW.WriteString(acc.secret + "\n")
	ensure(t, err)
	ensure(t, inW.Close())
	// 输出写入临时文件后解析 JSON。
	outFile, err := os.CreateTemp(t.TempDir(), "config-out-*.json")
	ensure(t, err)
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outFile
	runErr := perconfig.RunFromEnv(t.Context(), a.db.Client)
	os.Stdin, os.Stdout = oldIn, oldOut
	ensure(t, inR.Close())
	return cfgReadOutput(t, outFile, runErr, acc.secret)
}

// cfgReadOutput 恢复输出文件并解析成功回执，失败只返回错误。
func cfgReadOutput(t *testing.T, outFile *os.File, runErr error, secret string) (map[string]any, error) {
	t.Helper()
	_, err := outFile.Seek(0, 0)
	ensure(t, err)
	raw, _ := os.ReadFile(outFile.Name())
	ensure(t, outFile.Close())
	if runErr != nil {
		return nil, runErr
	}
	// 命令输出不得包含登录口令。
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatal("配置命令输出包含口令")
	}
	var got map[string]any
	ensure(t, json.Unmarshal(raw, &got))
	return got, nil
}

// setLogin 将合成成员口令改为本测试已知值，不改变其他身份字段。
func (a *approvalEnv) setLogin(t *testing.T, acc cfgAccount) {
	t.Helper()
	hash, err := password.NewBCryptCrypto().Encrypt(acc.secret)
	ensure(t, err)
	ctx := viewer.NewSystemViewerContext(t.Context())
	_, err = a.db.Client.UserCredential.Update().Where(usercredential.TenantID(1), usercredential.IdentifierEQ(acc.name)).
		SetCredential(hash).Save(ctx)
	ensure(t, err)
}

// userID 按登录名读取账号编号，供目录直授使用。
func (a *approvalEnv) userID(t *testing.T, name string) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return int64(a.db.Client.User.Query().Where(user.UsernameEQ(name)).OnlyIDX(ctx))
}

// cfgSubmitInput 将准备命令转换为受控配置文件对象。
func cfgSubmitInput(username string, bookID int64, q directory.PolicyCommand) map[string]any {
	d := q.Draft
	draft := map[string]any{"kind": d.Kind, "key": d.Key, "revision": fmt.Sprint(d.Revision), "from": d.From, "proof": d.Proof, "spec": json.RawMessage(d.Spec)}
	// 有限期规则才写截止日。
	if d.Until != "" {
		draft["until"] = d.Until
	}
	return map[string]any{"operation": "submit", "username": username, "bookId": fmt.Sprint(bookID), "requestKey": q.Request, "draft": draft}
}

// cfgDecisionArg 描述核对、作废或拒绝时正在审阅的待核版本。
type cfgDecisionArg struct {
	op       string         // confirm、void 或 decline
	request  string         // 原请求号，空则随机
	pending  map[string]any // 查看回执中的待核版本
	previous int64          // 作废时的前版原号
}

// cfgDecisionInput 从查看回执的待核版本构造决定文件，锁定已核对的原号和摘要。
func cfgDecisionInput(username string, bookID int64, arg cfgDecisionArg) map[string]any {
	d := map[string]any{"policyId": fmt.Sprint(arg.pending["policyId"]), "kind": arg.pending["kind"], "key": arg.pending["key"],
		"revision": fmt.Sprint(arg.pending["revision"]), "version": fmt.Sprint(arg.pending["version"]), "digest": arg.pending["digest"]}
	// 仅作废时带前版原号，拒绝使用显式标记。
	if arg.op == "void" {
		d["void"], d["previous"] = true, fmt.Sprint(arg.previous)
	}
	if arg.op == "decline" {
		d["decline"] = true
	}
	request := arg.request
	if request == "" {
		request = rand.Text()
	}
	return map[string]any{"operation": arg.op, "username": username, "bookId": fmt.Sprint(bookID), "requestKey": request, "decision": d}
}

// view 通过配置命令查看一个政策原号。
func (a *approvalEnv) view(t *testing.T, acc cfgAccount, policyID any) map[string]any {
	t.Helper()
	got, err := a.cli(t, acc, map[string]any{"operation": "view", "username": acc.name,
		"bookId": fmt.Sprint(a.book.ID), "target": map[string]any{"policyId": fmt.Sprint(policyID)}})
	ensure(t, err)
	return got
}

// submit 通过配置命令入口准备一份规则。
func (a *approvalEnv) submit(t *testing.T, acc cfgAccount, q directory.PolicyCommand) map[string]any {
	t.Helper()
	got, err := a.cli(t, acc, cfgSubmitInput(acc.name, a.book.ID, q))
	ensure(t, err)
	return got
}

// decide 通过配置命令入口提交核对、作废或拒绝。
func (a *approvalEnv) decide(t *testing.T, acc cfgAccount, arg cfgDecisionArg) (map[string]any, error) {
	t.Helper()
	return a.cli(t, acc, cfgDecisionInput(acc.name, a.book.ID, arg))
}

// cfgPending 取查看回执中的待核版本。
func cfgPending(t *testing.T, got map[string]any) map[string]any {
	t.Helper()
	pending, ok := got["pending"].(object)
	if !ok {
		t.Fatalf("查看回执缺少待核版本：%v", got)
	}
	return pending
}

// cfgJSON 将回执片段编码为稳定文本，用于断言字段和列表内容。
func cfgJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	ensure(t, err)
	return string(raw)
}

// parseID 将回执中的十进制文本编号转换为整数。
func parseID(t *testing.T, value any) int64 {
	t.Helper()
	var id int64
	if _, err := fmt.Sscan(fmt.Sprint(value), &id); err != nil || id <= 0 {
		t.Fatalf("编号无效：%v", value)
	}
	return id
}

// cfgStdAccounts 准备已知口令的准备人、核对人和仅有名册权限的账号。
func cfgStdAccounts(t *testing.T, a *approvalEnv) (cfgAccount, cfgAccount, cfgAccount) {
	t.Helper()
	maker := cfgAccount{"unified_member", "maker-secret-001"}
	checker := cfgAccount{"independent_checker", "checker-secret-002"}
	loginOnly := cfgAccount{"approval_agent", "login-secret-003"}
	a.setLogin(t, maker)
	a.setLogin(t, checker)
	_ = a.approvalAgent(t)
	a.setLogin(t, loginOnly)
	// 以无关名册授权取得真实选账资格，不能让认证失败冒充配置拒绝。
	perDirect(t, a.fixture, float64(a.userID(t, loginOnly.name)), "roster")
	return maker, checker, loginOnly
}

// TestPERConfigCLITemplateLifecycle 从命令入口完成提交、查看、自核拒绝、登录限制和重试。
func TestPERConfigCLITemplateLifecycle(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	maker, checker, loginOnly := cfgStdAccounts(t, a)
	// 准备人同时持核对权时，自己核对仍须按同一自然人拒绝。
	perDirect(t, a.fixture, float64(a.userID(t, maker.name)), per.ConfigConfirm)
	firstIn := cfgSubmitInput(maker.name, a.book.ID, configDraft11(t, a))
	id1 := fmt.Sprint(cfgFirstSubmit(t, a, maker, firstIn)["policyId"])
	pending := cfgPending(t, a.view(t, checker, id1))
	a.assertDenied(t, maker, pending, "同一自然人核对自己准备的规则")
	a.assertDenied(t, loginOnly, pending, "仅有名册权限的账号取得核对权")
	a.confirmFirst(t, checker, pending)
	a.replay(t, maker, firstIn, id1)
	assertLoginOnlyViewDenied(t, a, loginOnly, id1)
}

// assertDenied 确认无核对资格或自核时命令返回错误。
func (a *approvalEnv) assertDenied(t *testing.T, acc cfgAccount, pending map[string]any, reason string) {
	t.Helper()
	if _, err := a.decide(t, acc, cfgDecisionArg{op: "confirm", pending: pending}); !errors.Is(err, roles.ErrForbidden) {
		t.Errorf("%s，预期配置授权拒绝，得到 %v", reason, err)
	}
}

// assertLoginOnlyViewDenied 仅有名册权限的账号不能查看配置内容。
func assertLoginOnlyViewDenied(t *testing.T, a *approvalEnv, acc cfgAccount, id string) {
	t.Helper()
	_, err := a.cli(t, acc, map[string]any{"operation": "view", "username": acc.name,
		"bookId": fmt.Sprint(a.book.ID), "target": map[string]any{"policyId": id}})
	if !errors.Is(err, roles.ErrForbidden) {
		t.Fatalf("查看未进入配置授权拒绝，得到 %v", err)
	}
}

// cfgFirstSubmit 核对首版准备回执并确认待核字段。
func cfgFirstSubmit(t *testing.T, a *approvalEnv, maker cfgAccount, firstIn map[string]any) map[string]any {
	t.Helper()
	got, err := a.cli(t, maker, firstIn)
	ensure(t, err)
	if got["result"] != "ACCEPTED" || got["policyId"] == "" {
		t.Fatalf("准备回执缺少受理号：%v", got)
	}
	return got
}

// confirmFirst 核对首版并验证当前版本生效。
func (a *approvalEnv) confirmFirst(t *testing.T, checker cfgAccount, pending map[string]any) {
	t.Helper()
	confirmed, err := a.decide(t, checker, cfgDecisionArg{op: "confirm", pending: pending, previous: 0})
	ensure(t, err)
	id1 := fmt.Sprint(pending["policyId"])
	if fmt.Sprint(confirmed["policyId"]) != id1 {
		t.Fatal("核对回执原号不符")
	}
	// 首版没有前版，差异基准应为空。
	view := a.view(t, checker, id1)
	if view["diffBase"] != "NONE" || view["current"] == nil {
		t.Fatalf("首版核对后状态错误：%v", view)
	}
}

// replay 重放同一准备请求只返回原号且不新增命令。
func (a *approvalEnv) replay(t *testing.T, maker cfgAccount, firstIn map[string]any, id1 string) {
	t.Helper()
	replay, err := a.cli(t, maker, firstIn)
	ensure(t, err)
	if fmt.Sprint(replay["policyId"]) != id1 {
		t.Fatal("重试更换受理原号")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 准备和核对各只写入一条命令。
	if a.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_CONFIG_LOAD")).CountX(ctx) != 1 ||
		a.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_CONFIG_CONFIRM")).CountX(ctx) != 1 {
		t.Fatal("重复准备或核对写入了命令")
	}
	// 回执与事件里都不保存口令或登录名。
	for _, row := range a.db.Client.HcmCommand.Query().AllX(ctx) {
		if strings.Contains(row.RequestDigest+row.RequestKey+row.ObjectKey, maker.secret) || strings.Contains(row.RequestDigest, maker.name) {
			t.Fatal("命令历史保存了登录名或口令")
		}
	}
}

// cfgReplaceCase 描述同日换版的新版本内容和待作废前版。
type cfgReplaceCase struct {
	prior   any      // 被作废前版原号
	rev     int64    // 新修订号
	columns []string // 模板列
}

// replace 同日提交并作废前版，校验差异和两版状态。
func (a *approvalEnv) replace(t *testing.T, maker, checker cfgAccount, c cfgReplaceCase) string {
	t.Helper()
	second := cfgTemplateDraft(t, a, c.rev, c.columns)
	submitted, err := a.cli(t, maker, cfgSubmitInput(maker.name, a.book.ID, second))
	ensure(t, err)
	// 新版必须先查看差异，再带明确前版作废旧版。
	id2 := fmt.Sprint(submitted["policyId"])
	view := a.view(t, checker, id2)
	pending := cfgPending(t, view)
	if view["diffBase"] != "CURRENT" || !strings.Contains(cfgJSON(t, view["diff"]), "columns[1]") {
		t.Fatalf("核对前未显示与当前有效版的差异：%v", view)
	}
	// 作废必须明确指向被替换的前版原号。
	voided, err := a.decide(t, checker, cfgDecisionArg{op: "void", pending: pending, previous: parseID(t, c.prior)})
	ensure(t, err)
	if fmt.Sprint(voided["policyId"]) != id2 {
		t.Fatal("同日换版回执原号不符")
	}
	// 旧版应为作废，新版应为已核。
	after := a.view(t, checker, id2)
	if !strings.Contains(cfgJSON(t, after["versions"]), "VOIDED") || !strings.Contains(cfgJSON(t, after["current"]), `"state":"CONFIRMED"`) {
		t.Fatalf("旧版未作废或新版未生效：%v", after)
	}
	return id2
}

// cfgTemplateDraft 构造指定修订的模板准备命令。
func cfgTemplateDraft(t *testing.T, a *approvalEnv, revision int64, columns []string) directory.PolicyCommand {
	t.Helper()
	draft := configDraft11(t, a)
	draft.Draft.Revision, draft.Draft.From = revision, "2028-01-01"
	spec := map[string]any{"schemaVersion": 1, "subtype": "ENTRY", "companyKey": "co1", "bookScope": []int64{a.book.ID}, "orgScope": []int64{4001},
		"zone": a.book.TimeZone, "business": "PER", "basis": "B", "columns": columns, "checkVersion": 1, "signature": strings.Repeat("a", 64)}
	raw, err := json.Marshal(spec)
	ensure(t, err)
	draft.Draft.Spec = raw
	return draft
}

// TestPERConfigCLISameDayVoid 同日作废未采用版后可再次换版，旧版保持作废。
func TestPERConfigCLISameDayVoid(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	maker, checker, _ := cfgStdAccounts(t, a)
	id1 := fmt.Sprint(a.submit(t, maker, configDraft11(t, a))["policyId"])
	pending := cfgPending(t, a.view(t, checker, id1))
	_, err := a.decide(t, checker, cfgDecisionArg{op: "confirm", pending: pending})
	ensure(t, err)
	id2 := a.replace(t, maker, checker, cfgReplaceCase{prior: id1, rev: 2, columns: []string{"name", "company"}})
	id3 := a.replace(t, maker, checker, cfgReplaceCase{prior: id2, rev: 3, columns: []string{"name"}})
	final := a.view(t, checker, id3)
	if !strings.Contains(cfgJSON(t, final["current"]), `"revision":"3"`) || strings.Count(cfgJSON(t, final["versions"]), `"state":"VOIDED"`) != 2 {
		t.Fatalf("同日连续换版状态错误：%v", final)
	}
}

// TestPERConfigCLIDecline 拒绝待核版本后不改变生效版，且可重新提交新修订。
func TestPERConfigCLIDecline(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	maker, checker, _ := cfgStdAccounts(t, a)
	id1 := fmt.Sprint(a.submit(t, maker, configDraft11(t, a))["policyId"])
	pending := cfgPending(t, a.view(t, checker, id1))
	_, err := a.decide(t, checker, cfgDecisionArg{op: "decline", pending: pending})
	ensure(t, err)
	// 拒绝后该版本不再待核，且没有进入生效版本。
	view := a.view(t, checker, id1)
	if view["pending"] != nil || view["current"] != nil || !strings.Contains(cfgJSON(t, view["selected"]), `"state":"DECLINED"`) {
		t.Fatalf("拒绝后状态错误：%v", view)
	}
}

// cfgApprovalFixture 准备审批规则测试所需账号和口令。
func cfgApprovalFixture(t *testing.T, prefix string) (*approvalEnv, cfgAccount, cfgAccount) {
	t.Helper()
	a := ruleOffice11(t)
	maker := cfgAccount{"unified_member", prefix + "-maker"}
	checker := cfgAccount{"independent_checker", prefix + "-checker"}
	a.setLogin(t, maker)
	a.setLogin(t, checker)
	return a, maker, checker
}

// ruleView 准备审批规则并返回核对前的查看回执。
func (a *approvalEnv) ruleView(t *testing.T, maker, checker cfgAccount, person string) (string, map[string]any) {
	t.Helper()
	q := routeDraft11(t, a, object{"mode": "PERSON", "personKey": person})
	id := fmt.Sprint(a.submit(t, maker, q)["policyId"])
	return id, a.view(t, checker, id)
}

// TestPERConfigCLIApprovalTwoPeople 两人可办并展示替补提醒，核对前后业务读取状态不同。
func TestPERConfigCLIApprovalTwoPeople(t *testing.T) {
	a, maker, checker := cfgApprovalFixture(t, "011")
	_, view := a.ruleView(t, maker, checker, "m2")
	pending := cfgPending(t, view)
	if pending["company"] != "co1" || !strings.Contains(cfgJSON(t, pending["staffing"]), `"eligible":1`) ||
		!strings.Contains(cfgJSON(t, pending["staffing"]), "PER_POLICY_NO_BACKUP") {
		t.Fatalf("未展示公司逐步候选人数或提醒：%v", pending)
	}
	cfgRulesBeforeConfirm(t, a)
	confirmed, err := a.decide(t, checker, cfgDecisionArg{op: "confirm", pending: pending})
	ensure(t, err)
	if !strings.Contains(cfgJSON(t, confirmed["warnings"]), "PER_POLICY_NO_BACKUP") {
		t.Fatalf("核准回执缺少替补提醒：%v", confirmed)
	}
	cfgRulesAfterConfirm(t, a)
}

// cfgRulesBeforeConfirm 核对前待核规则未进入业务规则列表。
func cfgRulesBeforeConfirm(t *testing.T, a *approvalEnv) {
	t.Helper()
	before := a.call(t, approvalPath+"rules", object{}, 200)
	if len(before["rules"].([]any)) != 0 || !strings.Contains(cfgJSON(t, before["reviews"]), `"state":"REQUESTED"`) {
		t.Fatalf("未核对的规则已可被业务读取：%v", before)
	}
}

// cfgRulesAfterConfirm 核对后规则进入业务列表且只出现一条。
func cfgRulesAfterConfirm(t *testing.T, a *approvalEnv) {
	t.Helper()
	after := a.call(t, approvalPath+"rules", object{}, 200)
	rules, _ := after["rules"].([]any)
	if len(rules) != 1 || rules[0].(object)["objectId"] != "a" || !strings.Contains(cfgJSON(t, after["reviews"]), `"state":"CONFIRMED"`) {
		t.Fatalf("核对后的规则未进入业务读取：%v", after)
	}
}

// TestPERConfigCLIApprovalEmptyStep 单步无人时拒绝启用。
func TestPERConfigCLIApprovalEmptyStep(t *testing.T) {
	a, maker, checker := cfgApprovalFixture(t, "021")
	_, view := a.ruleView(t, maker, checker, "m1")
	pending := cfgPending(t, view)
	if !strings.Contains(cfgJSON(t, pending["staffing"]), `"eligible":0`) || !strings.Contains(cfgJSON(t, pending["staffing"]), `"canEnable":false`) {
		t.Fatalf("未展示零候选步骤或禁用结论：%v", pending)
	}
	if _, err := a.decide(t, checker, cfgDecisionArg{op: "confirm", pending: pending}); err == nil {
		t.Fatal("某一步没有任何合格人仍启用")
	}
}

// TestPERConfigCLIApprovalFewPeople 人数不足只提醒，不拒绝启用。
func TestPERConfigCLIApprovalFewPeople(t *testing.T) {
	a, maker, checker := cfgApprovalFixture(t, "031")
	perDirect(t, a.fixture, float64(a.userID(t, maker.name)), "approve")
	_, view := a.ruleView(t, maker, checker, "m1")
	pending := cfgPending(t, view)
	if !strings.Contains(cfgJSON(t, pending["staffing"]), `"eligible":1`) || !strings.Contains(cfgJSON(t, pending["staffing"]), "PER_POLICY_TOO_FEW_PEOPLE") {
		t.Fatalf("人数不足提醒缺失：%v", pending)
	}
	confirmed, err := a.decide(t, checker, cfgDecisionArg{op: "confirm", pending: pending})
	ensure(t, err)
	if !strings.Contains(cfgJSON(t, confirmed["warnings"]), "PER_POLICY_TOO_FEW_PEOPLE") {
		t.Fatalf("人数不足应只提醒而非拒绝：%v", confirmed)
	}
}

// TestPERConfigCLICheckReadiness 缺资料时写明哪家公司缺哪一项，配置后对应缺项消失。
func TestPERConfigCLICheckReadiness(t *testing.T) {
	a := ruleOffice11(t)
	maker, checker, _ := cfgStdAccounts(t, a)
	// 两家公司先经获权门店的正式配置命令建立范围，待核模板不能算备齐。
	a.cfgCompanyTemplate(t, maker, "co1")
	a.cfgCompanyTemplate(t, maker, "co2")
	// 缺项结果必须同时写明公司和缺少的项目。
	got := cfgReadinessCheck(t, a, maker, []string{"co1", "co2"})
	text := cfgJSON(t, got)
	if got["ready"] != false || !strings.Contains(text, "co2") || !strings.Contains(text, "staff-no-co2") ||
		!strings.Contains(text, "算薪资料") || !strings.Contains(text, "入职审批规则") {
		t.Fatalf("缺项未写明公司与项目：%v", got)
	}
	a.publishStaffNumber(t, maker, checker, "co1")
	after := cfgReadinessCheck(t, a, maker, []string{"co1"})
	company := after["companies"].([]any)[0].(object)
	if strings.Contains(cfgJSON(t, company["missing"]), "NUMBER_STAFF") || !strings.Contains(cfgJSON(t, company["missing"]), "PAYROLL") {
		t.Fatalf("备齐结果未更新或误报：%v", company)
	}
	// 不指定公司时按现有政策推导出同一家公司。
	if derived := cfgReadinessCheck(t, a, maker, nil); !strings.Contains(cfgJSON(t, derived), "co1") {
		t.Fatalf("未从现有资料推导公司：%v", derived)
	}
}

// cfgReadinessCheck 通过命令入口检查指定公司。
func cfgReadinessCheck(t *testing.T, a *approvalEnv, acc cfgAccount, companies []string) map[string]any {
	t.Helper()
	got, err := a.cli(t, acc, map[string]any{"operation": "check", "username": acc.name,
		"bookId": fmt.Sprint(a.book.ID), "companies": companies})
	ensure(t, err)
	return got
}

// publishStaffNumber 通过命令入口为一间公司核准工号规则。
func (a *approvalEnv) publishStaffNumber(t *testing.T, maker, checker cfgAccount, company string) {
	t.Helper()
	zone, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	// 规则从当前业务日生效。
	day := time.Now().In(zone).Format(time.DateOnly)
	spec := map[string]any{"schemaVersion": 1, "subtype": "STAFF", "companyKey": company, "bookScope": []int64{a.book.ID}, "orgScope": []int64{4001},
		"zone": a.book.TimeZone, "business": "PER", "basis": "B", "seriesKey": "staff-no-" + company, "prefix": "CO", "width": 5, "start": 0, "maxEvidence": "0"}
	raw, err := json.Marshal(spec)
	ensure(t, err)
	submit := map[string]any{"operation": "submit", "username": maker.name, "bookId": fmt.Sprint(a.book.ID), "requestKey": rand.Text(),
		"draft": map[string]any{"kind": "NUMBER", "key": "staff-no-" + company, "revision": "1", "from": day, "proof": "number-proof", "spec": json.RawMessage(raw)}}
	receipt, err := a.cli(t, maker, submit)
	ensure(t, err)
	pending := cfgPending(t, a.view(t, checker, fmt.Sprint(receipt["policyId"])))
	_, err = a.decide(t, checker, cfgDecisionArg{op: "confirm", pending: pending})
	ensure(t, err)
}

// cfgKeyRows 生成未填写校验值的合成密钥登记。
func cfgKeyRows(t *testing.T) []object {
	t.Helper()
	var match [32]byte
	if _, err := rand.Read(match[:]); err != nil {
		t.Fatal(err)
	}
	rows := make([]object, 0, 2)
	for i, item := range []string{"ID", "FIELD_REASON"} {
		var seal [32]byte
		// 每把用途密钥独立随机。
		if _, err := rand.Read(seal[:]); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, object{"Item": item, "Tenant": 1, "Version": i + 1,
			"SealKey": seal, "MatchKey": match, "SealCheck": [32]byte{}, "MatchCheck": [32]byte{}})
	}
	return rows
}

// cfgWriteKeyRows 写入临时私有密钥文件。
func cfgWriteKeyRows(t *testing.T, rows []object) string {
	t.Helper()
	raw, err := jsonv2.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "keys.json")
	ensure(t, os.WriteFile(path, raw, 0600))
	return path
}

// cfgInitKeys 通过命令入口初始化密钥校验值并验证可正式装载。
func cfgInitKeys(t *testing.T, a *approvalEnv, acc cfgAccount) {
	t.Helper()
	keyPath := cfgWriteKeyRows(t, cfgKeyRows(t))
	t.Setenv("PLAT_PER_KEYS_FILE", keyPath)
	got, err := a.cli(t, acc, map[string]any{"operation": "init-key", "username": acc.name, "bookId": fmt.Sprint(a.book.ID)})
	ensure(t, err)
	if got["initialized"] == float64(0) || len(got) != 3 {
		t.Fatalf("密钥校验初始化回执错误：%v", got)
	}
	if _, err = data.LoadPersonnelKeys(keyPath); err != nil {
		t.Fatal("初始化后的密钥文件不可用", err)
	}
}

// TestPERConfigCLIKeyAndCatalog 密钥校验初始化不输出密钥，部署目录核对定位缺项。
func TestPERConfigCLIKeyAndCatalog(t *testing.T) {
	a := ruleOffice11(t)
	maker := cfgAccount{"unified_member", "maker-secret-051"}
	a.setLogin(t, maker)
	// 先初始化密钥校验值再核对部署目录。
	checker := cfgAccount{"independent_checker", rand.Text()}
	a.setLogin(t, checker)
	cfgInitKeys(t, a, checker)
	actions := per.PersonnelActionNames()
	cfgWriteCatalog(t, actions)
	ok, err := a.cli(t, maker, map[string]any{"operation": "catalog-check", "username": maker.name, "bookId": fmt.Sprint(a.book.ID)})
	ensure(t, err)
	if ok["ok"] != true {
		t.Fatalf("完整目录未通过：%v", ok)
	}
	// 删除一个部署动作后必须明确指出该缺项。
	cfgDropCatalogAction(t, actions[0])
	bad, err := a.cli(t, maker, map[string]any{"operation": "catalog-check", "username": maker.name, "bookId": fmt.Sprint(a.book.ID)})
	ensure(t, err)
	if bad["ok"] != false || !strings.Contains(cfgJSON(t, bad["missing"]), actions[0]) {
		t.Fatalf("缺项目录未定位动作：%v", bad)
	}
}

// cfgWriteCatalog 在原部署目录上补齐给定动作，保留登录所需的管理人与对象。
func cfgWriteCatalog(t *testing.T, actions []string) {
	t.Helper()
	catalogs := cfgLoadCatalog(t)
	objects := []scopecatalog.Object{{ID: "a", Name: "一店", Kind: "STORE", Key: "4001"}}
	for i := range catalogs {
		catalogs[i].Items = cfgAppendActions(catalogs[i].Items, actions, objects)
	}
	cfgSaveCatalog(t, catalogs)
}

// cfgLoadCatalog 读取原部署目录，缺失时只建一个合成账套骨架。
func cfgLoadCatalog(t *testing.T) []scopecatalog.Catalog {
	t.Helper()
	path := os.Getenv("PLAT_SCOPE_CATALOG_FILE")
	var catalogs []scopecatalog.Catalog
	if path != "" {
		raw, err := os.ReadFile(path)
		if err == nil {
			_ = json.Unmarshal(raw, &catalogs)
		}
	}
	if len(catalogs) == 0 {
		catalogs = []scopecatalog.Catalog{{TenantID: 1, BookID: "1", Version: "v1"}}
	}
	return catalogs
}

// cfgAppendActions 在保留原目录项的同时补齐缺少的人事动作。
func cfgAppendActions(items []scopecatalog.Item, actions []string, objects []scopecatalog.Object) []scopecatalog.Item {
	have := map[string]bool{}
	for _, item := range items {
		if item.Resource == "personnel" {
			have[item.Action] = true
		}
	}
	for _, action := range actions {
		if !have[action] {
			items = append(items, scopecatalog.Item{ID: "per." + action, Name: action, Resource: "personnel", Action: action, Objects: objects})
			have[action] = true
		}
	}
	return items
}

// cfgSaveCatalog 将目录写回私有临时文件并更新部署环境。
func cfgSaveCatalog(t *testing.T, catalogs []scopecatalog.Catalog) {
	t.Helper()
	raw, err := json.Marshal(catalogs)
	ensure(t, err)
	out := filepath.Join(t.TempDir(), "scope.json")
	ensure(t, os.WriteFile(out, raw, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", out)
}

// cfgDropCatalogAction 从当前部署目录移除一个动作，保留登录所需授权与对象。
func cfgDropCatalogAction(t *testing.T, action string) {
	t.Helper()
	path := os.Getenv("PLAT_SCOPE_CATALOG_FILE")
	raw, err := os.ReadFile(path)
	ensure(t, err)
	var catalogs []scopecatalog.Catalog
	ensure(t, json.Unmarshal(raw, &catalogs))
	for i := range catalogs {
		catalogs[i].Items = slices.DeleteFunc(catalogs[i].Items, func(item scopecatalog.Item) bool {
			return item.Resource == "personnel" && item.Action == action
		})
	}
	cfgSaveCatalog(t, catalogs)
}

// cfgStatic 走完整文件、平台登录和选账入口执行静态命令。
func (a *approvalEnv) cfgStatic(t *testing.T, acc cfgAccount, op string) (object, error) {
	t.Helper()
	return a.cli(t, acc, object{"operation": op, "username": acc.name, "bookId": fmt.Sprint(a.book.ID)})
}

// TestPERConfigCLIStaticScopes 仅业务选账无配置权不得读取目录或初始化，准备权不能代替核对。
func TestPERConfigCLIStaticScopes(t *testing.T) {
	a := ruleOffice11(t)
	maker, checker, plain := cfgStdAccounts(t, a)
	t.Setenv("PLAT_PER_KEYS_FILE", cfgWriteKeyRows(t, cfgKeyRows(t)))
	// 只有通过选账后返回的具体授权拒绝才算通过。
	for _, tc := range []struct {
		acc cfgAccount
		op  string
	}{{plain, "init-key"}, {plain, "catalog-check"}, {maker, "init-key"}} {
		if _, err := a.cfgStatic(t, tc.acc, tc.op); !errors.Is(err, roles.ErrForbidden) {
			t.Errorf("%s 未按权限拒绝，错误 %v", tc.op, err)
		}
	}
	// 核对人仍可补齐全部缺失行，且可检查目录。
	got, err := a.cfgStatic(t, checker, "init-key")
	ensure(t, err)
	if got["initialized"] != float64(2) {
		t.Fatal("未授权请求已修改校验值")
	}
	_, err = a.cfgStatic(t, checker, "catalog-check")
	ensure(t, err)
}

// TestPERConfigCLIAdminStatic 平台管理员无需人员业务核对授权即可执行部署动作。
func TestPERConfigCLIAdminStatic(t *testing.T) {
	a := ruleOffice11(t)
	admin := cfgAccount{a.login["username"].(string), rand.Text()}
	a.setLogin(t, admin)
	cfgInitKeys(t, a, admin)
	_, err := a.cfgStatic(t, admin, "catalog-check")
	ensure(t, err)
}

// cfgCompanyTemplate 以正式准备命令登记一份指定公司的待核模板。
func (a *approvalEnv) cfgCompanyTemplate(t *testing.T, acc cfgAccount, company string) {
	t.Helper()
	q := configDraft11(t, a)
	var spec object
	ensure(t, json.Unmarshal(q.Draft.Spec, &spec))
	spec["companyKey"] = company
	q.Draft.Key = "entry-" + company
	raw, err := json.Marshal(spec)
	ensure(t, err)
	q.Draft.Spec = raw
	a.submit(t, acc, q)
}

// cfgTwoStoreOffice 保留正常配置登记和授权流程，把目录第二店也对应到真实组织编号。
func cfgTwoStoreOffice(t *testing.T) *approvalEnv {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, func(items []object) []object {
		items[0]["objects"].([]object)[1]["key"] = "4002"
		return ruleCatalog11(items)
	})
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad, "upload", "withdraw"))
	perDirect(t, f, a.account, per.ConfigConfirm)
	// 复用一店、二店的组织版本和主账环境。授权与配置全部走正式入口。
	onboardFixture(t, a)
	(&transferEnv{termEnv: &termEnv{approvalEnv: a}}).receivingOrg(t)
	return a
}

// cfgTemporaryStore 先实际登记另一家公司的模板并看到两家，再经正式入口撤掉二店直授。
func (a *approvalEnv) cfgTemporaryStore(t *testing.T, maker cfgAccount) {
	t.Helper()
	id := float64(a.userID(t, maker.name))
	grant := directRequest(t, a.fixture, id, "GRANT")
	grant["itemId"], grant["objectId"] = "per."+per.ConfigLoad, "b"
	receipt := directCommit(t, a.fixture, grant)
	draft := configDraft11(t, a)
	var spec object
	ensure(t, json.Unmarshal(draft.Draft.Spec, &spec))
	spec["companyKey"], spec["orgScope"] = "hidden", []int64{4002}
	raw, err := json.Marshal(spec)
	ensure(t, err)
	draft.Draft.Spec = raw
	a.submit(t, maker, draft)
	// 先断言越界对照确实进入过同一账号的自动推导结果。
	if len(cfgReadinessCheck(t, a, maker, nil)["companies"].([]any)) != 2 {
		t.Fatal("授予二店后未覆盖两家已登记公司")
	}
	revoke := directRequest(t, a.fixture, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = receipt["id"], receipt["version"]
	directCommit(t, a.fixture, revoke)
}

// TestPERConfigCLIReadinessScope 未获权公司无论主动传入或自动推导均不得返回，管理员可查看全部。
func TestPERConfigCLIReadinessScope(t *testing.T) {
	a := cfgTwoStoreOffice(t)
	maker, checker, _ := cfgStdAccounts(t, a)
	a.cfgCompanyTemplate(t, maker, "co1")
	a.cfgTemporaryStore(t, maker)
	for _, acc := range []cfgAccount{maker, checker} {
		for _, keys := range [][]string{nil, {"co1", "hidden"}} {
			got := cfgReadinessCheck(t, a, acc, keys)
			rows := got["companies"].([]any)
			if len(rows) != 1 || rows[0].(object)["company"] != "co1" {
				t.Errorf("公司范围超出授权或漏报，返回 %d 项", len(rows))
			}
		}
	}
	// 管理员没有普通人员绑定也应能查看当前企业全部缺口。
	admin := cfgAccount{a.login["username"].(string), rand.Text()}
	a.setLogin(t, admin)
	all := cfgReadinessCheck(t, a, admin, []string{"co1", "hidden"})
	if len(all["companies"].([]any)) != 2 {
		t.Fatal("管理员未获全量结果")
	}
}
