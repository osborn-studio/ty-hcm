// 同一选账服务串联实际送审、逐件传送、核看和批准，仅计期与照片内容为合成数据。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v2/transport"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// originals21 从已登录的实际服务取授权和处理人。
type originals21 struct {
	*approvalEnv
	verifyGrant object            // 合成核验授权回执，用于撤权测试。
	store       data.SecretRepo   // 隔离密钥和同一个连接池。
	d           *ent.HcmPerDocket // 当前登记。
	file        per.Original      // 最新受控引用。
	body        []byte            // 随机像素。
}

// Classify 只给本次隔离模式中传入的用途出具保留结论。
func (o *originals21) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := map[data.PurgeUse]data.PurgeDecision{}
	for _, u := range uses {
		out[u] = data.PurgeKeep
	}
	return out, nil
}

// scopes 合成件均为单人证件原件。
func (o *originals21) scopes(_ context.Context, _ *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	out := map[data.SecretLink]per.PurgeScope{}
	for _, k := range links {
		out[k] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// realOriginals21 移除 0015 替身，密钥仅在本次用例中随机生成。
func realOriginals21(t *testing.T) *originals21 {
	t.Helper()
	return realOriginalsWith21(t, approvalAt(t, originalCatalog0015, "4001"))
}

// realOriginalsWith21 同一套真实仓储可接不同合成目录，断言不因目录分叉。
func realOriginalsWith21(t *testing.T, env *approvalEnv) *originals21 {
	t.Helper()
	o := &originals21{approvalEnv: env}
	o.platform.ApprovalViews = nil
	// 原件与逐项核验说明使用同一企业的隔离密钥和匹配键。
	keys, err := originalKeys21(t)
	ensure(t, err)
	// 隔离密钥只挂在本场景的仓储，不落到其他实例。
	o.store = data.SecretRepo{DB: o.db.Client, Keys: keys, Uses: data.UseGuard{Clock: o, Scopes: o.scopes}}
	o.platform.Materials = func(int64) data.SecretRepo { return o.store }
	return o
}

// originalKeys21 为本次合成场景生成同企业同匹配键的独立用途密钥。
func originalKeys21(t *testing.T) (*data.SecretKeys, error) {
	t.Helper()
	var match [32]byte
	rand.Read(match[:])
	var keyRows []data.SecretKey
	for _, item := range []string{"ASSET", "REASON", "NAME", "ID"} {
		// 每个用途独立密封键，共用同一企业匹配根。
		var k envelope.EnvelopeKeys
		k.Tenant, k.Version = 1, 1
		k.MatchKey = match
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		keyRows = append(keyRows, data.SecretKey{Item: item, Keys: k})
	}
	return data.NewSecretKeys(keyRows)
}

// submit 旧附件无法替代必看原件，只有齐备的送审可以成功。
func (o *originals21) submit(t *testing.T) object {
	t.Helper()
	onboardFixture(t, o.approvalEnv)
	draft := o.completeEntry(t, true)
	o.call(t, approvalPath+"publish", approvalRule(t, o.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	o.d = docket0015(t, o.approvalEnv, "entry", "registration")
	o.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	o.photo(t)
	return approvalConfirm(t, o.reader, approvalAction(draft, "SUBMIT"))
}

// photo 在测试库模拟归单，沿用 0019 的写入、用途和不可变编号。
func (o *originals21) photo(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	f := issueInput(t, o.approvalEnv, o.db.Client.HcmRevision.GetX(ctx, o.d.RevisionID))
	o.body = draftImage(t)
	ensure(t, roles.AttemptTransaction(ctx, o.db.Client, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		return o.attachPhoto(ctx, tx)
	}).Err)
}

// save 独立命令对应本次合成归单。
func (o *originals21) save(ctx context.Context, tx *ent.Tx) error {
	d, key := o.d, rand.Text()
	command := tx.HcmCommand.Create().SetTenantID(1).SetBookID(1).SetActorKey("m1").SetActionCode("PER_ASSET").SetObjectKey(d.SubjectKey).
		SetRequestKey(key).SetRequestDigest(d.BasisDigest).SetTraceID(key).SetOutcome("COMPLETED").SetResultRef("synthetic").SaveX(ctx)
	u := data.SecretUse{Tenant: 1, Book: 1, Subject: d.SubjectKey, Company: d.CompanyKey, Command: command.ID, Scope: key, Case: d.CaseID}
	ref, err := o.store.Write(ctx, tx, data.SecretWrite{Use: u, Item: "ASSET", Plain: o.body})
	if err != nil {
		return err
	}
	a := tx.HcmPerAsset.Create().SetTenantID(1).SetSecretID(ref.ID).SetCategory("ID_BOTH").SetSeq(1).SetEdition(o.file.Edition + 1).
		SetFieldSet([]byte(`{"category":"ID_BOTH","extension":"png"}`)).SetFirstAt(time.Now()).SetSizeBytes(int64(len(o.body))).SaveX(ctx)
	o.file = per.Original{ID: a.ID, Edition: a.Edition, Category: a.Category, Secret: ref.ID, UID: ref.UID, Scope: key}
	return nil
}

// request 只从当前任务和未关闭的池行确定实际核看人。
func (o *originals21) request(t *testing.T) per.ViewRequest {
	t.Helper()
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(o.d.RevisionID), hcmtask.State("OPEN")).OnlyX(ctx)
	row := db.HcmPerTaskPool.Query().Where(hcmpertaskpool.TaskID(task.ID), hcmpertaskpool.ClosedAtIsNil()).OnlyX(ctx)
	b := db.HcmPersonBinding.GetX(ctx, row.BindingID)
	r := per.ViewRoute{Tenant: 1, Book: 1, Case: o.d.CaseID, Revision: o.d.RevisionID, OwnerEpoch: o.d.OwnerEpoch, User: b.UserID, Binding: b.ID,
		Task: task.ID, Step: task.StepNo, Pool: row.ID, Generation: task.Generation, Purpose: "APPROVAL"}
	return per.ViewRequest{Asset: o.file.ID, Edition: o.file.Edition, Route: r}
}

// bearer21 只提供登录请求头，实际会话由服务端解析。
type bearer21 struct {
	transport.Transporter
	transport.Header
	token string // 本次登录。
}

// RequestHeader 与 HTTP 使用同一 Authorization 入口。
func (b bearer21) RequestHeader() transport.Header { return b }

// Get 仅传送测试登录令牌。
func (b bearer21) Get(name string) string {
	if name == "Authorization" {
		return "Bearer " + b.token
	}
	return ""
}

// view 完整下载不能直接批准，展示回执必须落库。
func (o *originals21) view(t *testing.T, f *fixture, out object) {
	t.Helper()
	ctx := transport.NewServerContext(viewer.NewSystemViewerContext(t.Context()), bearer21{token: f.token})
	svc, err := o.platform.PersonnelOriginals(ctx)
	ensure(t, err)
	q := o.request(t)
	var body bytes.Buffer
	key, err := svc.Download(ctx, q, func(_ context.Context, b []byte) (int, error) { return body.Write(b) })
	ensure(t, err)
	if key == "" || !bytes.Equal(body.Bytes(), o.body) {
		t.Fatal("核看原件非当前合成件")
	}
	f.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	ensure(t, svc.Displayed(ctx, per.ViewTicket{Request: q, ReadKey: key}))
}

// TestPER0021Approval 真实审批不接受查看待办和未展示的原件。
func TestPER0021Approval(t *testing.T) {
	o := realOriginals21(t)
	submit := watch74(t, o.reader, "change")
	out := o.submit(t)
	submit.saved(t, "SUBMIT")
	q := approvalAction(out, "APPROVE")
	o.checker.call(t, approvalPath+"preview", q, 400)
	o.view(t, o.checker, out)
	approve := watch74(t, o.checker, "change")
	approve.confirm(t, q)
	db, ctx := o.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmExecution.Query().CountX(ctx) != 1 || db.HcmPerViewLog.Query().CountX(ctx) != 3 {
		t.Fatal("批准或核看记录不唯一")
	}
}

// TestPER0021ApprovalPhoto 换件即使仍是同一个节点、同一人也须重看。
func TestPER0021ApprovalPhoto(t *testing.T) {
	o := realOriginals21(t)
	out := o.submit(t)
	o.view(t, o.checker, out)
	o.photo(t)
	q := approvalAction(out, "APPROVE")
	o.checker.call(t, approvalPath+"preview", q, 400)
	o.view(t, o.checker, out)
	approvalConfirm(t, o.checker, q)
}

// TestPER0021ApprovalRegrant 恢复原件用途后不能用失权前的记录批准。
func TestPER0021ApprovalRegrant(t *testing.T) {
	o := realOriginals21(t)
	agent := o.approvalAgent(t, "recover", "exception_return")
	out := o.submit(t)
	o.view(t, o.checker, out)
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	originalUse0015(t, true)
	q := approvalAction(blocked, "REASSIGN")
	q["reason"] = "原件用途恢复，重新派发"
	next := approvalConfirm(t, agent, q)
	o.checker.call(t, approvalPath+"preview", approvalAction(next, "APPROVE"), 400)
	o.view(t, o.checker, next)
	approvalConfirm(t, o.checker, approvalAction(next, "APPROVE"))
}

// TestPER0021ApprovalDelegate 原委托失效后重新派发，新委托的同一代理也要重看。
func TestPER0021ApprovalDelegate(t *testing.T) {
	o := realOriginals21(t)
	agent := o.approvalAgent(t, "approve", "recover")
	deleg := o.approveDelegate(t, "a")
	out := o.submit(t)
	o.view(t, agent, out)
	expireWorkDelegation(t, deleg, false)
	// 保留已过期的来源，独立登记当前版本。
	o.db.Client.HcmDelegation.Create().SetTenantID(1).SetBookID(1).SetPrincipalMemberID(deleg.PrincipalMemberID).
		SetPrincipalBindingID(deleg.PrincipalBindingID).SetDelegateMemberID(deleg.DelegateMemberID).SetDelegateBindingID(deleg.DelegateBindingID).
		SetBusinessCode("PER").SetNodeCode("approve").SetScopeSpec(deleg.ScopeSpec).SetSourceKey(deleg.SourceKey).SetSourceVersion("2").
		SetApprovedRef("per-test-2").SetValidFrom(time.Now().Add(-time.Second)).SetValidUntil(time.Now().Add(time.Hour)).SaveX(viewer.NewSystemViewerContext(t.Context()))
	q := approvalAction(out, "REASSIGN")
	q["reason"] = "原委托到期，以当前委托重新派发"
	next := approvalConfirm(t, agent, q)
	agent.call(t, approvalPath+"preview", approvalAction(next, "APPROVE"), 400)
	o.view(t, agent, next)
	approvalConfirm(t, agent, approvalAction(next, "APPROVE"))
}

// TestPER0021ApprovalOther 登记人即使知道实际审批人的完整定位也不能借用其授权。
func TestPER0021ApprovalOther(t *testing.T) {
	o := realOriginals21(t)
	o.submit(t)
	ctx := transport.NewServerContext(viewer.NewSystemViewerContext(t.Context()), bearer21{token: o.reader.token})
	svc, err := o.platform.PersonnelOriginals(ctx)
	ensure(t, err)
	var body bytes.Buffer
	key, err := svc.Download(ctx, o.request(t), func(_ context.Context, b []byte) (int, error) { return body.Write(b) })
	if err == nil || key != "" || body.Len() != 0 || o.db.Client.HcmPerViewLog.Query().CountX(ctx) != 0 {
		t.Fatal("非本次审批人取得原件或核看记录")
	}
}

// TestPER0021ApprovalBatch 同批中冒用其他原单的件和缺失件不能挤掉合法原单。
func TestPER0021ApprovalBatch(t *testing.T) {
	o := realOriginals21(t)
	o.submit(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := o.db.Client.Tx(ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	// 同一件引用被抄到另一个原单时，不得认定为该单的必看件。
	bad := *o.d
	bad.CaseID++
	bad.RevisionID++
	raw, err := json.Marshal(object{"originals": per.OriginalSet{Document: "ID", Confirmed: true, Files: []per.Original{o.file}}, "revision": bad.RevisionID})
	ensure(t, err)
	bad.Form = raw
	missing := bad
	missing.RevisionID++
	got, err := o.store.CompleteSets(ctx, tx, []*ent.HcmPerDocket{&bad, o.d, &missing})
	ensure(t, err)
	if !got[o.d.RevisionID] || got[bad.RevisionID] || got[missing.RevisionID] {
		t.Fatal("整批核对把借件或缺件算作齐备，或合法一项被误拒")
	}
}

// attachPhoto 合成归单保持新旧件互斥，登记与密文关联在同一事务生效。
func (o *originals21) attachPhoto(ctx context.Context, tx *ent.Tx) error {
	if o.file.ID != 0 {
		tx.HcmPerAsset.UpdateOneID(o.file.ID).SetSupersededAt(time.Now()).AddVersion(1).ExecX(ctx)
	}
	if err := o.save(ctx, tx); err != nil {
		return err
	}
	set := per.OriginalSet{Document: "ID", Confirmed: true, Files: []per.Original{o.file}}
	raw, err := json.Marshal(object{"originals": set, "revision": o.d.RevisionID})
	if err != nil {
		return err
	}
	o.d = tx.HcmPerDocket.UpdateOneID(o.d.ID).SetForm(raw).AddVersion(1).SaveX(ctx)
	return nil
}
