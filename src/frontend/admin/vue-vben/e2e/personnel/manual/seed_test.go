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
	root := os.Getenv("PER_RUN")
	if root != os.Getenv("HOME")+"/.ty-hcm-per-747285" || os.Getenv("PGPORT") != "55620" ||
		!strings.HasSuffix(os.Getenv("PLAT_TEST_DSN"), "@127.0.0.1:55620/plat_test?sslmode=disable") {
		t.Fatal("仅限人工测试隔离库")
	}
	// 先办完历史单，普通待办和受阻单保留各自的原单。
	x := browserSeed(t, manualStages)
	manualIssuer(t, x)
	manualSweep(t, x)
	// 定时作业必须能在独立企业正常领取，不接受仅有循环但缺少调度登记。
	_, err := service.RunDueUploadSweeps(x.ctx, x.db.Client, x.keys, time.Now())
	ensure(t, err)
	manualExport(t, root)
}

// manualIssuer 通过企业用户编辑器开户并绑定合成人员，与经办、核验和审批人分开。
func manualIssuer(t *testing.T, x *formal0037) {
	const login = "manual_issuer"
	registerPerson(t, login)
	in := editorInput(t, x.fixture)
	in["personKey"] = login
	fields := in["directory"].(object)["data"].(object)
	fields["username"], fields["realname"] = login, "合成激活经办员"
	fields["password"] = encoded24(t, x.fixture, os.Getenv("PER_PASSWORD"))
	// 开户、取得账套资格和分配目录权限分别办理。
	x.call(t, editorPath+"/preview", in, 200)
	id := x.call(t, editorPath+"/apply", in, 200)["id"]
	manualIssuerBook(t, x, id)
	manualIssuerRole(t, x, login)
	manualIssuerCheck(t, x, object{"username": login, "password": fields["password"], "grant_type": "password"})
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
