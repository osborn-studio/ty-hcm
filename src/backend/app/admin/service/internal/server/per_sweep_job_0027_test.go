// 暂存清理作业经配置命令两人登记和停用，再由后台清理任务按登记结果办理。
package server_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	platformcrypto "github.com/tx7do/go-utils/crypto"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cm "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	ex "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	pb "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// sweepOffice27 准备人和核对人各用自己的账号，后台清理用同一家企业的合成密钥。
type sweepOffice27 struct {
	*approvalEnv
	keys     *data.PersonnelKeys // 后台清理任务使用的企业密钥目录
	preparer cfgAccount          // 准备人
	reviewer cfgAccount          // 核对人
	plain    cfgAccount          // 没有配置权限的账号
	parts    int64               // 已造的上传数，用来分配编号
}

// startSweep27 装好完整的数据库保护，登记结果必须通过真实约束。
func startSweep27(t *testing.T) *sweepOffice27 {
	t.Helper()
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	maker, checker, plain := cfgStdAccounts(t, a)
	return &sweepOffice27{approvalEnv: a, keys: keysFormal0037(t, "TEMP"), preparer: maker, reviewer: checker, plain: plain}
}

// sweepDraft27 起草一份登记或停用，内容里只有开关不同。
func sweepDraft27(t *testing.T, a *approvalEnv, revision int64, enabled bool) directory.PolicyCommand {
	t.Helper()
	q := a.publication11(t, "APPROVAL", "SWEEP", object{"enabled": enabled})
	zone, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	q.Draft.Key, q.Draft.Revision, q.Draft.Proof = "upload-sweep-1", revision, "sweep-proof-27"
	q.Draft.From = time.Now().In(zone).Format(time.DateOnly)
	return q
}

// actorOf 用命令测试的口令登录，供同时办理的场景直接调用配置事务。
func (o *sweepOffice27) actorOf(t *testing.T, acc cfgAccount) directory.SelfAccess {
	t.Helper()
	sealed, err := platformcrypto.AesEncrypt([]byte(acc.secret), []byte(o.key), []byte(o.key))
	ensure(t, err)
	login := object{"username": acc.name, "password": base64.StdEncoding.EncodeToString(sealed)}
	return configActor11(t, &fixture{db: o.db, key: o.key, login: login})
}

// submitted 用配置命令提交，返回核对人查看到的待核版本。
func (o *sweepOffice27) submitted(t *testing.T, revision int64, enabled bool) map[string]any {
	t.Helper()
	got := o.submit(t, o.preparer, sweepDraft27(t, o.approvalEnv, revision, enabled))
	return cfgPending(t, o.view(t, o.reviewer, got["policyId"]))
}

// registeredFrom 两人办完登记，生效日相对今天前后挪几天，返回政策原号。
func (o *sweepOffice27) registeredFrom(t *testing.T, days int) int64 {
	t.Helper()
	q := sweepDraft27(t, o.approvalEnv, 1, true)
	day, err := time.Parse(time.DateOnly, q.Draft.From)
	ensure(t, err)
	q.Draft.From = day.AddDate(0, 0, days).Format(time.DateOnly)
	pending := cfgPending(t, o.view(t, o.reviewer, o.submit(t, o.preparer, q)["policyId"]))
	got, err := o.decide(t, o.reviewer, cfgDecisionArg{op: "confirm", pending: pending})
	ensure(t, err)
	return parseID(t, got["policyId"])
}

// stagedPart27 一条上传和它的私有加密分块。
type stagedPart27 struct {
	upload int64  // 上传编号
	key    string // 分块文件名
}

// staged 写入真实的分块文件。ATTACHED 是已归单，RECEIVING 是还在用。
func (o *sweepOffice27) staged(t *testing.T, state string) stagedPart27 {
	t.Helper()
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	o.parts++
	id, now := 900000+o.parts, time.Now().UTC()
	cmd := db.HcmCommand.Query().Where(cm.BookID(o.book.ID)).FirstX(ctx)
	me, area := o.actorOf(t, o.preparer).User, perstore.PartArea{Tenant: 1, Upload: id}
	binding := db.HcmPersonBinding.Query().Where(pb.UserID(int64(me.UserID)), pb.EndedAtIsNil()).OnlyIDX(ctx)
	digest := sha256.Sum256([]byte("synthetic-part"))
	sum := hex.EncodeToString(digest[:])
	// 首传的根就是自己，截止时间还有一天。
	db.HcmPerUpload.Create().SetID(id).SetRootID(id).SetTenantID(1).SetBookID(o.book.ID).SetMemberID(int64(me.MembershipID)).SetBindingID(binding).
		SetActorKey("synthetic").SetCommandID(cmd.ID).SetAttempt(1).SetTargetKey("sweep27").SetFirstAt(now).SetDeadline(now.AddDate(0, 0, 1)).
		SetExpectedDigest(sum).SetState(state).ExecX(ctx)
	part := stagedPart27{id, area.NewKey()}
	ensure(t, area.Put(part.key, []byte("synthetic-part")))
	db.HcmPerPart.Create().SetTenantID(1).SetBookID(o.book.ID).SetUploadID(id).SetOrdinal(1).SetObjectKey(part.key).
		SetDigest(sum).SetSizeBytes(14).SetState("READY").ExecX(ctx)
	return part
}

// exists 看分块文件还在不在，不看数据库状态。
func (p stagedPart27) exists() bool {
	_, err := (perstore.PartArea{Tenant: 1, Upload: p.upload}).Sealed(p.key)
	return err == nil
}

// sweep 跑一轮后台清理，和每分钟的任务用同一个入口。
func (o *sweepOffice27) sweep(t *testing.T) (int, error) {
	t.Helper()
	return service.RunDueUploadSweeps(viewer.NewSystemViewerContext(t.Context()), o.db.Client, o.keys, time.Now().UTC())
}

// jobs 查本企业的清理作业，空状态表示全部。
func (o *sweepOffice27) jobs(t *testing.T, state string) []*ent.HcmExecution {
	t.Helper()
	q := o.db.Client.HcmExecution.Query().Where(ex.TenantID(1), ex.HandlerCode("PER_UPLOAD_SWEEP"), ex.EffectKey("SWEEP"))
	if state != "" {
		q.Where(ex.State(state))
	}
	return q.Order(ent.Asc(ex.FieldID)).AllX(viewer.NewSystemViewerContext(t.Context()))
}

// sweepRows27 登记会动到的全部表。拒绝之后每个数都不能变。
type sweepRows27 struct {
	requested, confirmed, commands, events, cases, revisions, rules, jobs int // 各表行数
}

// rows 一次数完，供拒绝前后对比。
func (o *sweepOffice27) rows(t *testing.T) sweepRows27 {
	t.Helper()
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	return sweepRows27{
		requested: db.HcmPerPolicy.Query().Where(hcmperpolicy.State("REQUESTED")).CountX(ctx),
		confirmed: db.HcmPerPolicy.Query().Where(hcmperpolicy.State("CONFIRMED")).CountX(ctx),
		commands:  db.HcmCommand.Query().Where(cm.ActionCodeHasPrefix("PER_CONFIG_")).CountX(ctx),
		events:    db.HcmEvent.Query().Where(ev.ObjectKeyHasPrefix("policy:")).CountX(ctx),
		cases:     db.HcmCase.Query().CountX(ctx), revisions: db.HcmRevision.Query().CountX(ctx),
		rules: db.HcmFlowRule.Query().CountX(ctx), jobs: db.HcmExecution.Query().CountX(ctx),
	}
}

// lacksSweep 看备齐检查有没有把清理作业列为缺项。
func (o *sweepOffice27) lacksSweep(t *testing.T) bool {
	t.Helper()
	got := cfgReadinessCheck(t, o.approvalEnv, o.preparer, []string{"co1"})
	company := got["companies"].([]any)[0].(object)
	text := cfgJSON(t, company["missing"])
	// 缺项必须写清是什么，并且是必需项。
	if strings.Contains(text, `"code":"UPLOAD_SWEEP"`) {
		require.Contains(t, text, "上传暂存清理作业")
		require.Equal(t, false, company["ready"])
		return true
	}
	return false
}

// TestSweepRegister0027 T1、T2、T6、T8：只提交不清，确认后清已归单的，还在用的不动，缺项随之消失。
func TestSweepRegister0027(t *testing.T) {
	o := startSweep27(t)
	pending := o.submitted(t, 1, true)
	filed, open := o.staged(t, "ATTACHED"), o.staged(t, "RECEIVING")
	// 只有准备人提交，后台照旧拒绝，缺项仍在。
	_, err := o.sweep(t)
	require.Error(t, err)
	require.True(t, filed.exists() && open.exists())
	require.True(t, o.lacksSweep(t))
	_, err = o.decide(t, o.reviewer, cfgDecisionArg{op: "confirm", pending: pending})
	ensure(t, err)
	// 下一轮只清已归单的分块。
	done, err := o.sweep(t)
	ensure(t, err)
	require.Positive(t, done)
	require.False(t, filed.exists())
	require.True(t, open.exists())
	require.False(t, o.lacksSweep(t))
	o.checkBasis(t, parseID(t, pending["policyId"]))
}

// checkBasis 从作业倒查原单、核准修订和流程依据，每一处都要指回这次两人核对。
func (o *sweepOffice27) checkBasis(t *testing.T, policy int64) {
	t.Helper()
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	p, rows := db.HcmPerPolicy.GetX(ctx, policy), o.jobs(t, "READY")
	require.Len(t, rows, 1)
	rev := db.HcmRevision.GetX(ctx, rows[0].RevisionID)
	root, rule := db.HcmCase.GetX(ctx, rev.CaseID), db.HcmFlowRule.GetX(ctx, *rev.FlowRuleID)
	require.Equal(t, []any{"PER", "co1", rev.RevisionNo}, []any{root.BusinessCode, root.CompanyKey, root.CurrentNo})
	// 送审人是准备人，核准人和核准时刻取自核对结果。
	require.Equal(t, *p.MakerBindingID, *rev.SubmitterBindingID)
	require.Equal(t, *p.CheckerBindingID, rev.OwnerBindingID)
	require.True(t, rev.DecidedAt.Equal(*p.DecisionAt) && rule.PublishedAt.Equal(*p.DecisionAt))
	require.Equal(t, int64(db.HcmPersonBinding.GetX(ctx, *p.CheckerBindingID).UserID), rule.PublishedBy)
	require.Contains(t, string(rule.Nodes), per.ConfigConfirm)
	o.checkAudit(t, p, rev)
}

// checkAudit 依据编号和政策原号写在修订里，审计能从命令查到。
func (o *sweepOffice27) checkAudit(t *testing.T, p *ent.HcmPerPolicy, rev *ent.HcmRevision) {
	t.Helper()
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	var body map[string]any
	ensure(t, json.Unmarshal(rev.Payload, &body))
	require.Equal(t, []any{float64(p.ID), "sweep-proof-27", p.Digest}, []any{body["policy"], body["proof"], body["digest"]})
	command := db.HcmCommand.GetX(ctx, parseID(t, body["command"]))
	require.Equal(t, "PER_CONFIG_CONFIRM", command.ActionCode)
	require.True(t, db.HcmEvent.Query().Where(ev.CommandID(command.ID)).ExistX(ctx))
}

// revoked 给账号核对权，再撤掉。
func (o *sweepOffice27) revoked(t *testing.T, acc cfgAccount) {
	t.Helper()
	id := float64(o.userID(t, acc.name))
	grant := perDirect(t, o.fixture, id, per.ConfigConfirm)
	revokePolicy11(t, &approvalEnv{matchEnv: o.matchEnv, account: id}, grant)
}

// TestSweepDenied0027 T3：自己核对自己、没有权限、已撤权都拒绝，库里一行不变。
func TestSweepDenied0027(t *testing.T) {
	o := startSweep27(t)
	perDirect(t, o.fixture, float64(o.userID(t, o.preparer.name)), per.ConfigConfirm)
	// 没有准备权的人不能提交。
	before := o.rows(t)
	_, err := o.cli(t, o.plain, cfgSubmitInput(o.plain.name, o.book.ID, sweepDraft27(t, o.approvalEnv, 1, true)))
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Equal(t, before, o.rows(t))
	pending := o.submitted(t, 1, true)
	before = o.rows(t)
	// 准备人同时有核对权也不行，普通账号也不行。
	o.assertDenied(t, o.preparer, pending, "同一个人登记又确认")
	o.assertDenied(t, o.plain, pending, "没有核对权的账号确认")
	o.revoked(t, o.plain)
	o.assertDenied(t, o.plain, pending, "撤权后仍能确认")
	require.Equal(t, before, o.rows(t))
	require.Empty(t, o.jobs(t, ""))
}

// TestSweepRepeat0027 T4：同一请求重试返回原受理号，换请求号重复办理被拒，始终只有一条作业。
func TestSweepRepeat0027(t *testing.T) {
	o := startSweep27(t)
	maker, checker := o.actorOf(t, o.preparer), o.actorOf(t, o.reviewer)
	first := sweepDraft27(t, o.approvalEnv, 1, true)
	id := configTwice11(t, maker, first)
	// 还有待核稿时，换一个请求号再交也不收。
	again := sweepDraft27(t, o.approvalEnv, 2, true)
	configDenied11(t, maker, again)
	decision := policyDecision11(t, o.approvalEnv, id, 0)
	require.Equal(t, id, configTwice11(t, checker, decision))
	decision.Request = rand.Text()
	configDenied11(t, checker, decision)
	// 已经登记好了，再登记一次也不收。
	before := o.rows(t)
	again.Request = rand.Text()
	configDenied11(t, maker, again)
	require.Equal(t, before, o.rows(t))
	require.Len(t, o.jobs(t, ""), 1)
}

// TestSweepRace0027 T4：准备人同时交两次、两位核对人同时确认，都只留一份结果。
func TestSweepRace0027(t *testing.T) {
	o := startSweep27(t)
	maker, checker := o.actorOf(t, o.preparer), o.actorOf(t, o.reviewer)
	perDirect(t, o.fixture, float64(o.userID(t, o.plain.name)), per.ConfigConfirm)
	other := o.actorOf(t, o.plain)
	// 两次提交用不同的请求号，数据库里只能有一份待核稿。
	one, two := sweepDraft27(t, o.approvalEnv, 1, true), sweepDraft27(t, o.approvalEnv, 1, true)
	raceDecisions11(t, maker, maker, [2]directory.PolicyCommand{one, two})
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := o.db.Client.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKey("upload-sweep-1")).OnlyIDX(ctx)
	// 两位核对人看的是同一个待核版本，只有先到的一位办成。
	left, right := policyDecision11(t, o.approvalEnv, id, 0), policyDecision11(t, o.approvalEnv, id, 0)
	raceDecisions11(t, checker, other, [2]directory.PolicyCommand{left, right})
	require.Len(t, o.jobs(t, ""), 1)
	o.checkBasis(t, id)
}

// TestSweepStop0027 T5：停用也要两人。停用后不再清，已有分块原样保留，之后可以重新登记。
func TestSweepStop0027(t *testing.T) {
	o := startSweep27(t)
	first := o.registeredFrom(t, -1)
	stop := o.submitted(t, 2, false)
	// 只提交停用，作业照常有效。
	require.Len(t, o.jobs(t, "READY"), 1)
	o.assertDenied(t, o.preparer, stop, "准备人自己确认停用")
	o.stopped(t, stop, first)
	filed := o.staged(t, "ATTACHED")
	_, err := o.sweep(t)
	require.Error(t, err)
	require.True(t, filed.exists())
	require.True(t, o.lacksSweep(t))
	o.checkStopped(t, parseID(t, stop["policyId"]))
	o.resume(t, parseID(t, stop["policyId"]))
	require.False(t, filed.exists())
}

// stopped 登记是昨天生效的，隔日停用用确认，并写明接的是哪一版。
func (o *sweepOffice27) stopped(t *testing.T, pending map[string]any, previous int64) {
	t.Helper()
	in := cfgDecisionInput(o.reviewer.name, o.book.ID, cfgDecisionArg{op: "confirm", pending: pending})
	in["decision"].(map[string]any)["previous"] = fmt.Sprint(previous)
	_, err := o.cli(t, o.reviewer, in)
	ensure(t, err)
}

// resume 停用当天又重新登记，用作废接续，再跑一轮清掉积压的分块。
func (o *sweepOffice27) resume(t *testing.T, previous int64) {
	t.Helper()
	back := o.submitted(t, 3, true)
	_, err := o.decide(t, o.reviewer, cfgDecisionArg{op: "void", pending: back, previous: previous})
	ensure(t, err)
	_, err = o.sweep(t)
	ensure(t, err)
	require.Len(t, o.jobs(t, "READY"), 1)
}

// checkStopped 停用留下命令号、时间和依据，原来的原单和修订不改。
func (o *sweepOffice27) checkStopped(t *testing.T, policy int64) {
	t.Helper()
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := o.jobs(t, "")
	require.Len(t, rows, 1)
	require.Equal(t, "TERMINATED", rows[0].State)
	require.NotNil(t, rows[0].FinishedAt)
	require.Equal(t, "PER_CONFIG_CONFIRM", db.HcmCommand.GetX(ctx, *rows[0].TerminateCommandID).ActionCode)
	require.Contains(t, *rows[0].EvidenceRef, cfgJSON(t, policy))
	require.Equal(t, "APPROVED", db.HcmRevision.GetX(ctx, rows[0].RevisionID).ApprovalState)
}

// TestSweepInvalid0027 换键、预约日期、设截止日、没有依据编号、没登记就停用，提交时就拒绝。
func TestSweepInvalid0027(t *testing.T) {
	o := startSweep27(t)
	maker := o.actorOf(t, o.preparer)
	before := o.rows(t)
	// 每次只改一处，其余内容都合格。
	for name, change := range map[string]func(*perstore.PolicyDraft){
		"换一个规则键": func(d *perstore.PolicyDraft) { d.Key = "upload-sweep-other" },
		"预约以后生效": func(d *perstore.PolicyDraft) { d.From = "2099-01-01" },
		"自己设截止日": func(d *perstore.PolicyDraft) { d.Until = "2099-01-01" },
		"没有依据编号": func(d *perstore.PolicyDraft) { d.Proof = "" },
		"没登记就停用": func(d *perstore.PolicyDraft) { d.Spec = []byte(strings.Replace(string(d.Spec), "true", "false", 1)) },
	} {
		q := sweepDraft27(t, o.approvalEnv, 1, true)
		change(q.Draft)
		if got, err := maker.ConfigurePolicy(t.Context(), q); got != nil || err == nil {
			t.Errorf("%s：仍被受理", name)
		}
	}
	require.Equal(t, before, o.rows(t))
}

// TestSweepRollback0027 确认时作业写不进去，政策、原单、修订和流程依据要一起退回。
func TestSweepRollback0027(t *testing.T) {
	o := startSweep27(t)
	pending := o.submitted(t, 1, true)
	before, broken := o.rows(t), errors.New("作业写入失败")
	// 只让最后一步失败，前面几步都已经在事务里写过。
	o.db.Client.HcmExecution.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, broken })
	})
	_, err := o.decide(t, o.reviewer, cfgDecisionArg{op: "confirm", pending: pending})
	require.ErrorIs(t, err, broken)
	require.Equal(t, before, o.rows(t))
}
