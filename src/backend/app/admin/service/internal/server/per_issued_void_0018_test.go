// 旧草稿确认作废不能绕开发单后的整单取消和在办关闭。
package server_test

import (
	"crypto/rand"
	"fmt"
	"slices"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0018IssuedVoid 两种已交员工的办理阶段都不能用旧草稿接口结束。
func TestPER0018IssuedVoid(t *testing.T) {
	t.Run("Fill", issuedFill18)
	t.Run("Verify", func(t *testing.T) {
		a := takeoverFixture(t)
		target := draftTarget(a.owned(t))
		cutover18(t, a.approvalEnv)
		rejectIssuedVoid18(t, a.approvalEnv, target, "VERIFY")
	})
}

// issuedFill18 在启用数据库保护的真实事务中发单，保留办理人的原绑定和版本。
func issuedFill18(t *testing.T) {
	t.Helper()
	a := rosterFixture(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(ctx)
	guardDocket14(t, a.fixture)
	confirmSources14(t, a)
	// 与真实登记共用已核准的第二版来源。
	row := a.reader.call(t, draftPath+"create", draftCreate14(), 200)
	r := db.HcmRevision.Query().OnlyX(ctx)
	ensure(t, issueInput(t, a, r).issue14(ctx, nil))
	target := draftTarget(row)
	target["sourceVersion"] = "2"
	cutover18(t, a)
	rejectIssuedVoid18(t, a, target, "FILL")
	checkIssue14(t, db, r)
}

// rejectIssuedVoid18 原人仍可读取首稿，但作废不得改变在办、修订或来源。
func rejectIssuedVoid18(t *testing.T, a *approvalEnv, q object, stage string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	read := a.reader.call(t, draftPath+"read", q, 200)
	if d.Stage != stage || d.OwnerEpoch != 1 || d.RevisionID != r.ID || read["state"] != "DRAFT" || read["version"] != fmt.Sprint(r.Version) {
		t.Fatal("已发原单未保留原经办和当前草稿")
	}
	// 明确确认且版本正确，唯一阻碍是已经发给员工。
	before := legacyCounts18(t, a.fixture)
	q["requestId"], q["confirm"] = rand.Text(), true
	a.reader.call(t, draftPath+"void", q, 409)
	now := db.HcmRevision.GetX(ctx, r.ID)
	if now.ApprovalState != "DRAFT" || now.Version != r.Version || db.HcmPerDocket.GetX(ctx, d.ID).Version != d.Version ||
		db.HcmPerExclusion.Query().OnlyX(ctx).ClosedAt != nil || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("旧作废改变了修订、办理登记、在办或事件")
	}
}
