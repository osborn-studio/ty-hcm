// 用真实审批会话和合并别名验证代理与自然人回避。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0054Merged 身份归并不会改变两个账号的授权，但不能让独立核实人或原经办成为替代人。
func TestPER0054Merged(t *testing.T) {
	for _, key := range []string{"m1", "m2", "employee"} {
		t.Run(key, func(t *testing.T) {
			a := verified0054(t)
			q := entryAction(a.ready, "EXIT_REPLACE")
			a.officer.call(t, approvalPath+"preview", q, 200)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			root := db.HcmPerPerson.Query().OnlyX(ctx)
			if key != "employee" {
				root = a.actorProfile54("m3").SetState("ACTIVE").SaveX(ctx)
			} else {
				key = "m3"
			}
			// 合并后授权绑定、核实证据和工作均未变化，回避仍须重新识别。
			a.actorProfile54(key).SetState("MERGED").SetCanonicalID(root.ID).ExecX(ctx)
			a.officer.call(t, approvalPath+"preview", q, 403)
		})
	}
}

// actorProfile54 同一合成企业中已绑定过的自然人。
func (a *closing0017) actorProfile54(key string) *ent.HcmPerPersonCreate {
	return a.db.Client.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.row.ID).
		SetPersonKey(key).SetPersonNo("P-" + key).SetDisplayName("合成办理人").SetProofRef("alias")
}

// TestPER0054Issued 业务建稿，独立核实，另一名 HR 申请，受托审批，实际停权后再确认。
func TestPER0054Issued(t *testing.T) {
	a := issueEnv50(t)
	draft := a.reader.call(t, issuePath50, a.issueInput50(t), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.row = db.HcmRevision.Query().Where(r.FormKey("exit")).OnlyX(ctx)
	applicant := a.issueDelegate54(t)
	// m3 代 m2 实际批准，m4 经办，均使用独立会话。
	linked := approvalConfirm(t, applicant, entryAction(a.ready, "EXIT_REPLACE"))
	ready := approvalConfirm(t, a.officer, approvalAction(linked, "APPROVE"))
	// 逾期批准已由处理器完成停权，替代继承原回执，确认不再手工写回执。
	approvalConfirm(t, a.officer, entryAction(ready, "CONFIRM_EXIT"))
	assertConfirmed0054(t, a)
}

// issueDelegate54 只在已有原单后建立代理，禁止替代申请人兼任审批。
func (a *closing0017) issueDelegate54(t *testing.T) *fixture {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := independentOfficer0054(t, a)
	applicant := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx)
	signer := db.HcmPersonBinding.Query().Where(b.PersonKey("m3")).OnlyX(ctx)
	perDirect(t, a.fixture, applicant.UserID, "exit")
	perDirect(t, a.fixture, applicant.UserID, "exit_replace")
	perDirect(t, a.fixture, signer.UserID, "exit_approve")
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	a.approveDelegate(t, "a")
	// 原办理权限永久终止后才核实。
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	return other
}
