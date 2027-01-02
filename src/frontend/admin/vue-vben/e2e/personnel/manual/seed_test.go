// 人工环境的一次性导出。所有业务样本沿用原页面夹具和同一套员工流程。
package server_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestManualSeed 只能导出本脚本新建的本机隔离库，不能在其他联验中触发。
func TestManualSeed(t *testing.T) {
	root, own := os.Getenv("PER_RUN"), os.Getenv("HOME")+"/.ty-hcm-per-747285"
	// 预览目录由 manual.sh 核对后传入，名称固定，其他目录仍拒绝。
	if dir := os.Getenv("PER_MANUAL_ROOT"); filepath.Base(dir) == "ty-hcm-preview" {
		own = dir
	}
	if root != own || os.Getenv("PGPORT") != "55620" ||
		!strings.HasSuffix(os.Getenv("PLAT_TEST_DSN"), "@127.0.0.1:55620/plat_test?sslmode=disable") {
		t.Fatal("仅限人工测试隔离库")
	}
	// 经办 HR 看得到本单安排，工资默认遮住才有内容可核对。
	t.Setenv("PER_ENTRY_TERMS", "1")
	// 先办完历史单，普通待办和受阻单保留各自的原单。
	x := browserSeed(t, manualStages)
	// 给系统管理员换过口令后原会话已失效，后续开户要重新登录。
	if os.Getenv("PER_REPAIR") == "1" {
		x.token = e2eLogin(t, x.fixture, "operator", os.Getenv("PER_PASSWORD"))
	}
	manualIssuer(t, x)
	manualSweep(t, x)
	// 定时作业必须能在独立企业正常领取，不接受仅有循环但缺少调度登记。
	_, err := service.RunDueUploadSweeps(x.ctx, x.db.Client, x.keys, time.Now())
	ensure(t, err)
	// 补充样本放在最后，不占用原有单据的编号。
	manualSamples(t, x)
	manualExport(t, root)
	manualManagers(t, x, root)
}

// manualIssuer 通过企业用户编辑器开户并绑定合成人员，与经办、核验和审批人分开。
func manualIssuer(t *testing.T, x *formal0037) {
	const login = "manual_issuer"
	// 开户、取得账套资格和分配目录权限分别办理。
	id := manualMember(t, x, manualActor{login: login, name: "合成激活经办员", person: login})
	manualIssuerBook(t, x, id)
	manualIssuerRole(t, x, login)
	manualIssuerCheck(t, x, manualLogin(t, x, login))
}

// manualMember 开一个普通账号并对上已核实的人员，不带任何权限，返回账号编号。
func manualMember(t *testing.T, x *formal0037, a manualActor) any {
	registerPerson(t, a.person)
	in := editorInput(t, x.fixture)
	in["personKey"] = a.person
	fields := in["directory"].(object)["data"].(object)
	fields["username"], fields["realname"] = a.login, a.name
	fields["password"] = encoded24(t, x.fixture, os.Getenv("PER_PASSWORD"))
	// 开户和对应员工分开办理，对应用核对通过时的同一个写入函数。
	return hireLinked(t, x.fixture, in)
}

// manualLogin 人工环境的账号共用本次随机口令。
func manualLogin(t *testing.T, x *formal0037, name any) object {
	return object{"username": name, "password": encoded24(t, x.fixture, os.Getenv("PER_PASSWORD")), "grant_type": "password"}
}

// manualIssuerBook 选账要求至少一条有效业务范围。沿用排班查看，只限本人，不能查看任何门店。
func manualIssuerBook(t *testing.T, x *formal0037, id any) {
	rows, err := scopecatalog.LoadAll()
	ensure(t, err)
	for i := range rows {
		c := &rows[i]
		if c.TenantID == 1 && c.BookID == strconv.FormatInt(x.book.ID, 10) {
			manualSelfScope(t, c.Items)
		}
	}
	// 仍由平台预览和确认授权，目录只在本套合成数据中生效。
	raw, err := json.Marshal(rows)
	ensure(t, err)
	ensure(t, os.WriteFile(os.Getenv("PLAT_SCOPE_CATALOG_FILE"), raw, 0600))
	q := directRequest(t, x.fixture, id, "GRANT")
	q["itemId"], q["objectId"], q["reason"] = "view", "self", "仅本人选账用于用户激活"
	grantDocument(t, directApproval(t, x.fixture, q))
	directCommit(t, x.fixture, q)
}

// manualSelfScope 仅给已有非人事事项补充正式 SELF 对象，不新增权限点。
func manualSelfScope(t *testing.T, items []scopecatalog.Item) {
	for i := range items {
		item := &items[i]
		// 禁止目录变化后退回默认的一店范围。
		if item.ID == "view" && item.Resource == "schedule" && item.Action == "view" {
			item.Objects = append(item.Objects, scopecatalog.Object{ID: "self", Name: "本人", Kind: "SELF", Key: "SELF"})
			return
		}
	}
	t.Fatal("缺少可限定为本人的选账事项")
}

// manualIssuerRole 沿用正式激活用例的用户管理读写权限，独立账号不授入职或其他人事权限。
func manualIssuerRole(t *testing.T, x *formal0037, login string) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), x.db.Client
	role, _, _ := activationRole24(t, db, true)
	uid := db.User.Query().Where(user.Username(login), user.TenantID(1)).OnlyIDX(ctx)
	member := db.Membership.Query().Where(membership.TenantID(1), membership.UserID(uid), membership.IsPrimary(true)).OnlyIDX(ctx)
	db.MembershipRole.Create().SetTenantID(1).SetMembershipID(member).SetRoleID(role.ID).
		SetStatus(membershiprole.StatusActive).SetIsPrimary(false).ExecX(ctx)
}

// manualIssuerCheck 在导出前用独立登录确认账套和权限边界，权限过宽则拒绝交付。
func manualIssuerCheck(t *testing.T, x *formal0037, login object) {
	f := perLoginHTTP(t, x.fixture, login)
	a, err := x.auth.Resolve(x.ctx, f.token)
	ensure(t, err)
	if a.Admin || a.BookID != x.book.ID {
		t.Fatal("用户管理账号未取得独立的普通账套身份")
	}
	// 账套必须只有这一条本人范围，绝不放宽到门店或其他人员。
	scope := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(int64(a.UserID))).OnlyX(x.ctx)
	if scope.ResourceCode != "schedule" || scope.ActionCode != "view" || scope.ScopeKind != "SELF" || scope.ScopeKey != "SELF" {
		t.Fatal("用户管理账号的业务范围超出本人")
	}
	codes, err := directory.Codes(x.ctx, x.db.Client, a)
	ensure(t, err)
	slices.Sort(codes)
	if !slices.Equal(codes, []string{"directory:user:read", "directory:user:write"}) {
		t.Fatal("用户管理权限与激活所需范围不一致")
	}
	f.call(t, perCapabilitiesPath, nil, 403)
}

// manualExit 另留一份今日最后工作、尚未确认办结的离职单。
func manualExit(t *testing.T, x *formal0037) {
	job := x.employ0037(t, formalApplicant0037{Name: "合成待离职员"})
	x.day = x.today0037()
	last, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	a := &formalExit52{formal0037: x, job: job, last: last}
	a.issue52(t)
}

// manualStages 复用同一套激活、填表、核验、送审步骤，不挂起这两张单。
func manualStages(t *testing.T, x *formal0037) {
	manualExit(t, x)
	browserStages(t, x)
	// 普通审批和到岗使用不同本人，不能与挂起样本共用原单。
	for i, name := range []string{"合成待批员", "合成待岗员"} {
		e := browserIssue(t, x, name, 15+i)
		browserAdvance(t, &e, i+2, false)
	}
}

// manualExport 在短时测试退出清理前导出本轮库、原件、目录和企业密钥。
func manualExport(t *testing.T, root string) {
	for _, key := range []string{"PLAT_SCOPE_CATALOG_FILE", "PLAT_PER_KEYS_FILE"} {
		raw, err := os.ReadFile(os.Getenv(key))
		ensure(t, err)
		ensure(t, os.WriteFile(filepath.Join(root, key), raw, 0600))
		clear(raw)
	}
	// 保留资料原有相对路径，后续所有上传仍由正式仓储写入。
	for _, key := range []string{"PLAT_PER_MATERIAL_DIR", "PLAT_PER_SOURCE_DIR"} {
		ensure(t, os.CopyFS(filepath.Join(root, key), os.DirFS(os.Getenv(key))))
	}
	for _, name := range []string{"identity.png", "bank.png"} {
		ensure(t, os.WriteFile(filepath.Join(root, "upload", name), draftImage(t), 0600))
	}
	// pg_dump 只读取刚建的专属库，口令不进入参数。
	cmd := exec.CommandContext(t.Context(), "pg_dump", "-w", "-Fc", "--no-owner", "--no-acl", "-f", filepath.Join(root, "seed.dump"), "plat_test")
	ensure(t, cmd.Run())
}

// manualManagers 已核实名单和授权目录都写上第二位管理人。只是让页面能增设，仍要由首管在用户管理办理。
func manualManagers(t *testing.T, x *formal0037, root string) {
	const login = "manual_issuer"
	id := x.db.Client.User.Query().Where(user.Username(login), user.TenantID(1)).OnlyIDX(x.ctx)
	book := strconv.FormatInt(x.book.ID, 10)
	rows, err := scopecatalog.LoadAll()
	ensure(t, err)
	for i := range rows {
		if c := &rows[i]; c.TenantID == 1 && c.BookID == book {
			c.Managers = append(c.Managers, scopecatalog.Manager{UserID: id, PersonKey: login})
		}
	}
	// 人员键与两个账号各自的绑定一致，姓名都是虚构的。
	people := []accounts.Person{
		{TenantID: 1, BookID: book, PersonKey: "admin-verified", Name: "合成管理员", EvidenceRef: "manual"},
		{TenantID: 1, BookID: book, PersonKey: login, Name: "合成激活经办员", EvidenceRef: "manual"},
	}
	for key, value := range map[string]any{"PLAT_SCOPE_CATALOG_FILE": rows, "PLAT_VERIFIED_PEOPLE_FILE": people} {
		raw, err := json.Marshal(value)
		ensure(t, err)
		ensure(t, os.WriteFile(filepath.Join(root, key), raw, 0600))
	}
}

// manualGrant 只为本人工环境的合成直授延长申请期限。
func manualGrant(t *testing.T, q object) {
	end := companyNow(t).AddDate(1, 0, 0)
	q["until"], q["dateTo"] = end.UTC().Format(time.RFC3339), end.Format(time.DateOnly)
}

// manualSweep 参照 service 的 seedSweep56，在测试企业独立登记合成的暂存清理授权。
func manualSweep(t *testing.T, x *formal0037) {
	ctx, now := x.ctx, time.Now()
	tx, err := x.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 独立维护单不挂靠任何入职或离职申请。
	m := int64(x.maker.User.MembershipID)
	owner := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.maker.User.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyIDX(ctx)
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(x.book.ID).SetBusinessCode("PER").SetCompanyKey("co1").SetObjectKey("manual-sweep").SaveX(ctx)
	flow := tx.HcmFlowRule.Create().SetTenantID(1).SetBookID(x.book.ID).SetRuleKey("manual-sweep").SetCompanyKey("co1").SetBusinessCode("PER").SetFormKey("maintenance").SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).SetPublishedBy(1).SetValidFrom(now).SetValidUntil(now.AddDate(1, 0, 0)).SaveX(ctx)
	// 仅授予本企业临时上传清理，不授予退钥或其他作业。
	raw, digest := digestSpec(t, object{"task": "PER_UPLOAD_SWEEP"})
	rev := tx.HcmRevision.Create().SetTenantID(1).SetBookID(x.book.ID).SetCaseID(c.ID).SetRevisionNo(1).SetOwnerMemberID(m).SetOwnerBindingID(owner).
		SetFormKey("maintenance").SetFormVersion("v1").SetPayload(raw).SetSnapshot(raw).SetApprovalState("APPROVED").SetSubmittedAt(now).SetDecidedAt(now).SetFlowRuleID(flow.ID).SetSubmitterBindingID(owner).SetAcceptNo("manual-sweep").SaveX(ctx)
	tx.HcmExecution.Create().SetTenantID(1).SetBookID(x.book.ID).SetRevisionID(rev.ID).SetInitiatorBindingID(owner).SetOwnerMemberID(m).
		SetInstructionKey("manual-sweep").SetExecutorKey("synthetic").SetHandlerCode("PER_UPLOAD_SWEEP").SetEffectKey("SWEEP").SetInputDigest(digest).SetDueAt(now).SetState("READY").ExecX(ctx)
	ensure(t, tx.Commit())
}
