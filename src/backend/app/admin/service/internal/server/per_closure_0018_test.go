// 旧授权、冻结审批及旧预约只允许按原身份合法收尾。
package server_test

import (
	"crypto/rand"
	"maps"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0018OldDraft 旧稿仅原经办可查看、确认作废，附件不能绕过停写。
func TestPER0018OldDraft(t *testing.T) {
	a := legacyFixture18(t)
	q := draftCreate()
	row := a.reader.call(t, draftPath+"create", q, 200)
	saved := a.reader.call(t, draftPath+"save", draftSave(row, "staffNo", "0007"), 200)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	a.checker.call(t, draftPath+"read", draftTarget(row), 403)
	// 同一草稿由原经办读取时须保留最后保存的版本。
	if a.reader.call(t, draftPath+"read", draftTarget(row), 200)["version"] != "2" {
		t.Fatal("不能按旧页读当前稿")
	}
	a.reader.call(t, draftPath+"upload", draftFile(saved, draftImage(t)), 409)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("旧稿被附件入口修改")
	}
	discard18(t, a, row, saved)
}

// discard18 作废必须显式确认且版本准确，断线重试只回读。
func discard18(t *testing.T, a *approvalEnv, row, saved object) {
	t.Helper()
	q := draftTarget(row)
	q["requestId"] = rand.Text()
	a.reader.call(t, draftPath+"void", q, 400)
	q["confirm"] = true
	a.checker.call(t, draftPath+"void", q, 403)
	a.reader.call(t, draftPath+"void", q, 409)
	q["expectedVersion"] = saved["version"]
	// 修正为当前版本后才允许作废，并核对服务端推进的版本。
	out := a.reader.call(t, draftPath+"void", q, 200)
	if out["state"] != "VOID" || out["version"] != "3" {
		t.Fatal("丢弃后状态不符")
	}
	a.reader.call(t, draftPath+"void", q, 200)
	if a.reader.call(t, draftPath+"read", draftTarget(row), 200)["state"] != "VOID" {
		t.Fatal("丢弃后丢失原稿回执")
	}
	q["requestId"] = rand.Text()
	a.reader.call(t, draftPath+"void", q, 409)
}

// TestPER0018OldSubmit 切换前拿到的预览凭证不能送审旧稿。
func TestPER0018OldSubmit(t *testing.T) {
	a := approvalSetup(t)
	row := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := approvalAction(row, "SUBMIT")
	submit := pendingAction(t, a.reader, maps.Clone(q))
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	a.checker.call(t, approvalPath+"preview", q, 403)
	a.reader.call(t, approvalPath+"preview", q, 409)
	a.reader.call(t, approvalPath+"change", submit, 409)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("旧预览被送审")
	}
}

// TestPER0018FrozenApproval 已送审不改池，旧预约在合法撤回之前参与末席判定。
func TestPER0018FrozenApproval(t *testing.T) {
	a := approvalSetup(t)
	pending := a.submitApproval(t)
	approve := pendingAction(t, a.checker, approvalAction(pending, "APPROVE"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	task := db.HcmTask.Query().OnlyX(ctx)
	cutover18(t, a)
	a.checker.call(t, approvalPath+"change", approve, 409)
	current := db.HcmTask.Query().OnlyX(ctx)
	// 切换开关不能改变已冻结待办的编号、代次或指派模式。
	if current.ID != task.ID || current.Generation != task.Generation || current.PoolMode || current.State != "OPEN" || db.HcmPerTaskPool.Query().ExistX(ctx) {
		t.Fatal("冻结任务被重建")
	}
	held18(t, a)
	q := approvalAction(pending, "WITHDRAW")
	approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	a.released(t, "WITHDRAWN")
}

// held18 复用原末席判定，旧占用不能因切换多出一个空位。
func held18(t *testing.T, a *approvalEnv) {
	t.Helper()
	seat := a.db.Client.HcmPerSeat.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if seat.State != "HELD" || seat.Amount != "1" || seat.ReleasedAt != nil {
		t.Fatal("旧预约丢失")
	}
	held := per.OnboardSeat{Unit: seat.UnitKey, Source: seat.OccupancyKey, Segment: seat.SegmentNo, Revision: seat.RevisionID}
	competing := held
	competing.Revision++
	if _, err := competing.Transition(held, seat.State, false); err == nil {
		t.Fatal("旧预约未扣余额")
	}
}

// cutoverWithNames18 切换后仍通过正式提供器复核姓名、证件并密封处置说明。
func cutoverWithNames18(t *testing.T, a *approvalEnv) {
	t.Helper()
	rows := keyRows0034(t, "NAME", "ID", "DECISION_REASON")
	defer clear(rows)
	t.Setenv("PLAT_PER_KEYS_FILE", formalKeyFile0037(t, rows))
	cutover18(t, a)
}

// TestPER0018Approved 原批准和原指令可按原身份执行，重试不重复占用。
func TestPER0018Approved(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	ready := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	cutoverWithNames18(t, a)
	q := entryAction(ready, "DISPATCH")
	out := approvalConfirm(t, a.reader, q)
	if out["execution"] != "APPLIED" {
		t.Fatal("合法旧批准无法完成")
	}
	a.reader.call(t, approvalPath+"change", q, 200)
	verifyOnboard(t, a)
}

// TestPER0018LegacyImport 停用后不得借旧模板新建草稿。
func TestPER0018LegacyImport(t *testing.T) {
	m := applySession(t)
	batch := applyUpload(t, m, importBody([]byte("来源键,来源版本,人员号,姓名\nrow-a,1,0007,合成员工"), "csv"))
	q := applyRequest(batch)
	t.Setenv(legacySwitch18, "1")
	restartPersonnel(t, m.reader)
	before := legacyCounts18(t, m.fixture)
	if m.reader.call(t, importPath+"confirm", q, 409)["reason"] != "PER_LEGACY_DISABLED" {
		t.Fatal("旧模板仍能新确认")
	}
	if !slices.Equal(before, legacyCounts18(t, m.fixture)) {
		t.Fatal("旧模板落入草稿")
	}
}

// TestPER0018Desk 冻结任务仍可查看，受限动作不能在旧工作台重新发布。
func TestPER0018Desk(t *testing.T) {
	a := approvalSetup(t)
	a.submitApproval(t)
	cutover18(t, a)
	page := a.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	if page["pending"] != "1" || sizeOf(page["items"]) != 1 {
		t.Fatal("冻结任务消失")
	}
	for _, act := range page["items"].([]any)[0].(object)["actions"].([]any) {
		if act == "APPROVE" || act == "REASSIGN" || act == "REVISE" {
			t.Fatal("旧工作台暴露停办动作")
		}
	}
}

// TestPER0018ImportReplay 已完结的旧确认只能回读，同号不同选择仍拒绝。
func TestPER0018ImportReplay(t *testing.T) {
	m := applySession(t)
	batch := applyUpload(t, m, importBody([]byte("来源键,来源版本,人员号,姓名\nrow-a,1,0007,合成员工"), "csv"))
	q := applyRequest(batch)
	m.reader.call(t, importPath+"confirm", q, 200)
	t.Setenv(legacySwitch18, "1")
	restartPersonnel(t, m.reader)
	before := legacyCounts18(t, m.fixture)
	m.reader.call(t, importPath+"confirm", q, 200)
	q["selection"] = "different"
	m.reader.call(t, importPath+"confirm", q, 409)
	if !slices.Equal(before, legacyCounts18(t, m.fixture)) {
		t.Fatal("旧确认回读仍有写入")
	}
}

// TestPER0018NewPool 新登记的单据仍按真实候选池办理，旧入口开关不影响新的授权。
func TestPER0018NewPool(t *testing.T) {
	a, draft := approvedTerms11(t)
	cutover18(t, a.approvalEnv)
	q := approvalAction(draft, "SUBMIT")
	out := approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	page := a.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	if sizeOf(page["items"]) != 1 || !slices.Contains(page["items"].([]any)[0].(object)["actions"].([]any), any("APPROVE")) {
		t.Fatal("新任务审批动作被旧入口开关隐藏")
	}
	if approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))["state"] != "APPROVED" {
		t.Fatal("新审批池无法完成")
	}
}

// TestPER0018NewTakeover 新登记单据仍可由独立处置人接手，原人不得从旧页签读取文件。
func TestPER0018NewTakeover(t *testing.T) {
	a := takeoverFixture(t)
	g := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	perDirect(t, a.fixture, float64(g.UserID), "download")
	saved := a.owned(t)
	link := object{"target": draftTarget(saved), "material": saved["materials"].([]any)[0]}
	cutoverWithNames18(t, a.approvalEnv)
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	a.reader.call(t, draftPath+"download", link, 200)
	a.revokeEntry0016(t)
	approvalConfirm(t, a.officer, a.in)
	a.checkTakeover(t)
	a.reader.call(t, draftPath+"download", link, 403)
	perDirect(t, a.fixture, float64(g.UserID), "entry")
	a.reader.call(t, draftPath+"download", link, 404)
}
