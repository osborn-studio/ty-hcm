// 受理登记与业务来源分离。两份未送草稿不占用同一人的入职位，发起才按企业和公司拦重。
package server_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// issueInput14 两笔原始申请直接来自已核实名册门店，主体登记还没有正式工作。
type issueInput14 struct {
	db       *ent.Client      // 本例已启用保护的合成库。
	actor    roles.Actor      // 本人账号与实际成员。
	revision *ent.HcmRevision // 首稿，不会转授另一员工。
	subject  string           // 经核实的登记主体。
}

// issueInput 由真实登录、绑定、原件确定本次经办人。
func issueInput(t *testing.T, a *approvalEnv, r *ent.HcmRevision) issueInput14 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := a.db.Client.HcmPersonBinding.GetX(ctx, r.OwnerBindingID)
	actor := roles.Actor{TenantID: uint32(r.TenantID), BookID: r.BookID, UserID: uint32(b.UserID), MembershipID: uint32(r.OwnerMemberID)}
	return issueInput14{a.db.Client, actor, r, "reg-subject"}
}

// issue14 按共用锁序发起，任何失败必须同时撤销登记、在办、命令和参与。
func (f issueInput14) issue14(ctx context.Context, change func(*perstore.DocketIssue)) error {
	attempt := roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		request := f.record14(ctx, tx)
		if change != nil {
			change(&request)
		}
		_, err := request.Open(ctx, tx)
		return err
	})
	return attempt.Err
}

// record14 登记使用真实外键。只在测试库内替代后续发单卡的开户前置操作。
func (f issueInput14) record14(ctx context.Context, tx *ent.Tx) perstore.DocketIssue {
	r, key := f.revision, rand.Text()
	digest := strings.Repeat("b", 64)
	cmd := tx.HcmCommand.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetActorKey("operator:1").SetActionCode("PER_ENTRY_ISSUE").
		SetObjectKey(fmt.Sprintf("case:%d", r.CaseID)).SetRequestKey(key).SetRequestDigest(digest).SetTraceID(key).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(r.ID)).SaveX(ctx)
	reg := tx.HcmPerRegistration.Create().SetTenantID(r.TenantID).SetIssueBookID(r.BookID).SetIssuerMember(r.OwnerMemberID).
		SetRegKey(key).SetSubjectKey(f.subject).SetCompanyKey("co1").SetState("VERIFIED").SetCaseID(r.CaseID).SetScopeDigest(digest).SaveX(ctx)
	// 当前原单、绑定及门店均来自可信办理上下文。
	return perstore.DocketIssue{Command: cmd, RegistrationID: reg.ID, RegistrationVersion: reg.Version, RevisionID: r.ID, ExpectedVersion: r.Version,
		Owner: flow.Actor{MemberID: f.actor.MembershipID, BindingID: r.OwnerBindingID, PersonKey: "m1"}, Store: 4001}
}

// TestPER0014Issue 未送稿无来源，换原单号、请求号和登记号也不能绕过同一人的在办。
func TestPER0014Issue(t *testing.T) {
	a := rosterFixture(t)
	a.db.Client.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(viewer.NewSystemViewerContext(t.Context()))
	guardDocket14(t, a.fixture)
	confirmSources14(t, a)
	for range 2 {
		a.reader.call(t, draftPath+"create", draftCreate14(), 200)
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmRevision.Query().Order(ent.Asc(hcmrevision.FieldID)).AllX(ctx)
	if len(rows) != 2 || db.HcmPerExclusion.Query().ExistX(ctx) || db.HcmPerClaim.Query().ExistX(ctx) {
		t.Fatal("未送稿已经有来源或在办")
	}
	// 既不自动发号，也不提前写人和雇佣。
	ensure(t, issueInput(t, a, rows[0]).issue14(ctx, nil))
	err := issueInput(t, a, rows[1]).issue14(ctx, nil)
	if !errors.Is(err, flow.ErrConflict) {
		t.Fatal("第二次发起未按业务根拒绝", err)
	}
	checkIssue14(t, db, rows[0])
}

// checkIssue14 只保留成功原单的命令和经办证据，另一笔连同预发登记整体回滚。
func checkIssue14(t *testing.T, db *ent.Client, r *ent.HcmRevision) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	e := db.HcmPerExclusion.Query().OnlyX(ctx)
	i := db.HcmPerInvolvement.Query().OnlyX(ctx)
	reg := db.HcmPerRegistration.Query().OnlyX(ctx)
	command := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).OnlyX(ctx)
	// 主单须对应未建档的登记主体，不能占用正式员工或雇佣身份。
	checkIssueDocket14(t, d, r, reg)
	if e.RevisionID != r.ID || e.SubjectKey != d.SubjectKey || e.ClosedAt != nil || e.Kind != "ENTRY" ||
		i.RoleCode != "HANDLER" || i.RoleBindingID != d.OwnerBindingID || i.CommandID != command.ID || i.RevisionID != r.ID {
		t.Fatal("在办与参与依据没有关联原草稿")
	}
	// 正式业务事实、任务和生效来源到各自规定的步骤才建立。
	if db.HcmPerPerson.Query().ExistX(ctx) || db.HcmPerEmployment.Query().ExistX(ctx) || db.HcmPerClaim.Query().ExistX(ctx) ||
		db.HcmPerSeat.Query().ExistX(ctx) || db.HcmTask.Query().ExistX(ctx) {
		t.Fatal("发起即登记员工或送审")
	}
}

// checkIssueDocket14 核实发起登记、原草稿与办理主单共用同一主体和经办绑定。
func checkIssueDocket14(t *testing.T, d *ent.HcmPerDocket, r *ent.HcmRevision, reg *ent.HcmPerRegistration) {
	t.Helper()
	if d.CaseID != r.CaseID || d.RootCaseID != r.CaseID || d.RevisionID != r.ID || d.SubjectKey != reg.SubjectKey || d.OwnerBindingID != r.OwnerBindingID ||
		d.PersonID != nil || d.EmploymentID != nil {
		t.Fatal("在办与参与依据没有关联原草稿")
	}
}

// TestPER0014IssueReject 即使外层调用者误给他单回执或过期依据，也不写一半的在办关系。
func TestPER0014IssueReject(t *testing.T) {
	a := rosterFixture(t)
	a.db.Client.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(viewer.NewSystemViewerContext(t.Context()))
	guardDocket14(t, a.fixture)
	confirmSources14(t, a)
	a.reader.call(t, draftPath+"create", draftCreate14(), 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	f := issueInput(t, a, db.HcmRevision.Query().OnlyX(ctx))
	for name, alter := range wrongIssue14() {
		t.Run(name, func(t *testing.T) {
			err := f.issue14(ctx, alter)
			if !errors.Is(err, flow.ErrConflict) && !errors.Is(err, flow.ErrForbidden) && !errors.Is(err, flow.ErrInvalid) {
				t.Fatal("错配仍然发起", err)
			}
			// 入职发起、命令、经办和排他必须一起回滚。
			if db.HcmPerRegistration.Query().ExistX(ctx) || db.HcmPerDocket.Query().ExistX(ctx) || db.HcmPerInvolvement.Query().ExistX(ctx) ||
				db.HcmPerExclusion.Query().ExistX(ctx) || db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).ExistX(ctx) {
				t.Fatal("部分写入")
			}
		})
	}
}

// wrongIssue14 保持请求人与真实连接不变，单独更换其中一项办理依据。
func wrongIssue14() map[string]func(*perstore.DocketIssue) {
	return map[string]func(*perstore.DocketIssue){
		"失效登记": func(q *perstore.DocketIssue) { q.RegistrationVersion++ },
		"失效草稿": func(q *perstore.DocketIssue) { q.ExpectedVersion++ },
		"其他门店": func(q *perstore.DocketIssue) { q.Store++ },
		"其他本人": func(q *perstore.DocketIssue) { q.Owner.PersonKey = "m2" },
		"账号换绑": func(q *perstore.DocketIssue) { q.Owner.BindingID++ },
		"其他企业": func(q *perstore.DocketIssue) { q.Command.TenantID++ },
		"其他账套": func(q *perstore.DocketIssue) { (*q.Command.BookID)++ },
		"其他对象": func(q *perstore.DocketIssue) { q.Command.ObjectKey = "case:0" },
		"其他回执": func(q *perstore.DocketIssue) { q.Command.ResultRef = "0" },
	}
}
