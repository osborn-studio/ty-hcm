// 激活重放按可信企业、账套、账号、动作和请求号定位；权限、绑定、账套和主凭据单独复核。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// activationManager24 保存带目录用户权限的独立管理人。
type activationManager24 struct {
	fixture *fixture // 已登录会话
	userID  uint32   // 账号编号
	login   object   // 重新登录用合成凭据
	roleID  uint32   // 授权角色编号
	readID  uint32   // 用户目录查看权限
	writeID uint32   // 用户目录维护权限
}

// TestPER0024ActivationConsumeRequestScope 不同账号、不同企业使用相同请求号互不影响；多行按数据完整性拒绝。
func TestPER0024ActivationConsumeRequestScope(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	// 同企业两位不同账号共用同一请求号，各自成功且重放互不影响。
	first := pendingScoped24(t, x, "scopea")
	second := pendingScoped24(t, x, "scopeb")
	noA, tokA := issue24(t, f, first, "scope-issue-a")
	noB, tokB := issue24(t, f, second, "scope-issue-b")
	consume24(t, f, consumeCall24{no: noA, token: tokA, request: "shared-request", want: 200})
	consume24(t, f, consumeCall24{no: noB, token: tokB, request: "shared-request", want: 200})
	replayConsumed24(t, f, consumeCall24{no: noA, token: tokA, request: "shared-request", want: 200})
	replayConsumed24(t, f, consumeCall24{no: noB, token: tokB, request: "shared-request", want: 200})
	// 其他企业已有同动作请求号命令不得污染本企业首次设密和重放。
	seedOtherTenantCommand24(t, f, "shared-tenant", strings.Repeat("b", 64))
	third := pendingScoped24(t, x, "scopec")
	noC, tokC := issue24(t, f, third, "scope-issue-c")
	consume24(t, f, consumeCall24{no: noC, token: tokC, request: "shared-tenant", want: 200})
	replayConsumed24(t, f, consumeCall24{no: noC, token: tokC, request: "shared-tenant", want: 200})
}

// TestPER0024ActivationConsumeAmbiguous 同请求号同摘要多行必须作为数据完整性错误拒绝且不消费。
func TestPER0024ActivationConsumeAmbiguous(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	joiner := pendingScoped24(t, x, "ambiguous")
	no, token := issue24(t, f, joiner, "ambiguous-issue")
	password := encoded24(t, f, "Jx7!mQ2#pL9a")
	digest := consumeDigest24(no, token, password, "ambiguous-use")
	seedAmbiguousCommand24(t, x, joiner, digest)
	seedAmbiguousCommand24(t, x, joiner, digest)
	consume24(t, f, consumeCall24{no: no, token: token, request: "ambiguous-use", want: 503})
	if got := f.db.Client.User.GetX(x.ctx, joiner).Status; got == nil || string(*got) != "PENDING" {
		t.Fatal("多行命令仍消费了票据")
	}
}

// TestPER0024ActivationIssueReplayChecks 撤权后重放拒绝，换绑后不沿旧绑定结果，重发后旧请求号回原结果。
func TestPER0024ActivationIssueReplayChecks(t *testing.T) {
	x := startFormal0037(t)
	joiner := pendingScoped24(t, x, "replaycheck")
	mgr := newActivationManager24(t, x, true)
	mgr.fixture.call(t, activationIssuePath, object{"userId": joiner, "requestId": "mgr-issue"}, 200)
	revokeActivationWrite24(t, x.fixture, mgr)
	code, body := activationRaw24(mgr.fixture, activationIssuePath, object{"userId": joiner, "requestId": "mgr-issue"})
	if code != 403 {
		t.Fatalf("撤权后重放返回 %d %v", code, body)
	}
	checkActivationRebind24(t, x, joiner)
	checkActivationReissueReplay24(t, x, f2joiner24(t, x))
}

// TestPER0024ActivationReadOnlyManager 只有查看权限的管理人不得发行。
func TestPER0024ActivationReadOnlyManager(t *testing.T) {
	x := startFormal0037(t)
	joiner := pendingScoped24(t, x, "readonly")
	mgr := newActivationManager24(t, x, false)
	code, body := activationRaw24(mgr.fixture, activationIssuePath, object{"userId": joiner, "requestId": "readonly-issue"})
	if code != 403 {
		t.Fatalf("只读管理人发行返回 %d %v", code, body)
	}
}

// TestPER0024ActivationResultPrimary 结果回查只取当前有效主凭据。
func TestPER0024ActivationResultPrimary(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	joiner := pendingScoped24(t, x, "primary")
	no, _ := issue24(t, f, joiner, "primary-issue")
	seedSecondaryCredential24(t, x, joiner)
	result := f.call(t, activationResultPath, object{"userId": joiner}, 200)
	if result["issueNo"] != no {
		t.Fatalf("读取了非主凭据 %v", result)
	}
}

// TestPER0024ActivationConsumeBook 设密命令落在票据待入职单所属账套而不是最早启用账套。
func TestPER0024ActivationConsumeBook(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	joiner := pendingScoped24(t, x, "bookscope")
	no, token := issue24(t, f, joiner, "book-issue")
	book := movePendingBook24(t, x, joiner)
	consume24(t, f, consumeCall24{no: no, token: token, request: "book-use", want: 200})
	cmd := f.db.Client.HcmCommand.Query().Where(hcmcommand.TenantID(1), hcmcommand.ActionCode("PER_ACTIVATION_CONSUME"), hcmcommand.RequestKey("book-use")).OnlyX(x.ctx)
	if cmd.BookID == nil || *cmd.BookID != book {
		t.Fatalf("命令账套 %v 不是票据账套 %d", cmd.BookID, book)
	}
}

// consumeCall24 一次本人设密请求的票号、凭据、请求号和期望状态。
type consumeCall24 struct {
	no      string // 发行序号
	token   string // 单次凭据
	request string // 请求号
	want    int    // 期望状态码
}

// consume24 提交设密请求并核对状态，返回响应正文。
func consume24(t *testing.T, f *fixture, in consumeCall24) object {
	t.Helper()
	return f.call(t, activationConsumePath, object{"issueNo": in.no, "token": in.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": in.request}, in.want)
}

// replayConsumed24 重放已完成请求必须返回原成功结果。
func replayConsumed24(t *testing.T, f *fixture, in consumeCall24) {
	t.Helper()
	out := consume24(t, f, in)
	if out["used"] != true {
		t.Fatalf("设密重放未返回原结果 %v", out)
	}
}

// consumeDigest24 复算设密请求摘要，用于构造重复命令。
func consumeDigest24(no, token, password, request string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{"consume", no, token, password, request}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// seedOtherTenantCommand24 在另一企业写入同动作请求号的命令，验证不跨企业污染。
func seedOtherTenantCommand24(t *testing.T, f *fixture, request, digest string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tenant := f.db.Client.Tenant.Create().SetCode("other-" + rand.Text()[:8]).SetName("其他企业-" + rand.Text()[:8]).SetStatus("ON").SaveX(ctx)
	book := f.db.Client.HcmBook.Create().SetTenantID(int64(tenant.ID)).SetCode("B-" + rand.Text()[:8]).SetName("其他账套").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(ctx)
	actor := "user:9" + rand.Text()[:6]
	f.db.Client.HcmCommand.Create().SetTenantID(int64(tenant.ID)).SetBookID(book.ID).SetActorKey(actor).SetActionCode("PER_ACTIVATION_CONSUME").
		SetObjectKey(actor).SetRequestKey(request).SetRequestDigest(digest).SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef("1").ExecX(ctx)
}

// pendingScoped24 用独立主体、登录名和正式发单入口建立待激活账号。
func pendingScoped24(t *testing.T, x *formal0037, login string) uint32 {
	t.Helper()
	x.manager0037(t)
	key := "reg-" + rand.Text()
	in := issueInput23{Key: key, Login: login, Name: "合成待激活" + login, Company: "co1", Position: "post1"}
	seedVerifiedSubject23(t, x, "subject-"+rand.Text()[:8], in)
	q := issueBodyForCompany23(x, in)
	x.reader.call(t, issuePath, q, 200)
	return x.db.Client.User.Query().Where(user.Username(login)).OnlyX(x.ctx).ID
}

// newActivationManager24 按核对结果对上员工、直授业务范围并加载自定义目录角色进入。
func newActivationManager24(t *testing.T, x *formal0037, write bool) *activationManager24 {
	t.Helper()
	return boundManager24(t, x, write, "m2")
}

// boundManager24 独立核对按自然人而非登录名区分，其他激活用例仍使用原绑定。激活只对看得到的账号办理，所以同时授予这家门店的组织查看。
func boundManager24(t *testing.T, x *formal0037, write bool, person string) *activationManager24 {
	t.Helper()
	mgr := bareManager24(t, x, write, person)
	grantOrganization(t, x.fixture, mgr.userID)
	return mgr
}

// bareManager24 只有用户目录角色和入职业务范围，没有任何组织查看授权。
func bareManager24(t *testing.T, x *formal0037, write bool, person string) *activationManager24 {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), x.db.Client
	// 开户后按核对结果对上新成员，并取得登录密文。
	in := editorInput(t, x.fixture)
	in["personKey"] = person
	data := in["directory"].(object)["data"].(object)
	data["username"] = "act_" + rand.Text()[:8]
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	// 对上员工后授予最小业务范围并建立目录角色。
	id := hireLinked(t, x.fixture, in)
	perDirect(t, x.fixture, id, "entry")
	roleRow, readID, writeID := activationRole24(t, db, write)
	user := db.User.Query().Where(user.Username(data["username"].(string))).OnlyX(ctx)
	// 角色关系写入当前主动成员后重新登录。
	member := db.Membership.Query().Where(membership.TenantID(1), membership.UserID(user.ID), membership.IsPrimary(true)).OnlyX(ctx)
	db.MembershipRole.Create().SetTenantID(1).SetMembershipID(member.ID).SetRoleID(roleRow.ID).SetStatus(membershiprole.StatusActive).SetIsPrimary(false).ExecX(ctx)
	// 使用独立会话令牌，不沿用管理员令牌。
	mgr := *x.fixture
	mgr.token = ""
	mgr.token = mgr.call(t, "login", login, 200)["access_token"].(string)
	return &activationManager24{fixture: &mgr, userID: user.ID, login: login, roleID: roleRow.ID, readID: readID, writeID: writeID}
}

// activationRole24 建立仅含目录用户读写权限的自定义角色。
func activationRole24(t *testing.T, db *ent.Client, write bool) (*ent.Role, uint32, uint32) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	readID, writeID := activationPermissionIDs24(t, db)
	code := "act_" + rand.Text()[:8]
	roleRow := db.Role.Create().SetTenantID(1).SetName("激活经办").SetCode(code).SetType(role.TypeTenant).SetStatus(role.StatusOn).SaveX(ctx)
	db.HcmRoleProfile.Create().SetID(int64(roleRow.ID)).SetTenantID(1).SetNameKey(code).SetKind("CUSTOM").SetState("ENABLED").SaveX(ctx)
	ids := []uint32{readID}
	if write {
		ids = append(ids, writeID)
	}
	for _, pid := range ids {
		db.RolePermission.Create().SetTenantID(1).SetRoleID(roleRow.ID).SetPermissionID(pid).SetEffect(rolepermission.EffectAllow).SetStatus(rolepermission.StatusOn).SaveX(ctx)
	}
	return roleRow, readID, writeID
}

// activationPermissionIDs24 从平台权限表取目录用户读写编号，不存在时补建。
func activationPermissionIDs24(t *testing.T, db *ent.Client) (uint32, uint32) {
	t.Helper()
	readID := permissionID24(t, db, "directory:user:read")
	writeID := permissionID24(t, db, "directory:user:write")
	return readID, writeID
}

// permissionID24 读取或补建一个启用权限点。
func permissionID24(t *testing.T, db *ent.Client, code string) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row, err := db.Permission.Query().Where(permission.Code(code)).Only(ctx)
	if ent.IsNotFound(err) {
		row = db.Permission.Create().SetCode(code).SetName(code).SetStatus(permission.StatusOn).SaveX(ctx)
	} else if err != nil {
		t.Fatal("读取权限失败", err)
	}
	return row.ID
}

// revokeActivationWrite24 保留查看权限并关闭维护权限关联。
func revokeActivationWrite24(t *testing.T, admin *fixture, mgr *activationManager24) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	admin.db.Client.RolePermission.Update().Where(rolepermission.RoleID(mgr.roleID), rolepermission.PermissionID(mgr.writeID)).
		SetStatus(rolepermission.StatusOff).ExecX(ctx)
}

// checkActivationRebind24 换绑后不得用旧请求号取回旧绑定结果。
func checkActivationRebind24(t *testing.T, x *formal0037, joiner uint32) {
	t.Helper()
	first := newActivationManager24(t, x, true)
	first.fixture.call(t, activationIssuePath, object{"userId": joiner, "requestId": "rebind-issue"}, 200)
	rebindActivationManager24(t, x, first)
	relogin := x.call(t, "login", first.login, 200)["access_token"].(string)
	next := *x.fixture
	next.token = relogin
	out := next.call(t, activationIssuePath, object{"userId": joiner, "requestId": "rebind-issue"}, 200)
	if out["issueNo"] == "1" && out["token"] == "" {
		t.Fatal("换绑后重放仍返回旧绑定结果")
	}
}

// rebindActivationManager24 推进账号代次并结束旧绑定，模拟真实换绑后的新会话。
func rebindActivationManager24(t *testing.T, x *formal0037, mgr *activationManager24) {
	t.Helper()
	x.db.Client.HcmAccountEpoch.UpdateOneID(int64(mgr.userID)).AddVersion(1).ExecX(x.ctx)
}

// checkActivationReissueReplay24 重发后旧请求号回最新可见序号且不改密文。
func checkActivationReissueReplay24(t *testing.T, x *formal0037, joiner uint32) {
	t.Helper()
	firstNo, _ := issue24(t, x.fixture, joiner, "reissue-old")
	secondNo, secondToken := issue24(t, x.fixture, joiner, "reissue-new")
	replay := x.call(t, activationIssuePath, object{"userId": joiner, "requestId": "reissue-old"}, 200)
	if replay["issueNo"] != secondNo || replay["issueNo"] == firstNo || replay["token"] != "" {
		t.Fatalf("旧请求号重放未回最新可见结果 %v", replay)
	}
	row := x.db.Client.UserCredential.Query().Where(usercredential.UserID(joiner)).OnlyX(x.ctx)
	sum := sha256.Sum256([]byte(secondToken))
	if row.IssueNo == nil || fmt.Sprint(*row.IssueNo) != secondNo || row.ActivateTokenHash == nil || *row.ActivateTokenHash != hex.EncodeToString(sum[:]) {
		t.Fatal("旧请求号重放改写了当前票据")
	}
}

// f2joiner24 为重复请求号场景准备独立待激活账号。
func f2joiner24(t *testing.T, x *formal0037) uint32 {
	t.Helper()
	return pendingScoped24(t, x, "reissuejoin")
}

// seedSecondaryCredential24 写入较新的非主凭据，结果回查仍只取主凭据。
func seedSecondaryCredential24(t *testing.T, x *formal0037, user uint32) {
	t.Helper()
	x.db.Client.UserCredential.Create().SetTenantID(1).SetUserID(user).SetIdentifier("second-" + rand.Text()).
		SetCredential("secondary").SetIsPrimary(false).SetStatus(usercredential.StatusEnabled).SetIssueNo(99).SetIssueEpoch(1).ExecX(x.ctx)
}

// bookMove24 保存迁账套所需原单、登记和修订事实。
type bookMove24 struct {
	x        *formal0037             // 正式测试夹具
	tx       *ent.Tx                 // 迁移事务
	bookID   int64                   // 新账套
	accessID int64                   // 待迁移入口
	reg      *ent.HcmPerRegistration // 原登记
	caseRow  *ent.HcmCase            // 原单
	rev      *ent.HcmRevision        // 原修订
}

// newBookMove24 建立新账套并锁定待迁移原单、修订和登记。
func newBookMove24(t *testing.T, x *formal0037, user uint32) *bookMove24 {
	t.Helper()
	book := x.db.Client.HcmBook.Create().SetTenantID(1).SetCode("second-" + rand.Text()[:8]).SetName("第二账套").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(x.ctx)
	access := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(user)), hcmperentryaccess.StateNEQ("INVALID")).OnlyX(x.ctx)
	reg := x.db.Client.HcmPerRegistration.GetX(x.ctx, access.RegistrationID)
	caseRow := x.db.Client.HcmCase.GetX(x.ctx, access.CaseID)
	rev := x.db.Client.HcmRevision.Query().Where(hcmrevision.CaseID(caseRow.ID)).OnlyX(x.ctx)
	tx, err := x.db.Client.Tx(x.ctx)
	if err != nil {
		t.Fatal("开启事务失败")
	}
	return &bookMove24{x: x, tx: tx, bookID: book.ID, accessID: access.ID, reg: reg, caseRow: caseRow, rev: rev}
}

// movePendingBook24 把待入职入口所属原单、修订、登记、入口迁到新启用账套并返回账套号。
func movePendingBook24(t *testing.T, x *formal0037, user uint32) int64 {
	t.Helper()
	move := newBookMove24(t, x, user)
	// 原单、修订、登记和入口必须在同一事务指向新账套。
	newCase := move.createCase(t)
	move.createRevision(t, newCase.ID)
	createdReg := move.createRegistration(t, newCase.ID)
	if err := move.repoint(newCase.ID, createdReg.ID); err != nil {
		t.Fatal("迁移账套失败", err)
	}
	if err := move.tx.Commit(); err != nil {
		t.Fatal("提交迁移失败", err)
	}
	return move.bookID
}

// createCase 在新账套复制当前原单。
func (m bookMove24) createCase(t *testing.T) *ent.HcmCase {
	t.Helper()
	return m.tx.HcmCase.Create().SetTenantID(m.caseRow.TenantID).SetBookID(m.bookID).SetBusinessCode(m.caseRow.BusinessCode).
		SetObjectKey(m.caseRow.ObjectKey + "-b2").SetCompanyKey(m.caseRow.CompanyKey).SetCurrentNo(m.caseRow.CurrentNo).SaveX(m.x.ctx)
}

// createRevision 复制原修订以保持新原单的当前修订完整。
func (m bookMove24) createRevision(t *testing.T, caseID int64) {
	t.Helper()
	m.tx.HcmRevision.Create().SetTenantID(m.rev.TenantID).SetBookID(m.bookID).SetCaseID(caseID).SetRevisionNo(m.rev.RevisionNo).
		SetOwnerMemberID(m.rev.OwnerMemberID).SetOwnerBindingID(m.rev.OwnerBindingID).SetFormKey(m.rev.FormKey).
		SetFormVersion(m.rev.FormVersion).SetPayload(m.rev.Payload).SetSnapshot(m.rev.Snapshot).SetApprovalState(m.rev.ApprovalState).SaveX(m.x.ctx)
}

// createRegistration 在新账套建立已核登记，保留原主体和摘要。
func (m bookMove24) createRegistration(t *testing.T, caseID int64) *ent.HcmPerRegistration {
	t.Helper()
	newReg := registrationCreate24(m.tx, m.reg, m.bookID, caseID)
	// 原登记可空字段按实际值复制。
	if m.reg.CompanyKey != nil {
		newReg = newReg.SetCompanyKey(*m.reg.CompanyKey)
	}
	if m.reg.VerifiedRef != nil {
		newReg = newReg.SetVerifiedRef(*m.reg.VerifiedRef)
	}
	if m.reg.BodyDigest != nil {
		newReg = newReg.SetBodyDigest(*m.reg.BodyDigest)
	}
	return newReg.SaveX(m.x.ctx)
}

// registrationCreate24 构造新账套登记草稿，不修改旧登记。
func registrationCreate24(tx *ent.Tx, reg *ent.HcmPerRegistration, bookID, caseID int64) *ent.HcmPerRegistrationCreate {
	return tx.HcmPerRegistration.Create().SetTenantID(reg.TenantID).SetIssueBookID(bookID).SetIssuerMember(reg.IssuerMember).
		SetRegKey(reg.RegKey + "-b2").SetSubjectKey(reg.SubjectKey).SetScopeDigest(reg.ScopeDigest).SetState(reg.State).SetCaseID(caseID)
}

// repoint 把入口指向新原单、新登记和新账套。
func (m bookMove24) repoint(caseID, regID int64) error {
	return m.tx.HcmPerEntryAccess.UpdateOneID(m.accessID).SetBookID(m.bookID).SetCaseID(caseID).SetRegistrationID(regID).Exec(m.x.ctx)
}

// seedAmbiguousCommand24 同一企业同一目标账号跨账套出现重复消费证据仍须封闭。
func seedAmbiguousCommand24(t *testing.T, x *formal0037, user uint32, digest string) {
	t.Helper()
	book := x.db.Client.HcmBook.Create().SetTenantID(1).SetCode("amb-" + rand.Text()[:8]).SetName("冲突账套" + rand.Text()[:8]).SetStatus("ENABLED").SetTimeZone("UTC").SaveX(x.ctx)
	entry := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(user))).OnlyX(x.ctx)
	actor := fmt.Sprintf("user:%d:member:%d:epoch:%d", user, entry.MemberID, entry.Epoch)
	// 只有账套不同，其余定位及请求摘要须与当前本人一致。
	x.db.Client.HcmCommand.Create().SetTenantID(1).SetBookID(book.ID).SetActorKey(actor).SetActionCode("PER_ACTIVATION_CONSUME").
		SetObjectKey(fmt.Sprintf("user:%d", user)).SetRequestKey("ambiguous-use").SetRequestDigest(digest).SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef("1").ExecX(x.ctx)
}
