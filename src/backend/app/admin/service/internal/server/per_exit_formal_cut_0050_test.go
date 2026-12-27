// 截止任务按真实受控授权的工作来源收权，不能误收同人的另一份工作。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// TestPER0050FormalCut 在两家公司通过正式入职的同一员工，名册有两份依据、查重独立。
func TestPER0050FormalCut(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	second := a.employ0037(t, formalApplicant0037{Company: "co2", Existing: a.job.PersonID})
	db, ctx := a.db.Client, a.ctx
	p := db.HcmPerPerson.GetX(ctx, a.job.PersonID)
	owner := db.HcmPersonBinding.Query().Where(b.PersonKey(p.PersonKey), b.EndedAtIsNil()).OnlyX(ctx)
	a.workGrant50(t, owner.UserID, []int64{a.job.ID, second.ID})
	a.workGrant50(t, owner.UserID, nil)
	a.issue52(t)
	// 到期前两份工作授权均完整，不得提前清退。
	first := db.HcmPerAccessLink.Query().Where(l.EmploymentID(a.job.ID)).OnlyX(ctx)
	other := db.HcmPerAccessLink.Query().Where(l.EmploymentID(second.ID)).OnlyX(ctx)
	epoch := db.HcmAccountEpoch.GetX(ctx, owner.UserID)
	if first.GrantRowID != other.GrantRowID || first.EndedAt != nil || other.EndedAt != nil {
		t.Fatal("离职登记提前收权或未建立双来源")
	}
	a.cut52(t)
	a.cutSources50(t, first, other, epoch)
}

// workGrant50 通过平台核准文件提交独立管理或双工作依据。
func (a *formalExit52) workGrant50(t *testing.T, user int64, jobs []int64) {
	t.Helper()
	q := directRequest(t, a.fixture, user, "GRANT")
	q["itemId"] = "per.roster"
	if jobs == nil {
		q["itemId"] = "per.match"
	}
	q["until"] = time.Now().UTC().AddDate(0, 0, 10).Format(time.RFC3339)
	q["dateTo"] = a.last.AddDate(0, 0, 8).Format(time.DateOnly)
	proof := directApproval(t, a.fixture, q)
	if jobs != nil {
		proof["independent"], proof["jobs"] = false, jobs
	}
	grantDocument(t, proof)
	directCommit(t, a.fixture, q)
}

// cutSources50 核对唯一失效的来源、授权原件与旧登录代次。
func (a *formalExit52) cutSources50(t *testing.T, first, other *ent.HcmPerAccessLink, epoch *ent.HcmAccountEpoch) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	left := db.HcmPerAccessLink.GetX(ctx, first.ID)
	basis := db.HcmPerGrantBasis.Query().Where(g.AccessLinkID(first.ID)).OnlyX(ctx)
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	if left.EndedAt == nil || basis.EndAt == nil || cut.CutAt == nil || !left.EndedAt.Equal(*cut.CutAt) || !basis.EndAt.Equal(*cut.CutAt) {
		t.Fatal("截止未同步结束离职工作关联及核准依据")
	}
	// 另一份工作和独立来源不得随本次离职撤回。
	retained := db.HcmPerGrantBasis.Query().Where(g.AccessLinkID(other.ID)).OnlyX(ctx)
	independent := db.HcmPerGrantBasis.Query().Where(g.BindingID(basis.BindingID), g.State("INDEPENDENT"), g.SourceKey("DIRECT_GRANT")).OnlyX(ctx)
	if retained.EndAt != nil || independent.EndAt != nil || db.HcmPerAccessLink.GetX(ctx, other.ID).EndedAt != nil || db.HcmDirectGrant.GetX(ctx, first.GrantRowID).RevokedAt != nil {
		t.Fatal("错误撤回其他工作或独立来源")
	}
	after := db.HcmAccountEpoch.GetX(ctx, epoch.ID)
	if after.Version != epoch.Version+1 || !after.InvalidatedAt.Equal(*cut.CutAt) {
		t.Fatal("旧账号会话未在截止时唯一升代")
	}
}
