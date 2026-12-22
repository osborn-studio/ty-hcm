// 通过真实企业开通和本机恢复入口核验从未绑定员工的首管。
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// recoveryApprovalFile 仅给本轮演练提供的独立批准资料。
const recoveryApprovalFile = "PLAT_RECOVERY_APPROVAL_FILE"

// registeredCase 使用真实单体开通事务，首名管理员未建立任何人员关联。
func registeredCase(t *testing.T) (*recoveryCase, map[string]any) {
	t.Helper()
	f := &recoveryCase{db: freshDB(t), ctx: viewer.NewSystemViewerContext(t.Context()), username: "initial_admin", secret: rand.Text()}
	if err := f.db.Prepare(f.ctx); err != nil {
		t.Fatal(err)
	}
	// 生成与账号、开通申请和本次恢复批准彼此独立的合成登记号。
	recoveryEnv(t)
	key, now := rand.Text(), time.Now().UTC().Truncate(time.Second)
	in := provision.Input{CustomerKey: "registered", Name: "独立核验企业", Kind: "SINGLE", TimeZone: "Asia/Shanghai", BookCode: "original",
		BookName: "初始账套", Username: f.username, AdminName: "核准首管", Password: f.secret, PersonKey: key, From: now.Add(-time.Hour),
		Until: now.Add(time.Hour), RequestKey: rand.Text(), Operator: "reviewer", Evidence: rand.Text()}
	receipt, err := provision.Apply(f.ctx, f.db.Client, in)
	if err != nil {
		t.Fatal(err)
	}
	f.uid = uint32(receipt.AdminUserID)
	f.book = f.db.Client.HcmBook.GetX(f.ctx, receipt.InitialBookID)
	return f, f.authorizeInitial(t, key)
}

// authorizeInitial 读取原核准开通结果，按同一登记号独立确认本次恢复范围。
func (f *recoveryCase) authorizeInitial(t *testing.T, key string) map[string]any {
	t.Helper()
	db, tid := f.db.Client, uint32(f.book.TenantID)
	digest := db.HcmProvision.Query().OnlyX(f.ctx).Digest
	t.Setenv("PLAT_RECOVERY_TENANT_ID", fmt.Sprint(tid))
	t.Setenv("PLAT_RECOVERY_BOOK_ID", fmt.Sprint(f.book.ID))
	t.Setenv("PLAT_RECOVERY_USER_ID", fmt.Sprint(f.uid))
	t.Setenv("PLAT_RECOVERY_PERSON_KEY", key)
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", "")
	// 独立登记的受理依据不存明文人员键。
	recoveryFile(t, "PLAT_SCOPE_CATALOG_FILE", []scopecatalog.Catalog{{TenantID: tid, BookID: fmt.Sprint(f.book.ID), Version: "certified-v1",
		Managers: []scopecatalog.Manager{{UserID: f.uid, PersonKey: key}}, Items: []scopecatalog.Item{}}})
	grant := map[string]any{"tenantId": tid, "bookId": f.book.ID, "userId": f.uid, "memberId": db.Membership.Query().OnlyIDX(f.ctx),
		"epoch": db.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version, "provisionDigest": digest, "catalogVersion": "certified-v1",
		"personDigest": fmt.Sprintf("%x", sha256.Sum256([]byte(digest+"\n"+key))), "approval": os.Getenv("PLAT_RECOVERY_APPROVAL"),
		"requestId": os.Getenv("PLAT_RECOVERY_REQUEST_ID"), "from": time.Now().UTC().Add(-time.Minute), "until": os.Getenv("PLAT_RECOVERY_UNTIL")}
	recoveryFile(t, recoveryApprovalFile, grant)
	return grant
}

// TestRecoverRegistered 初始授权自然到期后，独立核准才可恢复。重试不得增加权限或修改历史。
func TestRecoverRegistered(t *testing.T) {
	f, grant := registeredCase(t)
	f.mustReject(t)
	f.expire(true)
	if f.login(t, f.username, f.secret).Admin {
		t.Fatal("独立登记不应在原授权到期后自动生效")
	}
	// 首次办理后再以原命令重试一次，结果必须一致。
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal(err)
	}
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal("同批复不能获取原回执", err)
	}
	f.checkInitialRights(t)
	f.checkInitialEvidence(t)
	f.checkChangedApproval(t, grant)
}

// checkChangedApproval 读回凭证必须对应原核准资料。
func (f *recoveryCase) checkChangedApproval(t *testing.T, grant map[string]any) {
	t.Helper()
	// 变更批准来源或内容不能沿用原受理结果。
	grant["from"] = time.Now().UTC().Add(-time.Hour)
	recoveryFile(t, recoveryApprovalFile, grant)
	if recoverAdmin(f.ctx, f.db) == nil {
		t.Fatal("更换批准内容后回读了原回执")
	}
}

// checkInitialRights 首管只能取得指定期限的单账套管理范围，不得产生员工记录。
func (f *recoveryCase) checkInitialRights(t *testing.T) {
	t.Helper()
	db := f.db.Client
	actor := f.login(t, f.username, f.secret)
	if !actor.Admin || actor.UserID != f.uid || actor.BookID != f.book.ID || len(actor.Roles) != 1 || actor.Roles[0] != "platform:admin" {
		t.Fatal("实际重登未取得唯一受保护管理员资格")
	}
	if db.HcmPersonBinding.Query().ExistX(f.ctx) || db.HcmAssignment.Query().CountX(f.ctx) != 2 || db.HcmGrant.Query().CountX(f.ctx) != 2 {
		t.Fatal("产生了虚假人员关联、重复授权或覆盖了原授权")
	}
	// 直接复核恢复分配及账套范围，禁止绑定零号人员。
	a := db.HcmAssignment.Query().Where(hcmassignment.Reason(os.Getenv("PLAT_RECOVERY_APPROVAL"))).OnlyX(f.ctx)
	sc := db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(a.ID)).OnlyX(f.ctx)
	if a.BindingID != nil || a.BookID != f.book.ID || sc.ScopeKind != "BOOK" || sc.ScopeKey != fmt.Sprint(f.book.ID) ||
		sc.IncludeChildren || sc.GroupKey != nil || !a.ValidUntil.Equal(sc.ValidUntil) || a.ValidUntil.UTC().Format(time.RFC3339) != os.Getenv("PLAT_RECOVERY_UNTIL") {
		t.Fatal("受控范围、绑定或核准期限有误")
	}
}

// checkInitialEvidence 受理一次只产生一个新事件，保留原开通事件，不在审计中记录明文身份。
func (f *recoveryCase) checkInitialEvidence(t *testing.T) {
	t.Helper()
	db := f.db.Client
	if db.HcmCommand.Query().CountX(f.ctx) != 1 || db.HcmEvent.Query().CountX(f.ctx) != 2 || db.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version != 2 {
		t.Fatal("重试导致身份代次、事件或请求数错误")
	}
	e := db.HcmEvent.Query().Where(hcmevent.EventCode("ADMIN_RECOVERED")).OnlyX(f.ctx)
	var fields map[string]any
	if err := json.Unmarshal(e.Details, &fields); err != nil {
		t.Fatal(err)
	}
	// 限定只保留审批引用、版本和不可逆摘要。
	proof, _ := fields["approvalDigest"].(string)
	if fields["identitySource"] != "REGISTERED_INITIAL" || len(proof) != 64 || fields["catalogVersion"] != "certified-v1" ||
		fields["approval"] != os.Getenv("PLAT_RECOVERY_APPROVAL") || bytes.Contains(e.Details, []byte(os.Getenv("PLAT_RECOVERY_PERSON_KEY"))) ||
		bytes.Contains(e.Details, []byte(f.secret)) || bytes.Contains(e.Details, []byte("核准首管")) {
		t.Fatal("缺少独立身份核准证据或泄露明文资料")
	}
}

// TestRecoverRegisteredMismatch 批准固定身份、账号、企业、账号代次、登记版本、范围和期限。
func TestRecoverRegisteredMismatch(t *testing.T) {
	f, grant := registeredCase(t)
	f.expire(true)
	// 前置条件明确且每次失败不留下任何管理分配。
	for field, value := range map[string]any{"tenantId": 99, "bookId": 99, "userId": 99, "memberId": 99, "epoch": 2, "provisionDigest": rand.Text(),
		"personDigest": rand.Text(), "catalogVersion": "changed", "approval": rand.Text(), "requestId": rand.Text(),
		"from": time.Now().UTC().Add(time.Hour), "until": time.Now().UTC().Add(48 * time.Hour), "unknown": true} {
		t.Run(field, func(t *testing.T) {
			wrong := maps.Clone(grant)
			wrong[field] = value
			recoveryFile(t, recoveryApprovalFile, wrong)
			f.mustReject(t)
		})
	}
	t.Setenv(recoveryApprovalFile, "")
	f.mustReject(t)
}

// TestRecoverRegisteredBinding 任何历史人员绑定都不得降级为独立登记恢复。
func TestRecoverRegisteredBinding(t *testing.T) {
	f, _ := registeredCase(t)
	f.expire(true)
	now := time.Now()
	f.db.Client.HcmPersonBinding.Create().SetUserID(int64(f.uid)).SetPersonKey(rand.Text()).SetEvidenceRef(rand.Text()).
		SetBoundAt(now.Add(-4 * time.Hour)).SetEndedAt(now.Add(-time.Hour)).ExecX(f.ctx)
	f.mustReject(t)
	// 预约绑定同样不可被空关联分配覆盖。
	f.db.Client.HcmPersonBinding.Create().SetUserID(int64(f.uid)).SetPersonKey(rand.Text()).SetEvidenceRef(rand.Text()).
		SetBoundAt(now.Add(time.Hour)).ExecX(f.ctx)
	f.mustReject(t)
}

// TestRecoverRegisteredRevoked 没有管理人也不能把主动撤下认作自然到期。
func TestRecoverRegisteredRevoked(t *testing.T) {
	f, _ := registeredCase(t)
	f.expire(true)
	f.db.Client.HcmAssignment.Update().SetRevokedAt(time.Now().Add(-36 * time.Hour)).ExecX(f.ctx)
	f.mustReject(t)
}

// TestRecoverRegisteredRollback 恢复审计写入失败时一并回滚角色、授权和身份代次。
func TestRecoverRegisteredRollback(t *testing.T) {
	f, _ := registeredCase(t)
	f.expire(true)
	db := f.db.Client
	guard := db.HcmTenantGuard.Query().OnlyX(f.ctx).Version
	attempted := failEvent(f.db)
	f.mustReject(t)
	if !*attempted || db.HcmTenantGuard.Query().OnlyX(f.ctx).Version != guard ||
		db.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version != 1 || db.HcmMemberScope.Query().CountX(f.ctx) != 1 {
		t.Fatal("恢复未到审计环节或写失败后有残留")
	}
}
