// 同名换代的目标集合要从本次锁内事实独立取得。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/pkg/entgo/viewer"
)

// reopenedTake16 原核对人准备接手退撤后的第二版。
func reopenedTake16(t *testing.T) (*takeoverSample, object) {
	t.Helper()
	a, sent := submittedNames16(t)
	fresh := approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	a.revokeEntry0016(t)
	q := approvalAction(fresh, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = a.in["reason"], a.in["takeoverMemberId"]
	return a, q
}

// TestPER0016NamesScope 退撤后新入组人员的异店归属也必须进入接手核验。
func TestPER0016NamesScope(t *testing.T) {
	a, q := reopenedTake16(t)
	p := a.nameCandidate(t, "P0010")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, p.RevisionID)
	(&transferEnv{termEnv: &termEnv{approvalEnv: a.approvalEnv}}).receivingOrg(t)
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).SetRevisionID(r.ID).
		SetKind("ENTRY").SetSubjectKey(p.PersonKey).SetPersonID(p.ID).SetCompanyKey("co1").SetOrgID(4002).SetOwnerMember(a.docket.OwnerMember).
		SetOwnerBindingID(a.docket.OwnerBindingID).SetStage("ARRIVAL").SetFillMode("SELF").SetWriterRef("other").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest("other").SetForm([]byte("{}")).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", q, 403)
}

// TestPER0016NamesVersion 同一候选号在预览后换版，拒绝沿用旧依据。
func TestPER0016NamesVersion(t *testing.T) {
	a, q := reopenedTake16(t)
	old := pendingAction(t, a.officer, q)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0008")).OnlyX(ctx)
	db.HcmPerPerson.UpdateOne(p).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", old, 409)
}

// TestPER0016NamesIdentity 候选档案未动、证件归属依据已换版也应重新预览。
func TestPER0016NamesIdentity(t *testing.T) {
	a, q := reopenedTake16(t)
	old := pendingAction(t, a.officer, q)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0008")).OnlyX(ctx)
	id := db.HcmPerIdentifier.Query().Where(hcmperidentifier.PersonID(p.ID), hcmperidentifier.Kind("VERIFIED")).OnlyX(ctx)
	db.HcmPerIdentifier.UpdateOne(id).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", old, 409)
}

// TestPER0016LatestNames 改名者不再入池，新同名者必须入池，人数不变也逐项核对。
func TestPER0016LatestNames(t *testing.T) {
	a, q := reopenedTake16(t)
	added := a.nameCandidate(t, "P0010")
	got := approvalConfirm(t, a.officer, q)
	a.checkReopenedNames16(t, got)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerReview.Query().Where(hcmperreview.Kind("NAME"), hcmperreview.Generation(2)).Order(hcmperreview.ByObjectKey()).AllX(ctx)
	if len(rows) != 2 || rows[0].ObjectKey != "P0008" || rows[1].ObjectKey != "P0010" || rows[1].CandidateID == nil || *rows[1].CandidateID != added.ID {
		t.Fatal("仍沿用改名前名单，漏掉最新候选")
	}
}

// TestPER0016NamesChanged 预览后新增候选，旧签名不能迁用，原稿和核对结论保持不变。
func TestPER0016NamesChanged(t *testing.T) {
	a, q := reopenedTake16(t)
	old := pendingAction(t, a.officer, q)
	a.nameCandidate(t, "P0010")
	a.officer.call(t, approvalPath+"change", old, 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if d.OwnerEpoch != 1 || d.MatchEpoch != 1 || db.HcmPerReview.Query().Where(hcmperreview.State("COMPLETED")).CountX(ctx) != 2 {
		t.Fatal("候选变化后仍切换了办理人或核对代次")
	}
}

// TestPER0016NamesEmpty 全部原候选已改名时只保留旧证据，不再凭旧名单派发。
func TestPER0016NamesEmpty(t *testing.T) {
	a, q := reopenedTake16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0008")).OnlyX(ctx)
	db.HcmPerPerson.UpdateOne(p).SetDisplayName("改名后员工").AddVersion(1).ExecX(ctx)
	got := approvalConfirm(t, a.officer, q)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if d.MatchEpoch != 2 || db.HcmPerReview.Query().Where(hcmperreview.StateNEQ("INVALID")).ExistX(ctx) {
		t.Fatal("已无同名仍给旧名单重派")
	}
	// 已核实无人可以继续送审，不能把证据丢失当作无人。
	asset0015(t, a.approvalEnv, d)
	a.checker.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 200)
}

// TestPER0016NamesMissing 核准来源不可读取时，旧组不能提供本次签署依据。
func TestPER0016NamesMissing(t *testing.T) {
	a, q := reopenedTake16(t)
	old := pendingAction(t, a.officer, q)
	t.Setenv("PLAT_PER_SOURCE_DIR", t.TempDir())
	a.officer.call(t, approvalPath+"change", old, 503)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerDocket.Query().OnlyX(ctx).OwnerEpoch != 1 || db.HcmPerReview.Query().CountX(ctx) != 2 {
		t.Fatal("依据不全仍接手或重派")
	}
}
