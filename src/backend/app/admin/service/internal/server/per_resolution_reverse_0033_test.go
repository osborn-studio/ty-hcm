// P70 合并先受理时，保留档案在另一家公司发单也须查到该合并。
package server_test

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0033ReverseResolution 旧审批和已登记原单分别核对，不能以一方的占位替代另一方。
func TestPER0033ReverseResolution(t *testing.T) {
	a := withdrawableResolution0033(t)
	a.secondPersonnel(t)
	a.call(t, resolutionPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	details := object{"from": "P0007", "to": "P0008", "proof": "double-checked", "sealed": []string{"attendance-12", "pay-12"}}
	draft := a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "MERGE", details), 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	row := db.HcmRevision.Query().Where(r.CaseID(perContentionCaseID(t, draft))).OnlyX(ctx)
	from := issueInput(t, a.approvalEnv, row)
	from.subject = db.HcmPerPerson.Query().Where(p.PersonNo("P0007")).OnlyX(ctx).PersonKey
	to := from
	to.subject = db.HcmPerPerson.Query().Where(p.PersonNo("P0008")).OnlyX(ctx).PersonKey
	// 先只登记甲，模拟新原单在审，回滚后再走实际旧审批的受理。
	to.reverseIssue0033(t, nil, false)
	to.reverseIssue0033(t, &from, true)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	to.reverseIssue0033(t, nil, true)
	other := to
	other.subject = "unrelated-registration"
	other.reverseIssue0033(t, nil, false)
	// 撤回释放原受理占位，旧修订不再拦截。
	approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	to.reverseIssue0033(t, nil, false)
}

// withdrawableResolution0033 合并撤回是独立动作，只授权给提交人。
func withdrawableResolution0033(t *testing.T) *termEnv {
	t.Helper()
	a := setupTermCatalog(t, func(items []object) []object {
		items = resolutionItems(items)
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
		return append(items, object{"id": "per.resolution_withdraw", "action": "resolution_withdraw", "resource": "personnel", "name": "撤回合并",
			"objects": items[0]["objects"], "profile": approvalProfile("withdraw", fields)})
	})
	perDirect(t, a.fixture, a.userID, "resolve")
	perDirect(t, a.fixture, a.userID, "resolution_withdraw")
	perDirect(t, a.fixture, a.account, "resolution_approve")
	a.allowPeriod(t, "", "")
	return a
}

// reverseIssue0033 每轮以同一合并稿和企业锁独立验证，放行也主动回滚以免干扰下一轮。
func (f issueInput14) reverseIssue0033(t *testing.T, merge *issueInput14, blocked bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rollback := errors.New("撤销本次试办")
	attempt := roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		if merge != nil {
			_, err := merge.handling0015(t, tx, "APPROVING")
			ensure(t, err)
		}
		// 进入正式发单事务，只有这个入口返回冲突才符合预期。
		if err := f.issueOther0033(t, tx); err != nil {
			return err
		}
		return rollback
	})
	if blocked && !errors.Is(attempt.Err, flow.ErrConflict) || !blocked && !errors.Is(attempt.Err, rollback) {
		t.Errorf("合并另一方发单，已登记=%t，预期拦截=%t，实际=%v", merge != nil, blocked, attempt.Err)
	}
}

// issueOther0033 在另一家公司按明确业务日发起，排除已有工作和缺少日期造成的冲突。
func (f issueInput14) issueOther0033(t *testing.T, tx *ent.Tx) error {
	t.Helper()
	ctx, row := viewer.NewSystemViewerContext(t.Context()), f.revision
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(row.BookID).SetCompanyKey("co2").SetBusinessCode("PER").SetObjectKey("other-entry").SaveX(ctx)
	raw, _ := digestSpec(t, object{"Data": object{"arrival_date": time.Now().UTC().Format(time.DateOnly)}})
	f.revision = tx.HcmRevision.Create().SetTenantID(1).SetCaseID(c.ID).SetBookID(row.BookID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(row.OwnerMemberID).SetOwnerBindingID(row.OwnerBindingID).SetFormKey("entry").SetFormVersion("1").
		SetSubjectKey("4001").SetPayload(raw).SetApprovalState("DRAFT").SaveX(ctx)
	// 真实核准登记指向同一档案，不能用临时号掩盖另一端。
	q := f.record14(ctx, tx)
	reg := tx.HcmPerRegistration.UpdateOneID(q.RegistrationID).SetCompanyKey("co2").SetVerifiedRef("verified").AddVersion(1).SaveX(ctx)
	q.RegistrationVersion = reg.Version
	_, err := q.Open(ctx, tx)
	return err
}
