// 异动采用已入职合成人员和真实原单，期间锁按核准策略及生效窗口复验。
package server_test

import (
	"bytes"
	"crypto/rand"
	"maps"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// closingItems0017 发起取消、复核、终止和恢复各自核权。
func closingItems0017(items []object) []object {
	items = termItems(items)
	for _, action := range []string{"term_cancel", "term_cancel_confirm", "term_execute", "term_terminate"} {
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
		profile := object{"node": "execute", "flow": "confirm", "fields": fields, "states": []string{"READY", "CHECKING", "BLOCKED"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "异动" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// closing0017 原提出人与独立复核来自不同登录会话。
type closing0017 struct {
	*termEnv                  // 昨日入职的本店员工。
	officer  *fixture         // 独立处置人。
	row      *ent.HcmRevision // 异动修订。
	ready    object           // 终审结果。
}

// move0017 本单由系统实际建稿、送审和批准，只有办理登记由合成夹具提供。
func move0017(t *testing.T) *closing0017 {
	t.Helper()
	return move0017Vault(t, true)
}

// move0017Vault 按用例选择是否装配说明密封设施，其他原单路径完全相同。
func move0017Vault(t *testing.T, sealed bool) *closing0017 {
	t.Helper()
	return regularize0017(t, sealed, "TERM")
}

// regularize0017 保持同一转正业务，只在终审前选择允许的登记类别。
func regularize0017(t *testing.T, sealed bool, kind string) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, closingItems0017)
	officer := a.approvalAgent(t, "term_cancel_confirm", "term_execute", "term_terminate")
	if sealed {
		reasonVault0016(t, officer)
		reasonVault0016(t, a.checker)
	}
	// 独立授予首签取消权，再用真实异动预览和受理。
	perDirect(t, a.fixture, a.account, "term_cancel")
	a.allowPeriod(t, "", "")
	a.publishTerms(t)
	q := a.termSource(t, "STATUS", "REGULAR", 0)
	draft := a.reader.call(t, termPath+"create", q, 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey("term")).OnlyX(ctx)
	c := &closing0017{termEnv: a, officer: officer, row: r}
	c.registerAs(t, kind)
	c.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	return c
}

// registerAs 登记已送审的原单，锁期分类仍由冻结表单决定。
func (a *closing0017) registerAs(t *testing.T, kind string) {
	t.Helper()
	// 旧登记模拟正式离职的前提，其他事项不改变授权模式。
	if kind == "EXIT" {
		legacyExitInventory(t, a.fixture)
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := a.row
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).SetRevisionID(r.ID).
		SetKind(kind).SetSubjectKey(p.PersonKey).SetPersonID(p.ID).SetCompanyKey("co1").SetOrgID(4001).SetOwnerMember(r.OwnerMemberID).
		SetOwnerBindingID(r.OwnerBindingID).SetStage("PENDING").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest("frozen").SetForm([]byte("{}")).ExecX(ctx)
}

// lock 从受理日至次日的有效区间，按实际绑定保留双人核准。
func (a *closing0017) lock(t *testing.T) *ent.HcmPerPeriodLock {
	t.Helper()
	return a.lockBusiness(t, "MOVE", a.day)
}

// lockBusiness 只锁指定的自然日，按相同业务和日期生成双人核准正文。
func (a *closing0017) lockBusiness(t *testing.T, business string, day time.Time) *ent.HcmPerPeriodLock {
	t.Helper()
	return a.companyLock0017(t, "co1", business, day)
}

// companyLock0017 由同一公司和业务的核准件创建锁，调动沿用独立调动授权签发。
func (a *closing0017) companyLock0017(t *testing.T, company, business string, day time.Time) *ent.HcmPerPeriodLock {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	item, proof := "per.term_approve", "approved-lock"
	if a.row.FormKey == "transfer" {
		item, proof = "per.transfer_execute", "approved-period"
	}
	other := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID(item)).OnlyX(ctx)
	when := time.Now().UTC().Add(-time.Second)
	raw, digest := digestSpec(t, object{"bookId": "1", "company": company, "business": business, "from": day.Format(time.DateOnly)})
	p := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("period-" + rand.Text()).
		SetRevisionNo(1).SetApprovalRef(proof).SetValidFrom(day).SetSpec(raw).SetDigest(digest).
		SetState("REQUESTED").SetMakerBindingID(a.row.OwnerBindingID).SaveX(ctx)
	// 核准和启用在查验时已经完成。
	db.HcmPerPolicy.UpdateOne(p).SetState("CONFIRMED").SetCheckerBindingID(other.BindingID).SetDecisionAt(when).AddVersion(1).ExecX(ctx)
	return db.HcmPerPeriodLock.Create().SetTenantID(1).SetBookID(1).SetCompanyKey(company).SetBusinessCode(business).
		SetPolicyID(p.ID).SetActivatedAt(when).SetProofKey(proof).SetValidFrom(day).SetValidUntil(day.AddDate(0, 0, 1)).SaveX(ctx)
}

// TestPER0017Blocked 批准未受阻不得异常终止，已核锁期先写受阻记录，审计失败整笔退回。
func TestPER0017Blocked(t *testing.T) {
	a := move0017(t)
	a.officer.call(t, approvalPath+"preview", endRequest(a.ready), 409)
	a.lock(t)
	b := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	a.blocked(t, b)
	q := pendingAction(t, a.officer, endRequest(b))
	db := a.db.Client
	rejectPER0010Event(db)
	a.officer.call(t, approvalPath+"change", q, 503)
	a.blocked(t, b)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.closed(t)
}

// blocked 未尝试不得伪造投递号，核查阶段无终止意图且原占用保持。
func (a *closing0017) blocked(t *testing.T, out object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	ins := db.HcmPerInstruction.Query().OnlyX(ctx)
	c := db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(a.row.ID)).OnlyX(ctx)
	if out["execution"] != "BLOCKED" || out["issue"] != "PER_PERIOD_LOCK" || e.AttemptNo != 0 || e.State != "BLOCKED" || e.TerminateCommandID != nil || ins.CurrentBlockID == nil || ins.SealedAt != nil || c.State != "OPEN" {
		t.Fatal("受阻漏记或提前关单")
	}
	db.HcmPerEvidence.GetX(ctx, *ins.CurrentBlockID)
}

// closed 終止、封代、释放和处置人均唯一可查，原在职事实不能被释放。
func (a *closing0017) closed(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	c := db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(a.row.ID)).OnlyX(ctx)
	ins := db.HcmPerInstruction.Query().OnlyX(ctx)
	if e.State != "TERMINATED" || e.TerminateCommandID == nil || e.FinishedAt == nil || e.TerminateRequestedAt == nil || ins.SealedAt == nil || c.State != "RELEASED" || db.HcmPerSeat.Query().OnlyX(ctx).State == "RELEASED" {
		t.Fatal("终止、来源、有效代和原在职占用不一致")
	}
	decision := db.HcmPerDecision.Query().Where(hcmperdecision.State("COMPLETED")).OnlyX(ctx)
	if decision.State != "COMPLETED" || decision.ReasonRef == nil || db.HcmPerSecret.GetX(ctx, *decision.ReasonRef).Cipher == nil {
		t.Fatal("缺少真实关闭决定")
	}
}

// TestPER0017StaleLock 旧核准解锁后拒签留证，恢复再锁须重新签署，即使原因同名。
func TestPER0017StaleLock(t *testing.T) {
	a := move0017(t)
	lock := a.lock(t)
	b := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	old := pendingAction(t, a.officer, endRequest(b))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := db.HcmPerInstruction.Query().OnlyX(ctx)
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", old, 409)
	a.officer.call(t, approvalPath+"change", old, 409)
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "INVALID" {
		t.Fatal("失效决定被冲突响应一并回滚")
	}
	a.relock(t, b, old, first)
}

// relock 执行版本和阻碍记录须重新建立，旧命令不能复活。
func (a *closing0017) relock(t *testing.T, b, old object, first *ent.HcmPerInstruction) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ready := approvalConfirm(t, a.officer, entryAction(b, "RESTORE"))
	if ready["execution"] != "READY" || db.HcmPerInstruction.Query().OnlyX(ctx).CurrentBlockID != nil {
		t.Fatal("恢复未清当前阻碍")
	}
	// 再次启用同一日期的锁，须生成另一份受阻证明。
	a.lock(t)
	again := approvalConfirm(t, a.officer, entryAction(ready, "BLOCK"))
	second := db.HcmPerInstruction.Query().OnlyX(ctx)
	if *first.CurrentBlockID == *second.CurrentBlockID {
		t.Fatal("同因再锁沿用旧受阻证明")
	}
	a.officer.call(t, approvalPath+"preview", endRequest(b), 409)
	a.officer.call(t, approvalPath+"change", old, 409)
	a.blocked(t, again)
	if db.HcmPerDecision.Query().CountX(ctx) != 1 {
		t.Fatal("重复受理旧签名")
	}
}

// cancel0017 把取消与异常终止明确区分。
func cancel0017(v object, action string) object {
	q := entryAction(v, action)
	q["reason"] = "核对本次异动取消"
	return q
}

// TestPER0017RestoreInvalidates 先恢复再收到旧终止签名，也必须独立留下失效结果。
func TestPER0017RestoreInvalidates(t *testing.T) {
	a := move0017(t)
	lock := a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	old := pendingAction(t, a.officer, endRequest(blocked))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.officer, entryAction(blocked, "RESTORE"))
	// 失效签署先留证再返回冲突，首次错误体的跟踪号须能查回原命令和事件。
	p := watch74(t, a.officer, "change")
	a.officer.call(t, approvalPath+"change", old, 409)
	first := *p
	original := first.saved(t, "TERMINATE")
	a.officer.call(t, approvalPath+"change", old, 409)
	if p.id == original.trace || first.saved(t, "TERMINATE") != original {
		t.Fatal("冲突重放复用入口跟踪号或更改了首次签署记录")
	}
	decision := db.HcmPerDecision.Query().OnlyX(ctx)
	if decision.State != "INVALID" {
		t.Fatal("恢复后的旧终止签名未留下失效决定")
	}
	db.HcmPerEvidence.Query().Where(hcmperevidence.CommandID(decision.CommandID)).OnlyX(ctx)
}

// TestPER0017Reblock 受阻依据变化时换证据留痕，不能把旧理由用于关闭。
func TestPER0017Reblock(t *testing.T) {
	t.Run("LockReplacement", replaceLock0017)
	t.Run("IdentityLost", identityLost0017)
	t.Run("Dependency", dependencyBlock0017)
}

// replaceLock0017 锁的日期相同但核准件已换，只有按新证据复核的处置可以关单。
func replaceLock0017(t *testing.T) {
	a := move0017(t)
	first := a.lock(t)
	request := pendingAction(t, a.officer, entryAction(a.ready, "BLOCK"))
	blocked := a.officer.call(t, approvalPath+"change", request, 200)
	old := pendingAction(t, a.officer, endRequest(blocked))
	a.repeatBlock0017(t, blocked, request)
	// 同日用新核准件替代已撤销的锁。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPeriodLock.UpdateOne(first).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.lock(t)
	again := a.requireReblock(t, blocked, "PER_PERIOD_LOCK")
	// 旧终止重放两次，失效决定和证据均只留一份。
	a.officer.call(t, approvalPath+"change", old, 409)
	a.officer.call(t, approvalPath+"change", old, 409)
	invalid := db.HcmPerDecision.Query().Where(hcmperdecision.State("INVALID")).OnlyX(ctx)
	db.HcmPerEvidence.Query().Where(hcmperevidence.CommandID(invalid.CommandID), hcmperevidence.EventKeyHasPrefix("INVALID-")).OnlyX(ctx)
	a.finishReblock(t, again)
}

// repeatBlock0017 新预览和挪用旧签署都拒绝，同键重试只回读原结果。
func (a *closing0017) repeatBlock0017(t *testing.T, blocked, request object) {
	t.Helper()
	before := a.closureState0017(t)
	a.officer.call(t, approvalPath+"preview", entryAction(blocked, "BLOCK"), 409)
	// 换请求号不能凭原签署重复登记。
	dup := maps.Clone(request)
	dup["requestId"] = rand.Text()
	a.officer.call(t, approvalPath+"change", dup, 409)
	a.officer.call(t, approvalPath+"change", request, 200)
	if after := a.closureState0017(t); after != before {
		t.Fatalf("重复登记改变了原单，之前 %+v 之后 %+v", before, after)
	}
}

// identityLost0017 普通异动的原经办永久失权后可由独立人员终止。
func identityLost0017(t *testing.T) {
	a := move0017(t)
	lock := a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC().Add(-time.Second)).SetEvidenceRef("identity-ended").ExecX(ctx)
	again := a.requireReblock(t, blocked, "PER_IDENTITY_LOST")
	// 普通异动的永久失权属于可终止事由，仍由独立处置人按新证据关闭。
	a.finishReblock(t, again)
}

// dependencyBlock0017 暂时缺失绑定可重记，不能借此永久终止。
func dependencyBlock0017(t *testing.T) {
	a := move0017(t)
	lock := a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetPersonKey("temporary-binding").ExecX(ctx)
	again := a.requireReblock(t, blocked, "PER_DEPENDENCY")
	a.officer.call(t, approvalPath+"preview", endRequest(again), 403)
	if db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx).TerminateCommandID != nil {
		t.Fatal("仅依赖缺失被错误终止")
	}
}

// finishReblock 关闭决定只认本次重记指针和执行版本。
func (a *closing0017) finishReblock(t *testing.T, again object) {
	t.Helper()
	current := a.blockEvidence0017(t)
	approvalConfirm(t, a.officer, endRequest(again))
	a.closed(t)
	// 处置须与本单当前受阻证据的版本和摘要一致。
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := a.db.Client.HcmPerDecision.Query().Where(hcmperdecision.State("COMPLETED")).OnlyX(ctx)
	if d.BlockID == nil || *d.BlockID != current.ID || d.ExecutionVersion == nil || *d.ExecutionVersion != current.Edition || d.BasisDigest != current.Digest {
		t.Fatal("终止决定未采用重记后的受阻依据")
	}
}

// closureState0017 重记前后比较本单的执行版本、当前阻碍及各类留痕数量。
type closureState0017 struct {
	version                               int64 // 执行版本。
	block                                 int64 // 当前受阻证据。
	evidence, decisions, commands, events int   // 证据、处置、命令和事件数量。
}

// closureState0017 只读本次隔离库里本单的执行与留痕。
func (a *closing0017) closureState0017(t *testing.T) closureState0017 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ins := db.HcmPerInstruction.Query().OnlyX(ctx)
	var block int64
	if ins.CurrentBlockID != nil {
		block = *ins.CurrentBlockID
	}
	return closureState0017{version: db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx).Version, block: block,
		evidence: db.HcmPerEvidence.Query().CountX(ctx), decisions: db.HcmPerDecision.Query().CountX(ctx),
		commands: db.HcmCommand.Query().CountX(ctx), events: db.HcmEvent.Query().CountX(ctx)}
}

// TestPER0017ExitReblock 离职单受阻原因变化后同样换证据重记，但始终不能走通用异常终止。
func TestPER0017ExitReblock(t *testing.T) {
	a := exit0017(t)
	lock := a.lockBusiness(t, "EXIT", a.day)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	a.blocked(t, blocked)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 锁解除后原经办永久失权，是另一项已核实的实质阻碍。
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC().Add(-time.Second)).SetEvidenceRef("identity-ended").ExecX(ctx)
	again := a.requireReblock(t, blocked, "PER_IDENTITY_LOST")
	// 同一事由在普通异动可终止，离职单重记后通用终止仍封闭。
	a.officer.call(t, approvalPath+"preview", endRequest(again), 403)
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if e.State != "BLOCKED" || e.TerminateCommandID != nil || db.HcmPerDecision.Query().CountX(ctx) != 0 || db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(a.row.ID)).OnlyX(ctx).State != "OPEN" {
		t.Fatal("离职单重记后被通用异常终止")
	}
}

// exitClosingItems 离职的执行和终止沿用异动处置节点，动作名按表单前缀区分。
func exitClosingItems(items []object) []object {
	items = addExitItems(closingItems0017(items))
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	profile := object{"node": "execute", "flow": "confirm", "fields": fields, "states": []string{"READY", "CHECKING", "BLOCKED"}}
	for _, action := range []string{"exit_execute", "exit_terminate"} {
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "离职" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return addReplacementItems0054(confirmItems51(items))
}

// exit0017 离职单由真实发起、送审、登记和批准产生，只有处置权由合成账号提供。
func exit0017(t *testing.T) *closing0017 {
	t.Helper()
	return approvedExit0017(t, setupTermCatalog(t, exitClosingItems))
}

// approvedExit0017 用实际雇佣发起并终审离职，取得同一代执行。
func approvedExit0017(t *testing.T, a *termEnv) *closing0017 {
	t.Helper()
	originalUse0033(t, a)
	officer := a.approvalAgent(t, "exit_execute", "exit_terminate")
	reasonVault0016(t, officer)
	reasonVault0016(t, a.checker)
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.allowPeriod(t, "", "")
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	// 原单经经办人送审，登记后在终审事务生成执行指令。
	row := a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := &closing0017{termEnv: a, officer: officer, row: db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)}
	c.registerAs(t, "EXIT")
	c.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	return c
}

// blockEvidence0017 当前指针必须指向本单受阻证据。
func (a *closing0017) blockEvidence0017(t *testing.T) *ent.HcmPerEvidence {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.HcmPerInstruction.Query().OnlyX(ctx).CurrentBlockID
	if id == nil {
		t.Fatal("原指令缺少当前受阻证据")
	}
	return db.HcmPerEvidence.Query().Where(hcmperevidence.ID(*id), hcmperevidence.RevisionID(a.row.ID), hcmperevidence.EventKeyHasPrefix("BLOCK-")).OnlyX(ctx)
}

// requireReblock 重记只推进一个执行版本，新旧受阻证据均保留。
func (a *closing0017) requireReblock(t *testing.T, blocked object, issue string) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	oldBlock := a.blockEvidence0017(t)
	out := approvalConfirm(t, a.officer, entryAction(blocked, "BLOCK"))
	after := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	newBlock := a.blockEvidence0017(t)
	// 已有尝试、受阻状态和版本必须一致。
	if out["execution"] != "BLOCKED" || out["issue"] != issue || after.Version != before.Version+1 || after.IssueCode == nil || *after.IssueCode != issue ||
		after.State != "BLOCKED" || after.AttemptNo != before.AttemptNo || oldBlock.ID == newBlock.ID || newBlock.Edition != after.Version {
		t.Fatal("受阻重记未换证据或未保持执行状态")
	}
	// 新受阻换了依据，原证据原文及摘要必须完整保留。
	retained := db.HcmPerEvidence.GetX(ctx, oldBlock.ID)
	if oldBlock.Digest == newBlock.Digest || retained.Digest != oldBlock.Digest || !bytes.Equal(retained.Basis, oldBlock.Basis) {
		t.Fatal("旧依据被改写或重复登记相同依据")
	}
	return out
}

// TestPER0017Cancel 按原范围双人取消，先取消完成后来的锁不得改变已封原单。
func TestPER0017Cancel(t *testing.T) {
	a := move0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := cancel0017(a.ready, "CANCEL")
	a.reader.call(t, approvalPath+"preview", q, 403)
	waiting := approvalConfirm(t, a.checker, q)
	if waiting["execution"] != "READY" || db.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("首人取消意图提前释放")
	}
	second := cancel0017(waiting, "CONFIRM_CANCEL")
	a.checker.call(t, approvalPath+"preview", second, 403)
	approvalConfirm(t, a.officer, second)
	a.lock(t)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "BLOCK"), 409)
	a.closed(t)
}

// TestPER0017LockWins 先核实双人锁定须同事务作废尚未完成的异动取消。
func TestPER0017LockWins(t *testing.T) {
	a := move0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	stale := pendingAction(t, a.officer, cancel0017(waiting, "CONFIRM_CANCEL"))
	a.lock(t)
	blocked := approvalConfirm(t, a.officer, entryAction(waiting, "BLOCK"))
	a.blocked(t, blocked)
	a.officer.call(t, approvalPath+"change", stale, 409)
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "INVALID" {
		t.Fatal("先受阻仍保留双人取消资格")
	}
}

// TestPER0017ReadyLockCancel 已启锁但尚未登记受阻的待生效单仍可由两人取消。
func TestPER0017ReadyLockCancel(t *testing.T) {
	t.Run("锁先于首签", func(t *testing.T) {
		a := move0017(t)
		a.lock(t)
		a.cancelWhileLocked(t, approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL")))
	})
	t.Run("首签后启锁", func(t *testing.T) {
		a := move0017(t)
		waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
		a.lock(t)
		a.cancelWhileLocked(t, waiting)
	})
}

// cancelWhileLocked 复核不执行原异动，不能解锁或留下可继续办理的旧预留。
func (a *closing0017) cancelWhileLocked(t *testing.T, waiting object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if waiting["execution"] != "READY" || db.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("首签提前结束待生效异动")
	}
	q := cancel0017(waiting, "CONFIRM_CANCEL")
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.closed(t)
	// 保留原核准锁和旧任职，不得以解除锁定的方式完成取消。
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if e.AttemptNo != 0 || db.HcmPerPeriodLock.Query().OnlyX(ctx).RevokedAt != nil {
		t.Fatal("双人取消误派发或解锁")
	}
	a.statusAt(t, 0, "PROBATION")
}

// TestPER0017LockAtConfirm 预览后启锁，真实确认核实受阻时原子关闭首签，不得联系处理方。
func TestPER0017LockAtConfirm(t *testing.T) {
	a := move0017(t)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	q := pendingAction(t, a.officer, entryAction(waiting, "DISPATCH"))
	a.lock(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 当前预览仍须拒绝，不得凭失配的证明触发任何变更。
	a.officer.call(t, approvalPath+"preview", entryAction(waiting, "DISPATCH"), 409)
	bad := maps.Clone(q)
	_, bad["proof"] = digestSpec(t, q)
	a.officer.call(t, approvalPath+"change", bad, 409)
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("预览或错误签署令首签失效")
	}
	got := a.officer.call(t, approvalPath+"change", q, 200)
	a.blocked(t, got)
	a.blocked(t, a.officer.call(t, approvalPath+"change", q, 200))
	if db.HcmPerDecision.Query().OnlyX(ctx).State != "INVALID" {
		t.Fatal("确认查实锁定后未关闭待复核取消")
	}
}
