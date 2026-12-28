// 发单只能在锁内重算计划，并按登记核准的规范摘要和归并链确认本人。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
)

// issueInput23 保存正式发单请求的账号与用工选择。
type issueInput23 struct {
	// Key 是已核登记号。
	Key string
	// Login 是核准的登录名。
	Login string
	// Name 是核准的姓名。
	Name string
	// Company 是用人公司键。
	Company string
	// Position 是岗位键。
	Position string
}

// issueProto23 构造直接发起的正式请求对象。
func issueProto23(x *formal0037, in issueInput23) *api.PersonnelIssueRequest {
	p := x.terms0037()
	p.Company, p.Position = in.Company, in.Position
	// 请求只替换本组用例关注的公司、岗位和账号选择。
	return &api.PersonnelIssueRequest{Registration: in.Key, Login: in.Login, Name: in.Name, Mode: "SELF",
		Terms: &api.PersonnelIssueTerms{Company: p.Company, Store: "4001", Position: p.Position, Start: p.Start,
			Employment: p.Employment, NoProbation: p.NoProbation, Supervisor: p.Supervisor, Seat: p.Seat,
			ExemptReason: p.ExemptReason, PayGroup: p.PayGroup, Amount: p.Amount},
		RequestId: rand.Text(), Confirmed: true}
}

// TestPER0034IssueLockedPlan 调用方锁外计划即使过期也不能替代锁内重算和密封依据。
func TestPER0034IssueLockedPlan(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	in := issueProto23(x, issueInput23{Key: key, Login: x.person.Login, Name: x.person.Name, Company: "co1", Position: "post1"})
	stale := staleIssuePlan23(x)
	// 密封回调记录实际采用的重算计划。
	var sealed directory.EntryIssuePlan
	seal := captureIssueSeal23(x, &sealed)
	id, err := x.maker.RegisterEntry(x.ctx, directory.EntryRegistrationCommand{Request: in, Issue: stale.Issue, Plan: stale, IssueSeal: seal})
	ensure(t, err)
	require.NotZero(t, id)
	// 请求和当前数据库决定登记、账号及安排，过期计划不得泄漏。
	require.Equal(t, key, sealed.Issue.Registration.Key)
	require.Equal(t, x.person.Login, sealed.Issue.Registration.Login)
	require.Equal(t, x.person.Name, sealed.Issue.Registration.Name)
	require.Equal(t, "co1", sealed.Offer.Company)
	require.Equal(t, 1, x.db.Client.User.Query().Where(user.Username(x.person.Login)).CountX(x.ctx))
	require.Zero(t, x.db.Client.User.Query().Where(user.Username("stale-login")).CountX(x.ctx))
}

// staleIssuePlan23 构造不得被正式发单采用的锁外过期计划。
func staleIssuePlan23(x *formal0037) *directory.EntryIssuePlan {
	return &directory.EntryIssuePlan{Login: "stale-login", Digest: "stale",
		Issue: data.EntryIssue{Registration: data.EntryRegistration{Key: "stale-key", Login: "stale-login", Name: "旧姓名", Subject: "stale"}, Store: 4001, Start: x.day, Mode: "SELF"}}
}

// captureIssueSeal23 在保留真实密封行为的同时记录发单实际计划。
func captureIssueSeal23(x *formal0037, sealed *directory.EntryIssuePlan) func(context.Context, *ent.Tx, int64, directory.EntryIssuePlan) (data.EntryRefs, error) {
	return func(ctx context.Context, tx *ent.Tx, id int64, plan directory.EntryIssuePlan) (data.EntryRefs, error) {
		*sealed = plan
		terms := service.IssuedTerms{Offer: plan.Offer, Proxy: service.ProxyReason{Kind: plan.Proxy.Kind, Detail: plan.Proxy.Detail}}
		return terms.Seal(x.store, plan.Issue)(ctx, tx, id)
	}
}

// TestPER0034IssueConcurrentOwner 企业锁前真实新增本人绑定会触发重取并采用锁内新账号。
func TestPER0034IssueConcurrentOwner(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	in := issueProto23(x, issueInput23{Key: key, Login: x.person.Login, Name: x.person.Name, Company: "co1", Position: "post1"})
	race := newConcurrentOwner23(x)
	// 第二次控制行读取即企业排他锁，前置提交改变锁内账号集合。
	x.db.Client.HcmTenantGuard.Intercept(race.interceptor())
	var sealed directory.EntryIssuePlan
	seal := captureIssueSeal23(x, &sealed)
	id, err := x.maker.RegisterEntry(x.ctx, directory.EntryRegistrationCommand{Request: in, IssueSeal: seal})
	ensure(t, err)
	require.NotZero(t, id)
	// 两轮尝试均采用新事实，不得新开首次计划中的待激活账号。
	require.Equal(t, int32(1), race.changed.Load())
	require.GreaterOrEqual(t, race.queries.Load(), int32(3))
	access := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(id)).OnlyX(x.ctx)
	require.Equal(t, race.userID, access.UserID)
	require.Equal(t, uint32(race.userID), sealed.Issue.Registration.Owner.User)
	require.Zero(t, x.db.Client.User.Query().Where(user.Username(x.person.Login)).CountX(x.ctx))
}

// ownerRace23 保存锁前并发变更及控制行查询计数。
type ownerRace23 struct {
	// db 是本次隔离测试客户端。
	db *ent.Client
	// book 是新本人档案的来源账套。
	book int64
	// subject 是已核登记的原主体键。
	subject string
	// name 是新本人档案的展示名。
	name string
	// userID 是已有但尚未绑定本人的平台账号。
	userID int64
	// queries 统计计划和企业锁读取次数。
	queries atomic.Int32
	// changed 确保真实并发提交只发生一次。
	changed atomic.Int32
}

// newConcurrentOwner23 预备一个未绑定人员的有效平台账号。
func newConcurrentOwner23(x *formal0037) *ownerRace23 {
	db, ctx := x.db.Client, x.ctx
	u := db.User.Create().SetTenantID(1).SetUsername("owner-" + rand.Text()).SetRealname("并发保留人").SetStatus(user.StatusNormal).SaveX(ctx)
	db.Membership.Create().SetTenantID(1).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	db.HcmAccountEpoch.Create().SetID(int64(u.ID)).SaveX(ctx)
	return &ownerRace23{db: db, book: x.book.ID, subject: x.person.Subject, name: x.person.Name, userID: int64(u.ID)}
}

// interceptor 在首次计划之后、企业排他锁之前提交另一笔真实事务。
func (r *ownerRace23) interceptor() ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if r.queries.Add(1) == 2 {
				if err := r.createOwner(ctx); err != nil {
					return nil, err
				}
				r.changed.Add(1)
			}
			return next.Query(ctx, q)
		})
	})
}

// createOwner 用独立事务提交 ACTIVE 本人和唯一有效绑定。
func (r *ownerRace23) createOwner(ctx context.Context) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(r.book).SetRevisionID(1).
		SetPersonKey(r.subject).SetPersonNo("P1099").SetDisplayName(r.name).SetProofRef("concurrent").SetState("ACTIVE").Save(ctx)
	if err != nil {
		return err
	}
	// 绑定使用锁前已存在的账号，第二次计划必须发现它。
	_, err = tx.HcmPersonBinding.Create().SetUserID(r.userID).SetPersonKey(r.subject).
		SetBoundAt(time.Now().Add(-time.Hour)).SetEvidenceRef("concurrent").Save(ctx)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// sourceRule23 保存一份合成来源规则的类别、键和正文。
type sourceRule23 struct {
	kind string // 政策类别
	key  string // 来源规则键
	spec object // 核准正文
}

// confirmDraftPolicy23 按数据库核准约束保存一份长期有效的合成来源规则。
func confirmDraftPolicy23(t *testing.T, x *formal0037, rule sourceRule23) {
	t.Helper()
	specRaw, digest := digestSpec(t, rule.spec)
	maker := x.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.maker.User.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(x.ctx)
	checker := x.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.checkerHR.User.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(x.ctx)
	row := x.db.Client.HcmPerPolicy.Create().SetTenantID(1).SetKind(rule.kind).SetPolicyKey(rule.key).SetRevisionNo(1).
		SetValidFrom(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)).SetApprovalRef("draft-source").SetSpec(specRaw).SetDigest(digest).
		SetState("REQUESTED").SetMakerBindingID(maker.ID).SaveX(x.ctx)
	x.db.Client.HcmPerPolicy.UpdateOne(row).SetState("CONFIRMED").SetCheckerBindingID(checker.ID).SetDecisionAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
}

// sourceForDraft23 用正式双人配置发布草稿来源及其实际文件。
func sourceForDraft23(t *testing.T, x *formal0037) {
	t.Helper()
	raw, sum := digestSpec(t, sourceRow())
	ensure(t, os.WriteFile(filepath.Join(x.dir, sum+".json"), raw, 0600))
	confirmDraftPolicy23(t, x, sourceRule23{"MATCH", "draft-match", object{"domain": "ext", "company": "co1", "verifiedType": "test"}})
	spec := object{"owner": "checker", "tracking": rand.Text(), "bookId": fmt.Sprint(x.book.ID), "store": "4001", "company": "co1",
		"fileDigest": sum, "domain": "ext", "matchRule": "draft-match", "numberRule": "person-no-1"}
	confirmDraftPolicy23(t, x, sourceRule23{"APPROVAL", "row-a", spec})
}

// restartDraft23 按当前旧入口配置重建平台和人员 HTTP，并保留正式材料仓储。
func restartDraft23(t *testing.T, x *formal0037) {
	t.Helper()
	auth := identity.New(x.db.Client, x.key)
	r := roles.New(x.db.Client)
	svc := service.NewPlatform(auth, r, accounts.New(r, auth), service.Management{Directory: directory.NewWithMode(x.db.Client, auth, directory.BooksMode),
		Allocations: allocation.New(x.db.Client, r), Authority: adminchange.New(r)})
	x.platform, x.http = svc, server.NewHTTP(svc)
	x.reader = perLoginHTTP(t, x.fixture, x.reader.login)
	x.reader.http = server.NewPersonnelHTTP(x.reader.platform, x.db.Client, x.keys)
}

// savedDraft23 用旧保存入口生成真实首稿，再恢复正式禁用配置。
func savedDraft23(t *testing.T, x *formal0037) object {
	t.Helper()
	sourceForDraft23(t, x)
	q := draftCreate()
	q["updateMask"] = "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"staffNo": "0007", "arrivalDate": x.day, "employerKey": "co1", "relation": "FULL_TIME", "worksiteKey": "S1",
		"positionKey": "post1", "payGroup": "pay2", "quotaKey": "quota1", "occupancyKey": "occ1"}
	t.Setenv(legacySwitch18, "")
	restartDraft23(t, x)
	saved := x.reader.call(t, draftPath+"create", q, 200)
	t.Setenv(legacySwitch18, "1")
	restartDraft23(t, x)
	return saved
}

// TestPER0034IssueSavedDraftHTTP 已保存草稿从 HTTP 发单并按原请求号重放，只产生一份结果。
func TestPER0034IssueSavedDraftHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	saved := savedDraft23(t, x)
	in := issueBody23("reg-"+rand.Text(), x.person.Login, x.person.Name, x.day)
	in["terms"].(object)["supervisor"] = x.supervisor
	in["draft"] = object{"sourceKey": "row-a", "sourceVersion": "1", "objectId": "a", "revisionId": saved["revisionId"],
		"revisionNo": saved["revisionNo"], "expectedVersion": saved["version"]}
	before := x.db.Client.User.Query().CountX(x.ctx)
	got := x.reader.call(t, issuePath, in, 200)
	require.Equal(t, "FILL", got["state"])
	// 重放回执相同，且本单只留一套命令、办理稿和入口。
	require.Equal(t, got, x.reader.call(t, issuePath, in, 200))
	require.Equal(t, before+1, x.db.Client.User.Query().CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx))
	caseID := int64Must23(t, got["caseId"])
	require.Equal(t, 1, x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(caseID)).CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(caseID)).CountX(x.ctx))
}

// TestPER0034IssueDigestBinding 已核登记的登录名和姓名必须与请求一致，否则整笔拒绝。
func TestPER0034IssueDigestBinding(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	// 两种账号字段漂移都必须拒绝且无副作用。
	rejectDigestChanges23(t, x, key)
	// 原核准账号选择仍可正常发单。
	good := issueBody23(key, x.person.Login, x.person.Name, x.day)
	good["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, good, 200)
}

// rejectDigestChanges23 核验账号字段漂移被拒后没有业务副作用。
func rejectDigestChanges23(t *testing.T, x *formal0037, key string) {
	t.Helper()
	beforeUsers := x.db.Client.User.Query().CountX(x.ctx)
	beforeDockets := x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	// 更换登录名或姓名都不能复用原登记账号选择。
	for _, body := range digestChangeBodies23(x, key) {
		got := x.reader.call(t, issuePath, body, 409)
		require.Equal(t, "PER_CONFLICT", got["reason"])
	}
	// 拒绝后账号、办理稿、命令和登记状态都保持原值。
	require.Equal(t, beforeUsers, x.db.Client.User.Query().CountX(x.ctx))
	require.Equal(t, beforeDockets, x.db.Client.HcmPerDocket.Query().CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx))
	require.Equal(t, "VERIFIED", x.db.Client.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(x.ctx).State)
}

// digestChangeBodies23 分别构造改登录名和改姓名的正式请求。
func digestChangeBodies23(x *formal0037, key string) []object {
	changedLogin := issueBody23(key, "another-login", x.person.Name, x.day)
	changedLogin["terms"].(object)["supervisor"] = x.supervisor
	changedName := issueBody23(key, x.person.Login, "改过的姓名", x.day)
	changedName["terms"].(object)["supervisor"] = x.supervisor
	return []object{changedLogin, changedName}
}

// TestPER0034ManualSourceMarker 无外部来源的手工发单采用受控标记和同一规范摘要。
func TestPER0034ManualSourceMarker(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := "reg-" + rand.Text()
	q := issueBody23(key, x.person.Login, x.person.Name, x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	// 手工发单成功后必须留下受控来源标记。
	got := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, "FILL", got["state"])
	row := x.db.Client.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(x.ctx)
	require.NotNil(t, row.VerifiedRef)
	require.True(t, strings.HasPrefix(*row.VerifiedRef, "manual:"), *row.VerifiedRef)
	// 来源标记和登记正文、范围必须使用同一规范摘要。
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: "co1", Store: "4001", Key: key, Login: x.person.Login, Name: x.person.Name,
	})
	require.Equal(t, d.Body, *row.BodyDigest)
	require.Equal(t, d.Scope, row.ScopeDigest)
}

// TestPER0034MergedIssueOwner 已合并旧档的已核登记按保留人复用原账号，并拒绝无唯一绑定旧档新开户。
func TestPER0034MergedIssueOwner(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	root := x.db.Client.HcmPerPerson.GetX(x.ctx, first.PersonID)
	binding := x.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(root.PersonKey), hcmpersonbinding.EndedAtIsNil()).OnlyX(x.ctx)
	// 第二家公司提供独立有效上级。
	x.secondCompany0037(t)
	owner := mergedOwner23{Root: root, Binding: binding, Login: x.person.Login, Name: x.person.Name}
	// 有唯一绑定的保留人复用原账号，无绑定的保留人必须拒绝。
	issueMergedOwner23(t, x, owner)
	rejectBindinglessMerged23(t, x, root)
}

// mergedOwner23 保存归并旧档发单用例的保留人和账号信息。
type mergedOwner23 struct {
	// Root 是当前 ACTIVE 保留人。
	Root *ent.HcmPerPerson
	// Binding 是保留人的唯一有效账号绑定。
	Binding *ent.HcmPersonBinding
	// Login 是保留人的原登录名。
	Login string
	// Name 是保留人的原姓名。
	Name string
	// Key 是本次已核登记号。
	Key string
	// Users 是发单前的账号总数。
	Users int
}

// issueMergedOwner23 从合并前旧档发单并核对保留人账号复用。
func issueMergedOwner23(t *testing.T, x *formal0037, owner mergedOwner23) {
	t.Helper()
	old := mergedPerson23(x, owner.Root, "merged-old-23", "P0098")
	owner.Key = "reg-" + rand.Text()
	seedVerifiedSubject23(t, x, old.PersonKey, issueInput23{Key: owner.Key, Company: "co2", Login: owner.Login, Name: owner.Name})
	owner.Users = x.db.Client.User.Query().CountX(x.ctx)
	got := x.reader.call(t, issuePath, issueBodyForCompany23(x, issueInput23{Key: owner.Key, Login: owner.Login, Name: owner.Name, Company: "co2", Position: "post2"}), 200)
	assertMergedOwner23(t, x, owner, got)
}

// assertMergedOwner23 核对原账号、登记主体和办理稿均归到保留人。
func assertMergedOwner23(t *testing.T, x *formal0037, owner mergedOwner23, got object) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, "FILL", got["state"])
	caseID := int64Must23(t, got["caseId"])
	access := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(caseID)).OnlyX(ctx)
	// 不新建账号，原有效绑定直接承接新入口。
	require.Equal(t, int64(owner.Binding.UserID), access.UserID)
	require.Equal(t, owner.Users, db.User.Query().CountX(ctx))
	require.Equal(t, owner.Root.PersonKey, db.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(owner.Key)).OnlyX(ctx).SubjectKey)
	// 办理稿也必须指向同一保留人。
	docket := db.HcmPerDocket.Query().Where(hcmperdocket.CaseID(caseID)).OnlyX(ctx)
	require.NotNil(t, docket.PersonID)
	require.Equal(t, owner.Root.ID, *docket.PersonID)
}

// rejectBindinglessMerged23 拒绝保留人没有唯一有效绑定的旧档发单。
func rejectBindinglessMerged23(t *testing.T, x *formal0037, root *ent.HcmPerPerson) {
	t.Helper()
	target := x.db.Client.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).
		SetPersonKey("bindingless-root-23").SetPersonNo("P0097").SetDisplayName("无绑定保留人").SetState("ACTIVE").
		SetProofRef("active").SaveX(x.ctx)
	broken := mergedPerson23(x, target, "broken-old-23", "P0096")
	key := "reg-" + rand.Text()
	seedVerifiedSubject23(t, x, broken.PersonKey, issueInput23{Key: key, Company: "co2", Login: "broken-login", Name: "断链新人"})
	// 保留人缺少唯一有效绑定的旧档不得改为新开账号。
	rejectMergedWithoutBinding23(t, x, key)
}

// rejectMergedWithoutBinding23 核对无绑定旧档发单整笔拒绝且无业务副作用。
func rejectMergedWithoutBinding23(t *testing.T, x *formal0037, key string) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	beforeUsers := db.User.Query().CountX(ctx)
	beforeDockets := db.HcmPerDocket.Query().CountX(ctx)
	in := issueInput23{Key: key, Login: "broken-login", Name: "断链新人", Company: "co2", Position: "post2"}
	rejected := x.reader.call(t, issuePath, issueBodyForCompany23(x, in), 409)
	// 冲突不得创建账号、办理稿或推进登记状态。
	require.Equal(t, "PER_CONFLICT", rejected["reason"])
	require.Equal(t, beforeUsers, db.User.Query().CountX(ctx))
	require.Equal(t, beforeDockets, db.HcmPerDocket.Query().CountX(ctx))
	require.Equal(t, "VERIFIED", db.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(ctx).State)
}

// mergedPerson23 建立指向指定保留人的合成合并前旧档。
func mergedPerson23(x *formal0037, root *ent.HcmPerPerson, key, personNo string) *ent.HcmPerPerson {
	return x.db.Client.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(root.OriginBookID).SetRevisionID(root.RevisionID).
		SetPersonKey(key).SetPersonNo(personNo).SetDisplayName("旧档合成人员").SetState("MERGED").
		SetCanonicalID(root.ID).SetProofRef("merged").SaveX(x.ctx)
}

// seedVerifiedSubject23 预置指定主体键的已核登记，摘要按请求账号生成。
func seedVerifiedSubject23(t *testing.T, x *formal0037, subject string, in issueInput23) {
	t.Helper()
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: in.Company, Store: "4001", Key: in.Key, Login: in.Login, Name: in.Name,
	})
	// 仅预置本分支尚无独立核实入口的已核登记事实。
	x.db.Client.HcmPerRegistration.Create().SetTenantID(1).SetIssueBookID(x.book.ID).
		SetIssuerMember(int64(x.maker.User.MembershipID)).SetCompanyKey(in.Company).SetRegKey(in.Key).
		SetSubjectKey(subject).SetState("VERIFIED").SetVerifiedRef("verified").
		SetBodyDigest(d.Body).SetScopeDigest(d.Scope).SaveX(x.ctx)
}

// issueBodyForCompany23 按指定公司岗位生成直接发起请求。
func issueBodyForCompany23(x *formal0037, in issueInput23) object {
	// 正式 HTTP 请求保留完整用工安排和请求号。
	return object{"registration": in.Key, "login": in.Login, "name": in.Name, "mode": "SELF",
		"terms": object{"company": in.Company, "store": "4001", "position": in.Position, "start": x.day, "employment": "FULL_TIME",
			"noProbation": true, "supervisor": x.supervisor, "payGroup": "pay2", "amount": "6300", "seat": "COUNT"},
		"requestId": rand.Text(), "confirmed": true}
}

// int64Must23 从回执编号文本读取整型。
func int64Must23(t *testing.T, v any) int64 {
	t.Helper()
	s, ok := v.(string)
	if !ok || s == "" {
		t.Fatal("缺少编号")
	}
	n := int64(0)
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			t.Fatal("非十进制编号", s)
		}
		n = n*10 + int64(ch-'0')
	}
	return n
}
