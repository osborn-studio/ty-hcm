// 到期封闭、清除和混件接办从正式定时入口执行，业务事实按 0055 已核场景合成。
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/pkg/entgo/viewer"
)

// purgeDueLast 合成离职末日，按上海时区六个月后到期。
var purgeDueLast = time.Date(2025, 12, 23, 0, 0, 0, 0, time.UTC)

// purgeDueAt 判定时点已晚于六个月保留期。
var purgeDueAt = time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)

// dueFixture56 一例一件已入职并确认离职的合成资料，清除入口只接收真实的期限和用途。
type dueFixture56 struct {
	db      *ent.Client         // 隔离库
	ctx     context.Context     // 系统视图
	keys    *data.PersonnelKeys // 正式装配的企业密钥
	store   data.SecretRepo     // 同一密钥的资料仓储
	ref     data.SecretRef      // 当前资料
	cmd     int64               // 原受理命令
	journal *journal56          // 测试用库外连续事件副本
}

// dueFacts56 建立账套、原单、入职结果和确认离职。
func dueFacts56(t *testing.T) *dueFixture56 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), database59(t)
	f := &dueFixture56{db: db, ctx: ctx, journal: newJournal56(1)}
	f.seedBook56()
	f.seedEntry56()
	f.seedExit56()
	ring, keys := dueKeys56(t)
	f.keys = keys
	f.store = data.SecretRepo{DB: db, Keys: ring}
	return f
}

// seedBook56 门店、账套和决策人只建立一次。
func (f *dueFixture56) seedBook56() {
	f.db.HcmBook.Create().SetID(2).SetTenantID(1).SetCode("b2").SetName("合成账套").SetStatus("ACTIVE").SetTimeZone("Asia/Shanghai").ExecX(f.ctx)
	f.db.OrgUnit.Create().SetID(1).SetTenantID(1).SetCode("A").SetName("合成门店").SetStatus("ON").SetLeaderID(7).ExecX(f.ctx)
	f.db.User.Create().SetID(7).SetTenantID(1).SetUsername("synthetic7").SetStatus("NORMAL").ExecX(f.ctx)
	f.db.Membership.Create().SetID(7).SetTenantID(1).SetUserID(7).SetOrgUnitID(1).SetStatus("ACTIVE").ExecX(f.ctx)
	f.db.HcmFlowRule.Create().SetTenantID(1).SetBookID(2).SetBusinessCode("PER").SetCompanyKey("synthetic").
		SetRuleKey("maintenance").SetFormKey("maintenance").SetValidFrom(purgeDueLast.AddDate(-1, 0, 0)).
		SetValidUntil(purgeDueLast.AddDate(1, 0, 0)).SetPublishedBy(7).SetPublishedAt(purgeDueLast).
		SetScopeSpec([]byte("{}")).SetNodes([]byte(`["maintenance"]`)).ExecX(f.ctx)
	f.db.HcmCase.Create().SetID(4).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey("entry").SetCurrentNo(1).ExecX(f.ctx)
	f.db.HcmCase.Create().SetID(6).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey("exit").SetCurrentNo(1).ExecX(f.ctx)
	f.db.HcmPersonBinding.Create().SetID(9).SetUserID(7).SetPersonKey("synthetic").SetEvidenceRef("proof").SetBoundAt(purgeDueLast).ExecX(f.ctx)
}

// seedEntry56 入职结果与实际工作区间一致。
func (f *dueFixture56) seedEntry56() {
	rev := f.revision56(4, "entry", "APPROVED", "subject")
	f.db.HcmPerPerson.Create().SetID(11).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).
		SetPersonKey("subject").SetPersonNo("0007").SetDisplayName("合成甲").SetState("ACTIVE").SetProofRef("proof").ExecX(f.ctx)
	f.db.HcmPerDocket.Create().SetTenantID(1).SetBookID(2).SetCaseID(4).SetRootCaseID(4).SetRevisionID(rev).
		SetKind("ENTRY").SetSubjectKey("subject").SetCompanyKey("synthetic").SetPersonID(11).SetEmploymentID(31).SetOrgID(1).
		SetOwnerMember(3).SetOwnerBindingID(9).SetStage("COMPLETED").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(digest56("entry")).SetForm([]byte("{}")).ExecX(f.ctx)
	f.db.HcmPerEmployment.Create().SetID(31).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetEmploymentNo("job-31").
		SetPersonID(11).SetEmployerKey("synthetic").SetRelationKind("LABOR").SetRelationProof("proof").SetLastEventID(1).
		SetValidFrom(purgeDueLast.AddDate(-1, 0, 0)).SetValidUntil(purgeDueLast.AddDate(0, 0, 1)).SetEpisodeKey("episode").ExecX(f.ctx)
	f.db.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetSegmentNo("segment").SetEmploymentID(31).
		SetKind("PRIMARY").SetOrgID(1).SetWorksiteKey("store").SetSiteZone("Asia/Shanghai").SetPositionKey("post").SetShareKey("share").
		SetFte("1").SetQuotaKey("quota").SetOccupancyKey("unit").SetPayGroup("group").SetPayorKey("synthetic").SetCurrency("CNY").
		SetProofRef("proof").SetValidFrom(purgeDueLast.AddDate(-1, 0, 0)).SetValidUntil(purgeDueLast.AddDate(0, 0, 1)).ExecX(f.ctx)
}

// seedExit56 确认离职、实际结束与停权回执齐备。
func (f *dueFixture56) seedExit56() {
	rev := f.revision56(6, "exit", "APPROVED", "subject")
	f.db.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(2).SetEmploymentID(31).SetRevisionID(rev).SetApprovalID(rev).
		SetLastDay(purgeDueLast).SetSubmitBindingID(9).SetState("CONFIRMED").SetCutAt(purgeDueLast.AddDate(0, 0, 1)).SetCutKey("cut").ExecX(f.ctx)
	f.db.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(rev).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey("exit").SetExecutorKey("synthetic").SetHandlerCode("PER_TERM").SetEffectKey("exit").SetInputDigest(digest56("exit")).
		SetDueAt(purgeDueLast).SetState("APPLIED").SetFinishedAt(purgeDueLast.AddDate(0, 0, 7)).SetReceiptKey("receipt").SetResultRef("result").ExecX(f.ctx)
}

// revision56 已批修订具备原受理依据。
func (f *dueFixture56) revision56(caseID int64, form, state, subject string) int64 {
	return f.db.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(caseID).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetFormKey(form).SetFormVersion("v1").SetPayload([]byte("{}")).SetSubjectKey(subject).
		SetApprovalState(state).SetUpdatedAt(purgeDueLast).SetDecidedAt(purgeDueLast).SetSubmittedAt(purgeDueLast).
		SetSubmitterBindingID(9).SetAcceptNo("synthetic-" + form).SetFlowRuleID(1).SetSnapshot([]byte("{}")).SaveX(f.ctx).ID
}

// write56 通过正式资料写入登记一件证件照片及用途。
func (f *dueFixture56) write56(t *testing.T) {
	t.Helper()
	cmd := f.db.HcmCommand.Create().SetTenantID(1).SetBookID(2).SetActorKey("m1").SetActionCode("PER_ASSET").SetObjectKey("subject").
		SetRequestKey("req").SetRequestDigest(digest56("req")).SetTraceID("trace").SetOutcome("COMPLETED").SetResultRef("result").SaveX(f.ctx)
	// 资料写入与用途登记在同一事务提交。
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	use := data.SecretUse{Tenant: 1, Book: 2, Command: cmd.ID, Case: 4, Person: 11, Subject: "subject", Company: "synthetic", Scope: "asset"}
	ref, err := f.store.Write(f.ctx, tx, data.SecretWrite{Use: use, Item: "ASSET", Plain: []byte("synthetic-image")})
	if err != nil {
		t.Fatal("合成资料写入失败", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal("合成资料提交失败", err)
	}
	// 原件登记同时保留人员归属、不可逆标记及照片分类。
	f.ref, f.cmd = ref, cmd.ID
	f.db.HcmPerSecret.UpdateOneID(ref.ID).SetMarker(digest56("irreversible")).ExecX(f.ctx)
	f.db.HcmPerAsset.Create().SetTenantID(1).SetSecretID(ref.ID).SetCategory("ID_BOTH").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte(`{"category":"ID_BOTH"}`)).SetFirstAt(time.Now().UTC()).SetSizeBytes(15).ExecX(f.ctx)
	f.db.HcmPerRetention.Update().Where(hcmperretention.SecretID(ref.ID)).SetEmploymentID(31).ExecX(f.ctx)
}

// grantLeader56 为 7 号负责人登记当前有效的人事办理直授，混合件调度测试使用。
func (f *dueFixture56) grantLeader56(t *testing.T) {
	t.Helper()
	link := f.leaderCatalog56(t)
	f.db.HcmDirectGrant.Create().SetTenantID(1).SetBookID(2).SetUserID(7).SetMembershipID(7).SetBindingID(9).
		SetAssignedBy(7).SetVersion(1).SetValidFrom(purgeDueAt.AddDate(-1, 0, 0)).SetValidUntil(purgeDueAt.AddDate(1, 0, 0)).
		SetDateFrom(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)).SetDateTo(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)).
		SetPermissionID(link.PermissionID).SetMenuID(link.MenuID).SetMenuEnabled(true).SetItemID("per.entry").SetObjectID("1").SetSourceVersion("v1").
		SetScopeKind("STORE").SetScopeKey("1").SetEffect("ALLOW").SetResourceCode("personnel").SetActionCode("entry").
		SetFieldPolicy([]byte(`{"staffNo":["write"],"name":["write"]}`)).SetStateSet([]byte(`["DRAFT"]`)).SetFlowAction("submit").SetNodeCode("submit").
		SetCeiling([]byte(`[{"kind":"STORE","key":"1","group":"","source":"v1"}]`)).SetReason("proof").ExecX(f.ctx)
}

// addMixed56 同一原件另立他人用途，构成待拆的整件。
func (f *dueFixture56) addMixed56(t *testing.T) {
	t.Helper()
	f.db.HcmPerRetention.Create().SetTenantID(1).SetBookID(2).SetSecretID(f.ref.ID).SetScopeKey("asset-other").
		SetFromAt(time.Now().UTC()).SetState("OPEN").SetSubjectKey("other").SetCompanyKey("synthetic").SetCaseID(4).ExecX(f.ctx)
}

// runDue56 从正式定时入口执行一轮，重复与并发均由调用方决定。
func (f *dueFixture56) runDue56(t *testing.T) (int, error) {
	t.Helper()
	return RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: f.journal, dispatchNow: func() time.Time { return purgeDueAt }})
}

// row56 读取当前资料行。
func (f *dueFixture56) row56() *ent.HcmPerSecret {
	return f.db.HcmPerSecret.GetX(f.ctx, f.ref.ID)
}

// dueKeyRow56 与正式库外密钥登记使用相同结构。
type dueKeyRow56 struct {
	Item                  string // 合成资料用途。
	envelope.EnvelopeKeys        // 本次随机密钥和校验值。
}

// dueKeys56 以正式密钥文件装入企业簿，同时返回同一密钥索引。
func dueKeys56(t *testing.T) (*data.SecretKeys, *data.PersonnelKeys) {
	t.Helper()
	var k envelope.EnvelopeKeys
	k.Tenant, k.Version = 1, 1
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	ring, err := data.NewSecretKeys([]data.SecretKey{{Item: "ASSET", Keys: k}})
	if err != nil {
		t.Fatal("合成密钥登记失败", err)
	}
	// 正式文件加载器再次核验同一套登记。
	path := writeDueKeyFile56(t, k)
	keys, err := data.LoadPersonnelKeys(path)
	if err != nil {
		t.Fatal("合成密钥文件读取失败", err)
	}
	return ring, keys
}

// writeDueKeyFile56 将本例密钥按正式结构写入私有临时文件。
func writeDueKeyFile56(t *testing.T, k envelope.EnvelopeKeys) string {
	t.Helper()
	body, err := json.Marshal([]dueKeyRow56{{Item: "ASSET", EnvelopeKeys: k}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "keys.json")
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// digest56 只用于合成摘要字段。
func digest56(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// TestPER0056ScheduledPurge 到期后先封闭再清除，重复与并发执行不产生第二份清除。
func TestPER0056ScheduledPurge(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	if err := f.expired56(); err != nil {
		t.Fatal(err)
	}
	// 首次 OPEN/SEALED 前同时启动两个调度方，只允许一次清除事件。
	concurrentFirstPurge56(t, f)
	f.assertPurged56(t)
	// 同一轮再次执行只核对既有回执。
	if again, err := f.runDue56(t); err != nil || again != 0 || f.row56().EraseState != "PURGED" {
		t.Fatal("重复执行产生第二份清除", again, err)
	}
	// 已清除后并发也只回读同一回执，且不吞错误。
	concurrentRepeatPurge56(t, f)
	f.assertPurged56(t)
}

// concurrentFirstPurge56 首次清理前同时进入两个调度方，核对一次封闭和一次清除。
func concurrentFirstPurge56(t *testing.T, f *dueFixture56) {
	t.Helper()
	total, err := concurrentPurgeRuns56(t, f)
	if err != nil {
		t.Fatal("首次并发清除失败", err)
	}
	// 两个并发方合计只允许一次成功计数和一条 PURGED 回执。
	if total != 1 || f.journal.stageCount("PURGED") != 1 || f.journal.stageCount("SEALED") != 1 {
		t.Fatalf("首次并发产生重复清除：done=%d 事件=%+v", total, f.journal.stages)
	}
}

// concurrentRepeatPurge56 已清除后并发只回读原回执，并显式检查每个错误。
func concurrentRepeatPurge56(t *testing.T, f *dueFixture56) {
	t.Helper()
	// 已清除后本轮不再产生计数，但每个竞争方都必须返回成功。
	if _, err := concurrentPurgeRuns56(t, f); err != nil || f.row56().EraseState != "PURGED" {
		t.Fatal("重复并发回读失败", err)
	}
}

// purgeRun56 单次并发调度的计数和错误。
type purgeRun56 struct {
	total int
	err   error
}

// concurrentPurgeRuns56 共用启动屏障并发执行两轮，返回总计数及首个错误。
func concurrentPurgeRuns56(t *testing.T, f *dueFixture56) (int, error) {
	t.Helper()
	start := make(chan struct{})
	runs := make(chan purgeRun56, 2)
	for range 2 {
		go func() {
			<-start
			// 每轮独立执行，计数和错误分别回传。
			n, err := f.runDue56(t)
			runs <- purgeRun56{total: n, err: err}
		}()
	}
	close(start)
	total, first := 0, error(nil)
	for range 2 {
		r := <-runs
		total += r.total
		if r.err != nil && first == nil {
			first = r.err
		}
	}
	return total, first
}

// expired56 入口前按真实计期确认该用途确实到期。
func (f *dueFixture56) expired56() error {
	row := f.db.HcmPerRetention.Query().Where(hcmperretention.SecretID(f.ref.ID)).OnlyX(f.ctx)
	use := data.PurgeUse{Tenant: 1, ID: row.ID, Version: row.Version}
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	clock := data.RetentionRepo{}.At(purgeDueAt)
	_, err = clock.Classify(f.ctx, tx, []data.PurgeUse{use})
	return err
}

// assertPurged56 只看可核状态：载体已清、用途关闭、不可逆标记与人员归属仍在。
func (f *dueFixture56) assertPurged56(t *testing.T) {
	t.Helper()
	f.assertPurgedUses56(t, 1)
}

// assertPurgedUses56 清除只能撤用，不得丢失任一原用途。
func (f *dueFixture56) assertPurgedUses56(t *testing.T, count int) {
	t.Helper()
	row := f.row56()
	asset := f.db.HcmPerAsset.Query().Where(hcmperasset.SecretID(row.ID)).CountX(f.ctx)
	cleared := f.db.HcmPerSecret.Query().Where(hcmpersecret.ID(row.ID), hcmpersecret.CipherIsNil(), hcmpersecret.ObjectKeyIsNil()).CountX(f.ctx)
	if row.EraseState != "PURGED" || row.PurgedAt == nil || cleared != 1 || asset != 1 {
		t.Fatal("资料未按库内载体清除")
	}
	uses := f.db.HcmPerRetention.Query().Where(hcmperretention.SecretID(row.ID))
	if row.Marker == nil || row.PersonID == nil || *row.PersonID != 11 || uses.Clone().CountX(f.ctx) != count || uses.Where(hcmperretention.State("CLOSED")).CountX(f.ctx) != count {
		t.Fatal("不可逆标记或人员归属被改动")
	}
}

// TestPER0056ScheduledExternal 外置载体没有删除者时保持封闭待核，不改动任何行。
func TestPER0056ScheduledExternal(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.db.HcmPerSecret.UpdateOneID(f.ref.ID).ClearCipher().SetObjectKey("synthetic-external").ExecX(f.ctx)
	if _, err := f.runDue56(t); err == nil {
		t.Fatal("外置载体被库内清除")
	}
	row := f.row56()
	if row.EraseState != "OPEN" || row.ObjectKey == nil || *row.ObjectKey != "synthetic-external" {
		t.Fatal("外置载体行被改动")
	}
}

// TestPER0056ScheduledMixed 整件未拆清时按原经办部门接办一次，同日重入不重复。
func TestPER0056ScheduledMixed(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.addMixed56(t)
	f.grantLeader56(t)
	if _, err := f.runDue56(t); err != nil {
		t.Fatal(err)
	}
	first := f.db.HcmPerDelivery.Query().Order(ent.Asc(hcmperdelivery.FieldID)).AllX(f.ctx)
	if len(first) != 1 || first[0].Kind != "MIXED_ASSIGN" || first[0].TargetRef != "HR/1/7" || first[0].State != "PENDING" {
		t.Fatal("混件未按原部门接办", len(first))
	}
	// 第二次执行同日不新增投递。
	if _, err := f.runDue56(t); err != nil {
		t.Fatal(err)
	}
	if n := f.db.HcmPerDelivery.Query().CountX(f.ctx); n != 1 {
		t.Fatal("同日重复接办", n)
	}
	assertMixedReminder56(t, f)
}

// assertMixedReminder56 次日只在系统内补一条提醒，同日重入仍不重复。
func assertMixedReminder56(t *testing.T, f *dueFixture56) {
	t.Helper()
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt.AddDate(0, 0, 1), Journal: f.journal, dispatchNow: func() time.Time { return purgeDueAt.AddDate(0, 0, 1) }}); err != nil {
		t.Fatal("次日提醒失败", err)
	}
	rows := f.db.HcmPerDelivery.Query().Order(ent.Asc(hcmperdelivery.FieldID)).AllX(f.ctx)
	if len(rows) != 2 || rows[1].Kind != "MIXED_REMIND" || rows[1].State != "PENDING" {
		t.Fatal("次日未生成系统内提醒", len(rows))
	}
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt.AddDate(0, 0, 1), Journal: f.journal, dispatchNow: func() time.Time { return purgeDueAt.AddDate(0, 0, 1) }}); err != nil {
		t.Fatal(err)
	}
	if n := f.db.HcmPerDelivery.Query().CountX(f.ctx); n != 2 {
		t.Fatal("提醒在同日重复登记", n)
	}
}

// TestPER0056ScheduledKeepsName 清理只去载体，姓名、工号与任职不进入清除范围。
func TestPER0056ScheduledKeepsName(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	if _, err := f.runDue56(t); err != nil {
		t.Fatal(err)
	}
	person := f.db.HcmPerPerson.GetX(f.ctx, 11)
	if person.DisplayName != "合成甲" || person.PersonNo != "0007" || f.db.HcmPerEmployment.GetX(f.ctx, 31).EmploymentNo != "job-31" {
		t.Fatal("清除改动了不可逆标记以外的资料")
	}
}

// leaderCatalog56 按正式办理条件准备合成授权目录与平台菜单投影。
func (f *dueFixture56) leaderCatalog56(t *testing.T) scopeitem.Link {
	t.Helper()
	f.db.HcmBook.UpdateOneID(2).SetStatus("ENABLED").ExecX(f.ctx)
	f.db.HcmAccountEpoch.Create().SetID(7).ExecX(f.ctx)
	const catalog = `[{"tenantId":1,"bookId":"2","version":"v1","managers":[],"items":[
	{"id":"per.entry","name":"办理入职","resource":"personnel","action":"entry","profile":{"fields":{"staffNo":["write"],"name":["write"]},"states":["DRAFT"],"flow":"submit","node":"submit"},
	"objects":[{"id":"1","name":"合成门店","kind":"STORE","key":"1","group":""}]}]}]`
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", path)
	return f.leaderMenu56(t)
}

// leaderMenu56 与正式目录共用同一平台权限和菜单映射。
func (f *dueFixture56) leaderMenu56(t *testing.T) scopeitem.Link {
	t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	link, err := scopeitem.Ensure(f.ctx, tx, scopeitem.Item{Resource: "personnel", Action: "entry", Name: "办理入职"})
	if err != nil || tx.Commit() != nil {
		t.Fatal("登记授权目录失败", err)
	}
	return link
}
