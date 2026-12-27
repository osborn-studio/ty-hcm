// 配置人、核准人和办理人均由本次隔离目录给出，业务经过真实 ConfigurePolicy 和审批 HTTP。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// ruleCatalog11 入职审批同时需要材料和独立核准动作，不能只持有配置资格。
func ruleCatalog11(items []object) []object {
	return grantOriginal0015(policyCatalog11(items))
}

// ruleOffice11 两个真实业务账号分别准备和核准，原始审批资格只有第二人持有。
func ruleOffice11(t *testing.T) *approvalEnv {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, ruleCatalog11)
	a := approvalChecker(t, entryAt(t, f, "4001", per.ConfigLoad, "upload", "withdraw"))
	perDirect(t, f, a.account, per.ConfigConfirm)
	onboardFixture(t, a)
	return a
}

// routeDraft11 以真实公司、店、书面规则和营业日期生成首版审批原件。
func routeDraft11(t *testing.T, a *approvalEnv, step object) directory.PolicyCommand {
	t.Helper()
	step["step"], step["qualification"] = 1, "approve"
	spec := object{"schemaVersion": 1, "subtype": "APPROVAL", "companyKey": "co1", "bookScope": []int64{a.book.ID}, "orgScope": []int64{4001},
		"zone": a.book.TimeZone, "business": "PER", "basis": "entry-proof", "formKey": "entry", "objectId": "a", "steps": []object{step}}
	body, err := json.Marshal(spec)
	ensure(t, err)
	source, err := json.Marshal([]string{"co1", "4001"})
	ensure(t, err)
	key := fmt.Sprintf("PER-%x", sha256.Sum256(source))[:52]
	zone, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	return directory.PolicyCommand{Request: rand.Text(), Draft: &perstore.PolicyDraft{Kind: "APPROVAL", Key: key, Revision: 1,
		From: time.Now().In(zone).Format(time.DateOnly), Proof: "entry-approved", Spec: body}}
}

// routeDecision11 将锁内准备得到的原号交给独立核准人。
func (a *approvalEnv) routeDecision11(t *testing.T, step object) directory.PolicyCommand {
	t.Helper()
	maker := configActor11(t, a.reader)
	receipt, err := maker.ConfigurePolicy(t.Context(), routeDraft11(t, a, step))
	ensure(t, err)
	return policyDecision11(t, a, receipt.ID, 0)
}

// TestPER0011TwoPeople 两人即可核准入职规则，凭这份真实规则送审、看件并批准。
func TestPER0011TwoPeople(t *testing.T) {
	a := ruleOffice11(t)
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m2"})
	checker := configActor11(t, a.checker)
	receipt, err := checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	if receipt.ID != q.Decision.ID {
		t.Fatal("核准原件不符")
	}
	requireWarnings11(t, receipt, `[{"code":"PER_POLICY_NO_BACKUP","step":1}]`)
	// 同一份政策发布的节点直接办理登记原单。
	draft := a.completeEntry(t, true)
	d := docket0015(t, a, "entry", "registration")
	asset0015(t, a, d)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	completeView0015(t, a, "independent_checker")
	if approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))["state"] != "APPROVED" {
		t.Fatal("已核准的两人审批规则未真正生效")
	}
}

// TestPER0011EmptyStep 该步指向没有审批权的真实经办人，即使旁人有权也不能核准。
func TestPER0011EmptyStep(t *testing.T) {
	a := ruleOffice11(t)
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m1"})
	checker := configActor11(t, a.checker)
	before := a.policyWrites11(t)
	r, err := checker.ConfigurePolicy(t.Context(), q)
	if r != nil || !errors.Is(err, roles.ErrForbidden) || a.policyWrites11(t) != before {
		t.Fatal("无合格人仍签发或留下配置写入", err)
	}
}

// TestPER0011SoleMaker 唯一候选人兼任经办可核准规则，具体送审必须排除本人。
func TestPER0011SoleMaker(t *testing.T) {
	a := ruleOffice11(t)
	revokePolicy11(t, a, a.grant)
	perDirect(t, a.fixture, float64(payrollReaderID(t, a)), "approve")
	q := a.routeDecision11(t, object{"mode": "PERSON", "personKey": "m1"})
	checker := configActor11(t, a.checker)
	receipt, err := checker.ConfigurePolicy(t.Context(), q)
	ensure(t, err)
	requireWarnings11(t, receipt, `[{"code":"PER_POLICY_TOO_FEW_PEOPLE"},{"code":"PER_POLICY_NO_BACKUP","step":1}]`)
	// 此时进入真实送审，原经办人必须回避。
	draft := a.completeEntry(t, true)
	d := docket0015(t, a, "entry", "registration")
	asset0015(t, a, d)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	if a.db.Client.HcmTask.Query().ExistX(viewer.NewSystemViewerContext(t.Context())) {
		t.Fatal("经办自己审批产生了任务")
	}
}

// policyWrites11 变更政策、决定、事件、流程或采用关联事实均计为写入。
func (a *approvalEnv) policyWrites11(t *testing.T) [8]int {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	n := policyCounts11(t, a)
	return [8]int{n[0], n[1], n[2], n[3], n[4], db.HcmCommand.Query().Where(hcmcommand.ActionCodeHasPrefix("PER_CONFIG_")).CountX(ctx),
		db.HcmEvent.Query().CountX(ctx), db.HcmFlowRule.Query().Where(hcmflowrule.BusinessCode("PER")).CountX(ctx)}
}

// TestPER0011AdjacentPrior 即使新起日恰好接在原截止日，真实政策命令也应返回冲突且不写入。
func TestPER0011AdjacentPrior(t *testing.T) {
	a := ruleOffice11(t)
	maker, checker := configActor11(t, a.reader), configActor11(t, a.checker)
	first, next := configDraft11(t, a), configDraft11(t, a)
	first.Draft.Until = "2028-02-01"
	prev := configConfirmed11(t, a, maker, checker, first, 0)
	next.Draft.From, next.Draft.Revision = first.Draft.Until, 2
	r, err := maker.ConfigurePolicy(t.Context(), next)
	ensure(t, err)
	// 只比较决定前后，第二版待核原件应原样保留。
	before := a.policyWrites11(t)
	out, err := checker.ConfigurePolicy(t.Context(), policyDecision11(t, a, r.ID, prev))
	if out != nil || !errors.Is(err, roles.ErrConflict) || a.policyWrites11(t) != before {
		t.Fatal("有限前版自然相接时须原子拒绝", err)
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old, pending := db.HcmPerPolicy.GetX(ctx, prev), db.HcmPerPolicy.GetX(ctx, r.ID)
	if old.State != "CONFIRMED" || old.Version != 2 || old.ClosedBy != nil || old.ValidUntil.Format(time.DateOnly) != first.Draft.Until || pending.State != "REQUESTED" || pending.Version != 1 {
		t.Fatal("错误收口旧版或改变后版")
	}
}
